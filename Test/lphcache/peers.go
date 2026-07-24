package lphcache

import "context"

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
