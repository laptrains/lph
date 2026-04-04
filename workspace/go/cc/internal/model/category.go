package model

import (
	"time"
)

// Category 表示文章分类
type Category struct {
	ID          uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Name        string    `gorm:"type:text;unique;not null" json:"name"`
	Slug        string    `gorm:"type:text;unique;not null" json:"slug"`
	Description string    `gorm:"type:text" json:"description"`
	CreatedAt   time.Time `gorm:"autoCreateTime" json:"created_at"`

	// 关联
	Articles []Article `gorm:"foreignKey:CategoryID" json:"articles,omitempty"`
}

// TableName 返回数据库表名
func (Category) TableName() string {
	return "categories"
}