package kamacache

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/youngyangyang04/KamaCache-Go/consistenthash"
	pb "github.com/youngyangyang04/KamaCache-Go/pb"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type ownerPicker struct {
	peer Peer
	self bool
	ok   bool
}

func (p ownerPicker) PickPeer(string) (Peer, bool, bool) { return p.peer, p.ok, p.self }
func (p ownerPicker) Close() error                       { return nil }

type ownerPeer struct {
	group *Group
	err   error
}

func (p ownerPeer) Get(ctx context.Context, _ string, key string) ([]byte, error) {
	if p.err != nil {
		return nil, p.err
	}
	v, err := p.group.Get(ctx, key)
	return v.ByteSLice(), err
}
func (p ownerPeer) Set(ctx context.Context, _ string, key string, value []byte) error {
	if p.err != nil {
		return p.err
	}
	return p.group.Set(ctx, key, value)
}
func (p ownerPeer) Delete(ctx context.Context, _ string, key string) (bool, error) {
	if p.err != nil {
		return false, p.err
	}
	return true, p.group.Delete(ctx, key)
}
func (p ownerPeer) Close() error { return nil }

func newOwnerTestGroup(name string, getter Getter, picker PeerPicker) *Group {
	g := NewGroup(name, 1024, getter, WithPeers(picker))
	return g
}

