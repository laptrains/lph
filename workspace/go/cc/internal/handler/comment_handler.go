package handler

import (
	"net/http"
	"strconv"

	"personal-blog/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// CommentHandler 评论处理器
type CommentHandler struct {
	db *gorm.DB
}

// NewCommentHandler 创建评论处理器实例
func NewCommentHandler(db *gorm.DB) *CommentHandler {
	return &CommentHandler{db: db}
}

// CreateComment 创建评论
func (h *CommentHandler) CreateComment(c *gin.Context) {
	articleID, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "无效的文章ID",
		})
		return
	}

	// 检查文章是否存在
	var article model.Article
	if err := h.db.First(&article, articleID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.HTML(http.StatusNotFound, "error.html", gin.H{
				"error": "文章不存在",
			})
		} else {
			c.HTML(http.StatusInternalServerError, "error.html", gin.H{
				"error": "获取文章失败",
			})
		}
		return
	}

	var form struct {
		Author  string `form:"author" binding:"required"`
		Content string `form:"content" binding:"required"`
	}

	if err := c.ShouldBind(&form); err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "评论数据无效",
		})
		return
	}

	comment := model.Comment{
		ArticleID: uint(articleID),
		Author:    form.Author,
		Content:   form.Content,
		IsVisible: true,
	}

	if err := h.db.Create(&comment).Error; err != nil {
		c.HTML(http.StatusInternalServerError, "error.html", gin.H{
			"error": "创建评论失败",
		})
		return
	}

	c.Redirect(http.StatusFound, "/articles/"+strconv.FormatUint(uint64(articleID), 10))
}

// DeleteComment 删除评论（标记为不可见）
func (h *CommentHandler) DeleteComment(c *gin.Context) {
	articleID, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "无效的文章ID",
		})
		return
	}

	commentID, err := strconv.ParseUint(c.Param("comment_id"), 10, 32)
	if err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "无效的评论ID",
		})
		return
	}

	// 检查评论是否存在且属于指定文章
	var comment model.Comment
	if err := h.db.Where("id = ? AND article_id = ?", commentID, articleID).First(&comment).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.HTML(http.StatusNotFound, "error.html", gin.H{
				"error": "评论不存在",
			})
		} else {
			c.HTML(http.StatusInternalServerError, "error.html", gin.H{
				"error": "获取评论失败",
			})
		}
		return
	}

	// 标记为不可见（软删除）
	comment.IsVisible = false
	if err := h.db.Save(&comment).Error; err != nil {
		c.HTML(http.StatusInternalServerError, "error.html", gin.H{
			"error": "删除评论失败",
		})
		return
	}

	c.Redirect(http.StatusFound, "/articles/"+strconv.FormatUint(uint64(articleID), 10))
}