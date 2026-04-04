package config

import (
	"fmt"
	"os"
	"path/filepath"
)

// Config 存储应用程序的配置信息
type Config struct {
	// Addr HTTP服务器监听地址
	Addr string
	// DBPath SQLite数据库文件路径
	DBPath string
	// Debug 是否启用调试模式
	Debug bool
}

// Load 从环境变量和默认值加载配置
// 返回加载的配置和可能的错误
func Load() (*Config, error) {
	cfg := &Config{
		Addr:   getEnvOrDefault("BLOG_ADDR", "localhost:8080"),
		DBPath: getEnvOrDefault("BLOG_DB_PATH", "blog.db"),
		Debug:  getEnvOrDefaultBool("BLOG_DEBUG", false),
	}

	// 确保数据库文件目录存在
	dbDir := filepath.Dir(cfg.DBPath)
	if dbDir != "." && dbDir != "" {
		if err := os.MkdirAll(dbDir, 0755); err != nil {
			return nil, fmt.Errorf("创建数据库目录失败: %w", err)
		}
	}

	return cfg, nil
}

// getEnvOrDefault 从环境变量获取值，如果不存在则返回默认值
func getEnvOrDefault(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

// getEnvOrDefaultBool 从环境变量获取布尔值，如果不存在则返回默认值
func getEnvOrDefaultBool(key string, defaultValue bool) bool {
	if value := os.Getenv(key); value != "" {
		return value == "true" || value == "1" || value == "yes"
	}
	return defaultValue
}