// TestNonOwnerRoutesBeforeLocalCache 验证非 owner 节点处理 Get/Set/Delete 时，
// 会先按哈希环把请求路由到 owner，而不是直接使用本地缓存：
// 即使本地存在过期副本，也必须以 owner 的数据为准，且非 owner 不保留本地写入副本。
func TestNonOwnerRoutesBeforeLocalCache(t *testing.T) {
	ctx := context.Background()
	owner := newOwnerTestGroup("owner", GetterFunc(func(context.Context, string) ([]byte, error) { return []byte("source"), nil }), ownerPicker{self: true, ok: true})
	defer owner.Close()
	entry := newOwnerTestGroup("entry", GetterFunc(func(context.Context, string) ([]byte, error) { t.Fatal("entry must not load source"); return nil, nil }), ownerPicker{peer: ownerPeer{group: owner}, ok: true})
	defer entry.Close()
	entry.mainCache.Add("k", ByteView{b: []byte("stale")})
	if err := owner.Set(ctx, "k", []byte("new")); err != nil {
		t.Fatal(err)
	}
	got, err := entry.Get(ctx, "k")
	if err != nil || string(got.ByteSLice()) != "new" {
		t.Fatalf("Get with stale local copy = %q, %v; want new", got.ByteSLice(), err)
	}
	if err := entry.Set(ctx, "k", []byte("new")); err != nil {
		t.Fatal(err)
	}
	got, err = entry.Get(ctx, "k")
	if err != nil || string(got.ByteSLice()) != "new" {
		t.Fatalf("Get = %q, %v; want new", got.ByteSLice(), err)
	}
	if _, ok := entry.mainCache.Get(ctx, "k"); ok {
		t.Fatal("non-owner retained a local copy")
	}
	if err := entry.Delete(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	if _, ok := owner.mainCache.Get(ctx, "k"); ok {
		t.Fatal("owner still has deleted value")
	}
}

// TestRemoteOwnerFailureDoesNotAcknowledgeOrLoadLocally 验证远程 owner 不可用时采用 fail-closed：
// Set/Get/Delete 都必须把 owner 的错误原样返回，非 owner 既不能回退到本地回源加载，
// 也不能在本地写入或确认写成功。
func TestRemoteOwnerFailureDoesNotAcknowledgeOrLoadLocally(t *testing.T) {
	ctx := context.Background()
	failed := errors.New("owner unavailable")
	loads := 0
	g := newOwnerTestGroup("failure", GetterFunc(func(context.Context, string) ([]byte, error) { loads++; return []byte("source"), nil }), ownerPicker{peer: ownerPeer{err: failed}, ok: true})
	defer g.Close()
	for _, operation := range []struct {
		name string
		run  func() error
	}{
		{"set", func() error { return g.Set(ctx, "k", []byte("new")) }},
		{"get", func() error { _, err := g.Get(ctx, "k"); return err }},
		{"delete", func() error { return g.Delete(ctx, "k") }},
	} {
		if err := operation.run(); !errors.Is(err, failed) {
			t.Errorf("%s = %v; want owner error", operation.name, err)
		}
	}
	if loads != 0 {
		t.Fatalf("non-owner loaded source %d times", loads)
	}
	if _, ok := g.mainCache.Get(ctx, "k"); ok {
		t.Fatal("non-owner stored value")
	}
}

// TestUnknownOwnerFailsClosed 验证当 PeerPicker 无法确定 owner
// （既不是自己、也没有可用 peer）时，操作直接失败返回错误，
// 而不是静默回退到本地加载或本地写入。
func TestUnknownOwnerFailsClosed(t *testing.T) {
	g := newOwnerTestGroup("unknown", GetterFunc(func(context.Context, string) ([]byte, error) { t.Fatal("must not load"); return nil, nil }), ownerPicker{})
	defer g.Close()
	if err := g.Set(context.Background(), "k", []byte("v")); err == nil {
		t.Fatal("Set succeeded without an owner")
	}
}

// TestForwardedRequestRejectsOwnerMismatch 验证带有转发标记（x-kama-forwarded）的请求
// 到达并非 owner 的节点时，Server 的 Get/Set/Delete 都返回 gRPC FailedPrecondition，
// 防止请求被错误节点处理或在节点间转发成环。
func TestForwardedRequestRejectsOwnerMismatch(t *testing.T) {
	g := newOwnerTestGroup("mismatch", GetterFunc(func(context.Context, string) ([]byte, error) {
		t.Fatal("mismatched node must not load source")
		return nil, nil
	}), ownerPicker{peer: ownerPeer{err: errors.New("unexpected forward")}, ok: true})
	defer g.Close()
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-kama-forwarded", "1"))
	s := &Server{}
	if _, err := s.Get(ctx, &pb.Request{Group: "mismatch", Key: "k"}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("forwarded Get = %v; want FailedPrecondition", err)
	}
	if _, err := s.Set(ctx, &pb.Request{Group: "mismatch", Key: "k", Value: []byte("v")}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("forwarded Set = %v; want FailedPrecondition", err)
	}
	if _, err := s.Delete(ctx, &pb.Request{Group: "mismatch", Key: "k"}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("forwarded Delete = %v; want FailedPrecondition", err)
	}
}

// TestOwnerSetDoesNotLoseToInFlightLoad 验证 owner 节点上正在进行的回源加载不会覆盖显式写入：
// Set 必须等待在途的 Get 加载结束后再写入，最终值应为 Set 写入的 "new" 而非回源得到的旧值 "old"。
func TestOwnerSetDoesNotLoseToInFlightLoad(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	g := newOwnerTestGroup("load-race", GetterFunc(func(context.Context, string) ([]byte, error) {
		close(started)
		<-release
		return []byte("old"), nil
	}), ownerPicker{self: true, ok: true})
	defer g.Close()
	getDone := make(chan error, 1)
	go func() { _, err := g.Get(context.Background(), "k"); getDone <- err }()
	<-started
	setDone := make(chan error, 1)
	go func() { setDone <- g.Set(context.Background(), "k", []byte("new")) }()
	select {
	case err := <-setDone:
		close(release)
		t.Fatalf("Set returned before in-flight load completed: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	if err := <-getDone; err != nil {
		t.Fatal(err)
	}
	if err := <-setDone; err != nil {
		t.Fatal(err)
	}
	value, err := g.Get(context.Background(), "k")
	if err != nil || string(value.ByteSLice()) != "new" {
		t.Fatalf("final Get = %q, %v; want new", value.ByteSLice(), err)
	}
}

// TestPickerRecognizesSelfWithoutClientConnection 验证 ClientPicker 仅凭哈希环与 selfAddr 的匹配，
// 就能把当前节点识别为 self（ok=true, self=true），无需任何已建立的 gRPC 客户端连接。
func TestPickerRecognizesSelfWithoutClientConnection(t *testing.T) {
	picker := &ClientPicker{selfAddr: "self", consHash: consistenthash.New(), clients: map[string]*Client{}}
	if err := picker.consHash.Add("self"); err != nil {
		t.Fatal(err)
	}
	_, ok, self := picker.PickPeer("k")
	if !ok || !self {
		t.Fatalf("PickPeer = ok=%v self=%v; want true,true", ok, self)
	}
}

// TestNewPickerHashIncludesSelf 验证 NewClientPicker 初始化哈希环时会把自身地址加入环，
// 避免每个节点都认为所有 key 归其他节点所有、转发后被拒绝。
func TestNewPickerHashIncludesSelf(t *testing.T) {
	m, err := newPickerHash("self")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	picker := &ClientPicker{selfAddr: "self", consHash: m, clients: map[string]*Client{}}
	_, ok, self := picker.PickPeer("k")
	if !ok || !self {
		t.Fatalf("PickPeer = ok=%v self=%v; want true,true", ok, self)
	}
}

// TestNormalizeHashConfig 验证 WithHashConfig 的归一化逻辑：
// 会复制配置、补齐缺失的默认值并修正非法虚拟节点区间，避免空 HashFunc/零虚拟节点导致异常。
func TestNormalizeHashConfig(t *testing.T) {
	if got := normalizeHashConfig(nil); got != nil {
		t.Fatalf("normalizeHashConfig(nil) = %+v; want nil", got)
	}

	orig := &consistenthash.Config{}
	got := normalizeHashConfig(orig)
	if got == nil || got == orig {
		t.Fatal("normalizeHashConfig should return a copy")
	}
	def := consistenthash.DefaultConfig
	if got.HashFunc == nil || got.DefaultReplicas != def.DefaultReplicas ||
		got.MinReplicas != def.MinReplicas || got.MaxReplicas != def.MaxReplicas ||
		got.LoadBalanceThreshold != def.LoadBalanceThreshold {
		t.Fatalf("defaults not filled: %+v", *got)
	}
	orig.DefaultReplicas = 999
	if got.DefaultReplicas == 999 {
		t.Fatal("normalized config aliases input")
	}

	bad := &consistenthash.Config{DefaultReplicas: 8, MinReplicas: 20, MaxReplicas: 10}
	fixed := normalizeHashConfig(bad)
	if fixed == nil || fixed.MinReplicas != 20 || fixed.MaxReplicas != 20 || fixed.DefaultReplicas != 20 {
		t.Fatalf("min/max not normalized: %+v", fixed)
	}

	clamp := &consistenthash.Config{DefaultReplicas: 500, MinReplicas: 10, MaxReplicas: 200}
	clamped := normalizeHashConfig(clamp)
	if clamped == nil || clamped.DefaultReplicas != 200 {
		t.Fatalf("default replicas not clamped: %+v", clamped)
	}
}
