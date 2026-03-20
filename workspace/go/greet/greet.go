package main

import (
	"fmt"
)

type Node struct {
	key, value int
	prev, next *Node
}

type LRUCache struct {
	capacity   int
	cache      map[int]*Node
	head, tail *Node
}

func Constructor(capacity int) LRUCache {
	head := &Node{}
	tail := &Node{}
	head.next = tail
	tail.prev = head
	return LRUCache{
		capacity: capacity,
		cache:    make(map[int]*Node),
		head:     head,
		tail:     tail,
	}
}
func (this *LRUCache) AddToHead(node *Node) {
	node.prev = this.head
	node.next = this.head.next
	this.head.next.prev = node
	this.head.next = node
}
func (this *LRUCache) DelNode(node *Node) {
	node.prev.next = node.next
	node.next.prev = node.prev
}
func (this *LRUCache) DelTailNode() *Node {
	newnode := this.tail.prev
	this.DelNode(newnode)
	return newnode
}
func (this *LRUCache) MoveToHead(node *Node) {
	this.DelNode(node)
	this.AddToHead(node)
}

func (this *LRUCache) Get(key int) int {
	if node, ok := this.cache[key]; ok {
		this.MoveToHead(node)
		return node.value
	}
	return -1
}

func (this *LRUCache) Put(key int, value int) {
	//如果关键字 key 已经存在
	if node, ok := this.cache[key]; ok {
		node.value = value
		this.MoveToHead(node)
	} else {
		//如果不存在
		newnode := &Node{
			key:   key,
			value: value,
		}
		//添加到map
		this.cache[key] = newnode
		//添加到头不
		this.AddToHead(newnode)
	}
	if len(this.cache) > this.capacity {
		tailnode := this.DelTailNode()
		delete(this.cache, tailnode.key)
	}
}

func main() {
	lRUCache := Constructor(2)

	lRUCache.Put(1, 1) // 缓存是 {1=1}

	lRUCache.Put(2, 2)           // 缓存是 {1=1, 2=2}
	fmt.Println(lRUCache.Get(1)) // 返回 1
	lRUCache.Put(3, 3)           // 该操作会使得关键字 2 作废，缓存是 {1=1, 3=3}
	fmt.Println(lRUCache.Get(2)) // 返回 -1 (未找到)
	lRUCache.Put(4, 4)           // 该操作会使得关键字 1 作废，缓存是 {4=4, 3=3}
	fmt.Println(lRUCache.Get(1)) // 返回 -1 (未找到)
	fmt.Println(lRUCache.Get(3)) // 返回 3
	fmt.Println(lRUCache.Get(4)) // 返回 4
}

/**
 * Your LRUCache object will be instantiated and called as such:
 * obj := Constructor(capacity);
 * param_1 := obj.Get(key);
 * obj.Put(key,value);
 */


 package distributedlock

import (
    "context"
    "time"

    "github.com/redis/go-redis/v9"
)

type RedisLock struct {
    client    *redis.Client
    key       string
    value     string
    ttl       time.Duration
    stopChan  chan struct{}
}

func NewRedisLock(client *redis.Client, key string, ttl time.Duration) *RedisLock {
    return &RedisLock{
        client:   client,
        key:      key,
        value:    generateUUID(), // 每个锁实例有唯一标识
        ttl:      ttl,
        stopChan: make(chan struct{}),
    }
}

// TryLock 尝试获取锁
func (l *RedisLock) TryLock(ctx context.Context) (bool, error) {
    // 使用 SET NX EX 原子操作
    ok, err := l.client.SetNX(ctx, l.key, l.value, l.ttl).Result()
    if err != nil {
        return false, err
    }
    
    if ok {
        // 启动看门狗，自动续期
        go l.watchdog(ctx)
    }
    
    return ok, nil
}

// watchdog 看门狗 - 自动续期
func (l *RedisLock) watchdog(ctx context.Context) {
    ticker := time.NewTicker(l.ttl / 3) // 每过 1/3 过期时间续期一次
    defer ticker.Stop()
    
    for {
        select {
        case <-ticker.C:
            // 续期
            l.renew(ctx)
        case <-l.stopChan:
            return
        case <-ctx.Done():
            return
        }
    }
}

// renew 续期锁
func (l *RedisLock) renew(ctx context.Context) bool {
    script := `
        if redis.call("get", KEYS[1]) == ARGV[1] then
            return redis.call("expire", KEYS[1], ARGV[2])
        end
        return 0
    `
    result, _ := l.client.Eval(ctx, script, []string{l.key}, l.value, int(l.ttl/time.Second)).Int()
    return result == 1
}

// Unlock 释放锁
func (l *RedisLock) Unlock(ctx context.Context) error {
    close(l.stopChan) // 停止看门狗
    
    // Lua脚本保证原子性：只有锁的持有者才能释放锁
    script := `
        if redis.call("get", KEYS[1]) == ARGV[1] then
            return redis.call("del", KEYS[1])
        end
        return 0
    `
    
    return l.client.Eval(ctx, script, []string{l.key}, l.value).Err()
}