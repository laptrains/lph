package database

import (
	"fmt"
	"personal-blog/internal/config"
	"personal-blog/internal/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// InitDB 初始化数据库连接并执行自动迁移
// 参数：
//   - cfg: 应用程序配置
// 返回值：
//   - *gorm.DB: 数据库连接实例
//   - error: 初始化过程中遇到的错误
func InitDB(cfg *config.Config) (*gorm.DB, error) {
	// 配置GORM日志级别
	gormConfig := &gorm.Config{}
	if cfg.Debug {
		gormConfig.Logger = logger.Default.LogMode(logger.Info)
	} else {
		gormConfig.Logger = logger.Default.LogMode(logger.Warn)
	}

	// 打开SQLite数据库连接
	db, err := gorm.Open(sqlite.Open(cfg.DBPath), gormConfig)
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}

	// 获取底层SQL连接
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("获取数据库连接失败: %w", err)
	}

	// 设置连接池参数
	sqlDB.SetMaxOpenConns(1) // SQLite是文件数据库，建议单个连接
	sqlDB.SetMaxIdleConns(1)

	// 执行自动迁移
	if err := autoMigrate(db); err != nil {
		return nil, fmt.Errorf("自动迁移失败: %w", err)
	}

	return db, nil
}

// autoMigrate 自动创建或更新数据库表结构
// 参数：
//   - db: 数据库连接
// 返回值：
//   - error: 迁移过程中遇到的错误
func autoMigrate(db *gorm.DB) error {
	return db.AutoMigrate(
		&model.Article{},
		&model.Category{},
		&model.Tag{},
		&model.ArticleTag{},
		&model.Comment{},
	)
}