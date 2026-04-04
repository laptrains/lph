package model

// ArticleTag 表示文章和标签的关联表
type ArticleTag struct {
	ArticleID uint `gorm:"primaryKey" json:"article_id"`
	TagID     uint `gorm:"primaryKey" json:"tag_id"`
}

// TableName 返回数据库表名
func (ArticleTag) TableName() string {
	return "article_tags"
}