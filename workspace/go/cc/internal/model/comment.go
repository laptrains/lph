package model

import (
	"time"
)

// Comment 表示文章评论
type Comment struct {
	ID        uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	ArticleID uint      `gorm:"not null;index" json:"article_id"`
	Author    string    `gorm:"type:text" json:"author"`
	Content   string    `gorm:"type:text;not null" json:"content"`
	IsVisible bool      `gorm:"default:true" json:"is_visible"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updated_at"`

	// 关联
	Article *Article `gorm:"foreignKey:ArticleID;constraint:OnDelete:CASCADE" json:"article,omitempty"`
}

// TableName 返回数据库表名
func (Comment) TableName() string {
	return "comments"
}