package model

import (
	"time"
)

// Tag 表示文章标签
type Tag struct {
	ID        uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Name      string    `gorm:"type:text;unique;not null" json:"name"`
	Slug      string    `gorm:"type:text;unique;not null" json:"slug"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`

	// 关联
	Articles []Article `gorm:"many2many:article_tags;" json:"articles,omitempty"`
}

// TableName 返回数据库表名
func (Tag) TableName() string {
	return "tags"
}