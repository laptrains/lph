package lphcache

import (
	"fmt"
	"sync"

	"github.com/lph/go-cache/consistenthash"
)

// （实现 PeerPicker接口 = 一致性哈希选节点）
type ClientPicker struct {
	selfAddr string //自己的地址
	mu       sync.RWMutex
	conHash  *consistenthash.Map //一致性哈希环
	clients  map[string]*Client  //地址->该节点客户端
}

var _ PeerPicker = (*ClientPicker)(nil) //编译期断言

// NewClientPicker 创建选节点器。
// selfAddr 是本节点地址，peerAddrs 是所有节点地址（含自己）。
func NewClientPicker(selfAddr string, peerAddrs []string) (*ClientPicker, error) {
	p := &ClientPicker{
		selfAddr: selfAddr,
		conHash:  consistenthash.NewMap(50, nil), //引用consistenthash包
		clients:  make(map[string]*Client),
	}
	//遍历哈希环地址()
	for _, addr := range peerAddrs {
		//1.添加节点
		p.conHash.Add(addr)
		//边界条件
		if addr == selfAddr {
			continue // ★但自己不建 client——绝不 gRPC 调自己
		}
		//2开辟新地址
		client, err := NewClient(addr)
		if err != nil {
			return nil, fmt.Errorf("create client for %s: %w", addr, err)
		}
		//3.映射节点地址到客户端
		p.clients[addr] = client
	}
	return p, nil
}

// PickPeer 根据 key 用一致性哈希选出负责的节点。
// 返回: peer=远程节点客户端; ok=是否找到; self=是否归自己管。
func (p *ClientPicker) PickPeer(key string) (Peer, bool, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	node := p.conHash.Get(key)
	if node == "" {
		return nil, false, false
	}
	//node为自己
	if node == p.selfAddr {
		return nil, true, true
	}
	//node为远程节点
	if client, ok := p.clients[node]; ok {
		return client, true, false
	}
	return nil, false, false
}

// Close 关闭所有到远程节点的连接。
func (p *ClientPicker) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, v := range p.clients {
		v.Close()
	}
	return nil
}
