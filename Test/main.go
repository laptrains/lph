package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"time"

	cache "github.com/lph/go-cache/lphcache"
)

// 模拟的"数据库"——回源时从这里查
var db = map[string]string{
	"Tom":  "630",
	"Jack": "589",
	"Sam":  "567",
}

func main() {
	var port int
	var query bool
	flag.IntVar(&port, "port", 8001, "本节点端口")
	flag.BoolVar(&query, "query", false, "是否由本节点发起查询")
	flag.Parse()

	addrs := []string{"localhost:8001", "localhost:8002"} // 写死两个节点
	self := fmt.Sprintf("localhost:%d", port)

	// 1. 回源逻辑：查不到就查 db，并打日志（好观察"谁查了 DB"）
	getter := cache.GetterFunc(func(ctx context.Context, key string) ([]byte, error) {
		log.Printf("[%s] >>> 本地回源查 DB: key=%s", self, key)
		if v, ok := db[key]; ok {
			return []byte(v), nil
		}
		return nil, fmt.Errorf("%q not in DB", key)
	})
	group := cache.NewGroup("scores", 2<<10, getter)

	// 2. 建 picker 并注册进 group（有了它才走分布式）
	picker, err := cache.NewClientPicker(self, addrs)
	if err != nil {
		log.Fatalf("new picker: %v", err)
	}
	group.Register(picker)

	// 3. 启动本节点的 gRPC server（后台阻塞运行）
	server := cache.NewServer(self)
	go func() {
		if err := server.Start(); err != nil {
			log.Fatalf("server start: %v", err)
		}
	}()

	// 只服务、不查询的节点，停在这里
	if !query {
		log.Printf("[%s] 服务节点就绪，等待请求...", self)
		select {}
	}

	// 4. 查询节点：等两边都起来，再依次查 3 个 key
	time.Sleep(3 * time.Second)
	log.Printf("[%s] ===== 开始查询 =====", self)
	for _, k := range []string{"Tom", "Jack", "Sam"} {
		v, err := group.Get(context.Background(), k)
		if err != nil {
			log.Printf("[%s] get %s 失败: %v", self, k, err)
			continue
		}
		log.Printf("[%s] get %s = %s", self, k, v.String())
	}
	log.Printf("[%s] ===== 查询结束 =====", self)
	select {}
}
