package singleflight

//防止一个key（数据量大）在缓存失效，直接访问数据库，造成DB压力大（缓存击穿）
import (
	"sync"
)

// 代表一次正在执行或者已完成的请求
type call struct {
	wg  sync.WaitGroup // 用于阻塞后续相同 key 的请求，等待当前请求完成
	val interface{}    // 请求执行结果
	err error          // 请求执行错误
}

type Group struct {
	mu sync.Mutex
	m  map[string]*call
}

// Do 保证针对相同 key 的多次并发调用，fn 只会执行一次。
// 其他并发请求会等待第一次请求完成，并共享其结果
func (g *Group) Do(key string, fn func() (interface{}, error)) (any, error) {

	g.mu.Lock()
	//已经有元素在执行B/c
	if g.m == nil { //防止map没初始化就写操作，触发painc
		g.m = make(map[string]*call)
	}
	if exist, ok := g.m[key]; ok {
		g.mu.Unlock()
		exist.wg.Wait() //其他元素等待
		return exist.val, exist.err
	}

	c := new(call)
	c.wg.Add(1)
	g.m[key] = c
	g.mu.Unlock()

	c.val, c.err = fn()
	c.wg.Done()
	//删除key，必须枷锁
	g.mu.Lock()
	delete(g.m, key)
	g.mu.Unlock()
	return c.val, c.err
}
