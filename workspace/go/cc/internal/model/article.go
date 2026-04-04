package model

import (
	"time"
)

// Article 表示博客文章
type Article struct {
	ID          uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Title       string    `gorm:"type:text;not null" json:"title"`
	Slug        string    `gorm:"type:text;unique;not null" json:"slug"`
	ContentMD   string    `gorm:"type:text;not null" json:"content_md"`
	ContentHTML string    `gorm:"type:text;not null" json:"content_html"`
	Summary     string    `gorm:"type:text" json:"summary"`
	CategoryID  *uint     `gorm:"index" json:"category_id"`
	IsPublished bool      `gorm:"default:true" json:"is_published"`
	ViewCount   int       `gorm:"default:0" json:"view_count"`
	CreatedAt   time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt   time.Time `gorm:"autoUpdateTime" json:"updated_at"`
	PublishedAt time.Time `gorm:"default:CURRENT_TIMESTAMP" json:"published_at"`

	// 关联
	Category *Category `gorm:"foreignKey:CategoryID" json:"category,omitempty"`
	Tags     []Tag     `gorm:"many2many:article_tags;" json:"tags,omitempty"`
	Comments []Comment `gorm:"foreignKey:ArticleID;constraint:OnDelete:CASCADE" json:"comments,omitempty"`
}

// TableName 返回数据库表名
func (Article) TableName() string {
	return "articles"
}