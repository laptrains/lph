package lphcache

import (
	"context"
	"fmt"
	"log"
	"net"

	pb "github.com/lph/go-cache/pb"
	"google.golang.org/grpc"
)

// Server把本地 Group 暴露成 gRPC 服务
type Server struct {
	pb.UnimplementedKamaCacheServer
	addr string
}

func NewServer(addr string) *Server {
	return &Server{addr: addr}
}

// Start：监听端口 + 注册服务 + 开始服务（阻塞）
func (s *Server) Start() error {
	listener, err := net.Listen("tcp", s.addr)
	if err != nil {
		fmt.Errorf("listen %s: %w", s.addr, err)
	}
	grpcServer := grpc.NewServer()
	pb.RegisterKamaCacheServer(grpcServer, s) // 把 s（实现了接口）挂到 gRPC
	log.Printf("[server] listening on %s", s.addr)
	return grpcServer.Serve(listener)
}

// Get：gRPC 请求入口。收到 → 查本地 Group
func (s *Server) Get(ctx context.Context, req *pb.Request) (*pb.ResponseForGet, error) {
	group := GetGroup(req.Group) // ← 用 Step 2 的全局表，按组名找 Group
	if group == nil {
		return nil, fmt.Errorf("group %s not found", req.Group)
	}
	view, err := group.Get(ctx, req.Key) // ← 本地缓存查询（Day 3 的逻辑）
	if err != nil {
		return nil, err
	}
	return &pb.ResponseForGet{Value: view.ByteSlice()}, nil
}

// Set / Delete 不用写！嵌入的 UnimplementedKamaCacheServer 已提供默认实现
// （返回"未实现"错误）。第一遍只打通 Get 即可。
