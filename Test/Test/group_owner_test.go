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

func TestUnknownOwnerFailsClosed(t *testing.T) {
	g := newOwnerTestGroup("unknown", GetterFunc(func(context.Context, string) ([]byte, error) { t.Fatal("must not load"); return nil, nil }), ownerPicker{})
	defer g.Close()
	if err := g.Set(context.Background(), "k", []byte("v")); err == nil {
		t.Fatal("Set succeeded without an owner")
	}
}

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
