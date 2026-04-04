package main

import (
	"log"

	"personal-blog/internal/config"
	"personal-blog/internal/database"
	"personal-blog/internal/server"
)

// main 是程序的主入口函数
// 负责初始化配置、数据库连接和启动HTTP服务器
func main() {
	// 加载配置
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	// 初始化数据库连接
	db, err := database.InitDB(cfg)
	if err != nil {
		log.Fatalf("初始化数据库失败: %v", err)
	}
	defer func() {
		sqlDB, _ := db.DB()
		sqlDB.Close()
	}()

	// 创建HTTP服务器
	srv := server.NewServer(cfg, db)

	// 启动HTTP服务器
	log.Printf("服务器启动在 http://%s", cfg.Addr)
	if err := srv.Start(); err != nil {
		log.Fatalf("启动服务器失败: %v", err)
	}
}