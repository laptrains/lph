package consistenthash

import (
	"errors"
	"hash/crc32"
	"sort"
	"strconv"
	"sync"
)

// 目标：手写 New / Add / Get 三个方法，让 100 个 key 均匀分到 3 个节点， 并亲眼验证加节点后只迁移约 1/N。
type Map struct {
	mu       sync.RWMutex
	replicas int                      // 每个真实节点的虚拟节点数（撒多少分身）
	keys     []int                    // 排序后的哈希环（存所有虚拟节点的 hash 值）
	hashMap  map[int]string           // 虚拟节点 hash → 真实节点名
	hashFunc func(data []byte) uint32 // 哈希函数（做成字段，可注入）
}

func NewMap(replicas int, fn func(data []byte) uint32) *Map {
	if fn == nil {
		fn = crc32.ChecksumIEEE
	}
	return &Map{
		replicas: replicas,
		keys:     make([]int, 0),
		hashMap:  make(map[int]string),
		hashFunc: fn,
	}
}

// 每个节点撒 replicas 个虚拟节点入环
func (m *Map) Add(node string) error {
	//没有真实节点
	if len(node) == 0 {
		return errors.New("no real node")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := 0; i < m.replicas; i++ {
		hash := int(m.hashFunc([]byte(strconv.Itoa(i) + node)))
		m.keys = append(m.keys, hash)
		m.hashMap[hash] = node // ← 指回【真实节点名】node，不是拼接后的字符串
	}
	//添加完节点后排序,方便后续二分
	sort.Ints(m.keys)
	return nil
}

// Remove 把某个真实节点的所有虚拟节点从环上摘除
func (m *Map) Remove(node string) error {
	if len(node) == 0 {
		return errors.New("no real node")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := 0; i < m.replicas; i++ {
		hash := int(m.hashFunc([]byte(strconv.Itoa(i) + node)))
		delete(m.hashMap, hash)
	}
	// 重建 keys（过滤掉已删除的虚拟节点 hash）
	newKeys := make([]int, 0, len(m.hashMap))
	for hash := range m.hashMap {
		newKeys = append(newKeys, hash)
	}
	sort.Ints(newKeys)
	m.keys = newKeys
	return nil
}

// hash(key) → 二分找顺时针第一个节点
func (m *Map) Get(key string) string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	//空环
	if len(m.keys) == 0 {
		return ""
	}

	hash := int(m.hashFunc([]byte(key)))
	index := sort.Search(len(m.keys), func(i int) bool {
		return m.keys[i] >= hash
	})
	//判断是否为开始点
	if index == len(m.keys) {
		index = 0 //环的灵魂
	}
	return m.hashMap[m.keys[index]]
}
