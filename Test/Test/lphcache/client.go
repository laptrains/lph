package lphcache

import (
	"context"
	"fmt"
	"time"

	pb "github.com/lph/go-cache/pb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type Client struct {
	addr       string
	conn       *grpc.ClientConn   // 底层 TCP 长连接
	grpcClient pb.KamaCacheClient // 生成的client桩
}

// 编译期断言：确保*client真的实现了Peer接口（没实现就编译不过）显示实现，不影响逻辑
var _ Peer = (*Client)(nil)

func NewClient(addr string) (*Client, error) {
	//1.// 拨号连到远程节点。insecure = 不用 TLS（第一遍图简单）
	conn, err := grpc.Dial(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", addr, err)
	}
	return &Client{
		addr:       addr,
		conn:       conn,
		grpcClient: pb.NewKamaCacheClient(conn),
	}, nil
}

// Get 向远程节点查询 group 下的 key，返回其值。
func (c *Client) Get(group, key string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	// 打包成 pb.Request 发出，拆 resp.Value 返回
	resp, err := c.grpcClient.Get(ctx, &pb.Request{Group: group, Key: key})
	if err != nil {
		return nil, fmt.Errorf("resp %s", err)
	}
	return resp.GetValue(), nil
}

// Set 向远程节点写入 group 下的 key=value
func (c *Client) Set(ctx context.Context, group, key string, value []byte) error {
	_, err := c.grpcClient.Set(ctx, &pb.Request{Group: group, Key: key, Value: value})
	if err != nil {
		return fmt.Errorf("response %s", err)
	}
	return nil
}

// Delete 删除远程节点上 group 下的 key，返回是否成功。
func (c *Client) Delete(group, key string) (bool, error) {
	ctx, cannel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cannel()
	resp, err := c.grpcClient.Delete(ctx, &pb.Request{Group: group, Key: key})
	if err != nil {
		return false, fmt.Errorf("resp %s", err)
	}
	return resp.GetValue(), nil
}

// Close 关闭底层 gRPC 连接。
func (c *Client) Close() error {
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}
