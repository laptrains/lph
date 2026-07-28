package lphcache

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/lph/go-cache/consistenthash"
	"github.com/lph/go-cache/registry"
	"github.com/sirupsen/logrus"
	clientv3 "go.etcd.io/etcd/client/v3"
)

const defaultSvcName = "lph-cache"

// PeerPicker：给一个 key，选出负责它的节点。
type PeerPicker interface {
	// 返回：peer=负责的节点客户端；ok=是否找到；self=这个 key 是否归自己管
	PickPeer(key string) (peer Peer, ok bool, self bool)
	Close() error
}

// Peer：代表【一个远程节点】，能对它做增删查
type Peer interface {
	Get(group string, key string) ([]byte, error) //group代表属于那个组
	Set(ctx context.Context, group string, key string, value []byte) error
	Delete(group string, key string) (bool, error)
	Close() error
}

type ClientPickers struct {
	selfaddr string
	svcName  string
	etcdCli  *clientv3.Client
	consHash *consistenthash.Map
	cancel   context.CancelFunc
	ctx      context.Context
	mu       sync.RWMutex
	clients  map[string]*Client
}

func NewClientPickers(addr string, replicas int, fn func(data []byte) uint32) (*ClientPickers, error) {
	ctx, cancel := context.WithCancel(context.Background())
	picker := &ClientPickers{
		selfaddr: addr,
		svcName:  defaultSvcName,
		ctx:      ctx,
		cancel:   cancel,
		consHash: consistenthash.NewMap(replicas, fn),
		clients:  make(map[string]*Client),
	}
	cli, err := clientv3.New(clientv3.Config{
		Endpoints:   registry.DefaultConfig.Endpoints,
		DialTimeout: registry.DefaultConfig.DialTimeout,
	})
	if err != nil {
		cancel()
		return nil, fmt.Errorf("failed to create etcd client: %v", err)
	}
	picker.etcdCli = cli

	// 启动服务发现
	if err := picker.startServiceDiscovery(); err != nil {
		cancel()
		cli.Close()
		return nil, err
	}
	return picker, nil
}

// 服务发现
func (p *ClientPickers) startServiceDiscovery() error {
	// 先进行全量更新
	if err := p.fetchAllServices(); err != nil {
		return err
	}

	// 启动增量更新
	go p.watchServiceChanges()
	return nil
}

// fetchAllServices 启动时全量拉取已有节点
func (p *ClientPickers) fetchAllServices() error {
	ctx, cancel := context.WithTimeout(p.ctx, 3*time.Second)
	defer cancel()

	// GET 前缀，一次拿到所有已注册节点
	resp, err := p.etcdCli.Get(ctx, "/services/"+p.svcName, clientv3.WithPrefix())
	if err != nil {
		return fmt.Errorf("failed to get all services: %w", err)
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	for _, kv := range resp.Kvs {
		addr := string(kv.Value)
		if addr != "" && addr != p.selfaddr { // 跳过自己
			p.set(addr)
		}
	}
	return nil
}

// watchServiceChanges 运行中监听节点增减
func (p *ClientPickers) watchServiceChanges() {
	watcher := clientv3.NewWatcher(p.etcdCli)
	watchChan := watcher.Watch(p.ctx, "/services/"+p.svcName, clientv3.WithPrefix())

	for {
		select {
		case <-p.ctx.Done(): // Close() 调 cancel 后从这里退出，防 goroutine 泄漏
			watcher.Close()
			return
		case resp := <-watchChan:
			p.handleWatchEvents(resp.Events)
		}
	}
}

// handleWatchEvents 处理监听到的事件
func (p *ClientPickers) handleWatchEvents(events []*clientv3.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, event := range events {
		addr := string(event.Kv.Value)
		if addr == p.selfaddr { // 跳过自己
			continue
		}
		switch event.Type {
		case clientv3.EventTypePut: // 新节点上线
			if _, exists := p.clients[addr]; !exists {
				p.set(addr)
			}
		case clientv3.EventTypeDelete: // 节点下线（租约过期/优雅退出）
			if client, exists := p.clients[addr]; exists {
				client.Close()
				p.remove(addr)
			}
		}
	}
}

// set 建立到某节点的客户端并入哈希环（调用方须持锁）
func (p *ClientPickers) set(addr string) {
	client, err := NewClient(addr) // ← 你的签名只要 addr
	if err != nil {
		logrus.Errorf("failed to create client for %s: %v", addr, err)
		return
	}
	p.consHash.Add(addr)
	p.clients[addr] = client
}

// remove 出哈希环并删除客户端（调用方须持锁）
func (p *ClientPickers) remove(addr string) {
	p.consHash.Remove(addr)
	delete(p.clients, addr)
}

// PickPeer 给一个 key 选出负责的节点
func (p *ClientPickers) PickPeer(key string) (Peer, bool, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	if addr := p.consHash.Get(key); addr != "" {
		if client, ok := p.clients[addr]; ok {
			return client, true, addr == p.selfaddr // 第三个返回值 = 是否归自己
		}
	}
	return nil, false, false
}

// Close 释放所有资源
func (p *ClientPickers) Close() error {
	p.cancel() // 触发 watchServiceChanges 退出

	p.mu.Lock()
	defer p.mu.Unlock()
	for _, client := range p.clients {
		client.Close()
	}
	return p.etcdCli.Close()
}
