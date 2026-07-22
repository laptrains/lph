package lphcache

import (
	"sync/atomic"

	"github.com/lph/go-cache/store"
)

// 给 store 套一层"业务外壳"
// 它存在的意义： store 存的是 store.Value （接口），
// 但业务层想直接拿 ByteView ；同时想统计命中率。

//	Cache 就负责这两件事——类型转换 + 统计。
//
// 先让单机跑通完整链路：

type Cache struct {
	store  store.Store
	hits   int64 //命中次数
	misses int64 //
}

func NewCache(typ store.CacheType, opts store.Options) *Cache {
	return &Cache{store: store.NewStore(opts, typ)}
}

// Get → 查本地 → 没有就返回
func (c *Cache) Get(key string) (ByteView, bool) {
	v, ok := c.store.Get(key)
	if !ok {
		//元素不存在,统计没命中率
		atomic.AddInt64(&c.misses, 1)
		return ByteView{}, false
	}
	//元素存在统计命中率
	atomic.AddInt64(&c.hits, 1)
	return v.(ByteView), true //断言成ByteView-->Value
}

// Get → 查本地 → 没有就回源
func (c *Cache) Add(key string, value ByteView) {
	c.store.Set(key, value)
}

func (c *Cache) Delete(key string) bool {
	return c.store.Delete(key)
}
