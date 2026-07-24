package lphcache

import (
	"context"
	"errors"
	"sync"

	"github.com/lph/go-cache/singleflight"
	"github.com/lph/go-cache/store"
)

var ErrKeyRequired = errors.New("key is required")

// ---------- 回源接口（本文件设计的核心）----------
// Getter：缓存没命中时，去哪儿加载原始数据。由【使用方】实现。
type Getter interface {
	Get(ctx context.Context, key string) ([]byte, error)
}

// GetterFunc：函数适配器，让"一个普通函数"也能当 Getter 用。
type GetterFunc func(ctx context.Context, key string) ([]byte, error)

func (f GetterFunc) Get(ctx context.Context, key string) ([]byte, error) {
	return f(ctx, key) // 自己调自己：把函数"包装"成接口
}

// ---------- 缓存命名空间 ----------

// Group 是一个"贴了标签的缓存抽屉"：存东西 + 知道空了怎么补货。
type Group struct {
	name      string              //标签
	mainCache *Cache              //本地缓存
	getter    Getter              //怎么补货
	loader    *singleflight.Group //防止缓存击穿
	peers     PeerPicker          //← 新增：选节点能力（接口，可为 nil = 单机模式）
}

// server.go 收到请求时只有一个字符串 req.Group ，得靠它找到对应的 *Group 。所以要有个全局表
var (
	groupsMu sync.RWMutex
	groups   = make(map[string]*Group)
)

func NewGroup(name string, maxBytes int64, getter Getter) *Group {
	if getter == nil {
		//panic
		panic("nil Getter")
	}
	opts := store.NewOptions()
	opts.MaxBytes = maxBytes
	g := &Group{
		name:      name,
		mainCache: NewCache(store.LRU, opts),
		getter:    getter,
		loader:    &singleflight.Group{},
	}
	groupsMu.Lock()
	groups[name] = g
	groupsMu.Unlock()
	return g
}

// RegisterPeers 注入 peers（分布式时调用；不调用就是纯单机）
func (g *Group) Register(peer PeerPicker) {
	if g.peers != nil { //那个 panic 守卫的作用： peers 只应被注入一次
		panic("RegisterPeers called more than once")
	}
	g.peers = peer
}

func (g *Group) Get(ctx context.Context, key string) (ByteView, error) {
	if key == "" {
		return ByteView{}, ErrKeyRequired
	}
	//1.查看本地缓存
	v, ok := g.mainCache.Get(key)
	if !ok {
		//2.未命中，回源
		return g.load(ctx, key)
	}
	return v, nil
}

// load 用 singleflight 包住加载过程：并发的相同 key 只真正加载一次。
func (g *Group) load(ctx context.Context, key string) (ByteView, error) {
	viewi, err := g.loader.Do(key, func() (interface{}, error) { return g.loadData(ctx, key) })

	if err != nil {
		return ByteView{}, err
	}
	return viewi.(ByteView), nil
}

// loadData 真正干活：回源 + 写回缓存。
func (g *Group) loadData(ctx context.Context, key string) (ByteView, error) {
	//0新加问peers
	if g.peers != nil {
		//能找到节点但不是自己的
		if peer, ok, self := g.peers.PickPeer(key); ok && !self {
			// 归别的节点 → gRPC 去问它，远程成功
			if byte, err := peer.Get(g.name, key); err == nil {
				return ByteView{byte: cloneBytes(byte)}, nil
			}
			//远程失败：不 return，继续往下走本地回源（降级容错）

		}
	}
	//1. 归自己 / 无 peers / 远程失败 → 本地回源
	bytes, err1 := g.getter.Get(ctx, key)
	if err1 != nil {
		return ByteView{}, err1
	}

	// 包装成只读 ByteView（cloneBytes 在 byteview.go 里）
	val := ByteView{byte: cloneBytes(bytes)}

	//当miss时，写回本地缓存
	g.mainCache.Add(key, val)
	return val, nil
}

func (g *Group) Delete(key string) bool {
	return g.mainCache.Delete(key)
}

// GetGroup 按名字取 Group（server.go 用它把组名翻译成 *Group）
func GetGroup(name string) *Group {
	groupsMu.RLock()
	defer groupsMu.RUnlock()
	return groups[name]
}

// Get(key)
//   1. 先翻本地缓存 —— 有？立刻返回（快，纳秒级）
//   2. 没有 → 回源加载（慢，查数据库，毫秒级）
//   3. 加载时用 singleflight 保护 —— 100 个人同时查同一个空 key，只让 1 个真去查数据库
//   4. 查到的结果写回本地缓存 —— 下次再查这个 key 就走第 1 步了
