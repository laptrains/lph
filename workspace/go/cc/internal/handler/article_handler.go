package handler

import (
	"net/http"
	"strconv"

	"personal-blog/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// ArticleHandler 文章处理器
type ArticleHandler struct {
	db *gorm.DB
}

// NewArticleHandler 创建文章处理器实例
func NewArticleHandler(db *gorm.DB) *ArticleHandler {
	return &ArticleHandler{db: db}
}

// ListArticles 获取文章列表
func (h *ArticleHandler) ListArticles(c *gin.Context) {
	var articles []model.Article
	if err := h.db.Preload("Category").Preload("Tags").Find(&articles).Error; err != nil {
		c.HTML(http.StatusInternalServerError, "error.html", gin.H{
			"error": "获取文章列表失败",
		})
		return
	}

	c.HTML(http.StatusOK, "articles/list.html", gin.H{
		"title":    "文章列表",
		"articles": articles,
	})
}

// ShowArticle 显示单篇文章
func (h *ArticleHandler) ShowArticle(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "无效的文章ID",
		})
		return
	}

	var article model.Article
	if err := h.db.Preload("Category").Preload("Tags").Preload("Comments", "is_visible = ?", true).First(&article, id).Error; err != nil {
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

	// 增加阅读计数
	h.db.Model(&article).Update("view_count", gorm.Expr("view_count + ?", 1))

	c.HTML(http.StatusOK, "articles/show.html", gin.H{
		"title":   article.Title,
		"article": article,
	})
}

// NewArticle 显示新建文章表单
func (h *ArticleHandler) NewArticle(c *gin.Context) {
	var categories []model.Category
	h.db.Find(&categories)

	var tags []model.Tag
	h.db.Find(&tags)

	c.HTML(http.StatusOK, "articles/new.html", gin.H{
		"title":      "新建文章",
		"categories": categories,
		"tags":       tags,
	})
}

// CreateArticle 创建文章
func (h *ArticleHandler) CreateArticle(c *gin.Context) {
	var form struct {
		Title       string   `form:"title" binding:"required"`
		Slug        string   `form:"slug" binding:"required"`
		ContentMD   string   `form:"content_md" binding:"required"`
		CategoryID  *uint    `form:"category_id"`
		TagIDs      []uint   `form:"tag_ids[]"`
		IsPublished bool     `form:"is_published"`
	}

	if err := c.ShouldBind(&form); err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "表单数据无效",
		})
		return
	}

	article := model.Article{
		Title:       form.Title,
		Slug:        form.Slug,
		ContentMD:   form.ContentMD,
		ContentHTML: form.ContentMD, // 暂时直接使用Markdown，后续需要转换
		CategoryID:  form.CategoryID,
		IsPublished: form.IsPublished,
	}

	// 开启事务
	tx := h.db.Begin()

	// 创建文章
	if err := tx.Create(&article).Error; err != nil {
		tx.Rollback()
		c.HTML(http.StatusInternalServerError, "error.html", gin.H{
			"error": "创建文章失败",
		})
		return
	}

	// 关联标签
	if len(form.TagIDs) > 0 {
		var tags []model.Tag
		if err := tx.Find(&tags, form.TagIDs).Error; err != nil {
			tx.Rollback()
			c.HTML(http.StatusInternalServerError, "error.html", gin.H{
				"error": "关联标签失败",
			})
			return
		}
		if err := tx.Model(&article).Association("Tags").Replace(tags); err != nil {
			tx.Rollback()
			c.HTML(http.StatusInternalServerError, "error.html", gin.H{
				"error": "关联标签失败",
			})
			return
		}
	}

	tx.Commit()

	c.Redirect(http.StatusFound, "/articles/"+strconv.FormatUint(uint64(article.ID), 10))
}

// EditArticle 显示编辑文章表单
func (h *ArticleHandler) EditArticle(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "无效的文章ID",
		})
		return
	}

	var article model.Article
	if err := h.db.Preload("Tags").First(&article, id).Error; err != nil {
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

	var categories []model.Category
	h.db.Find(&categories)

	var tags []model.Tag
	h.db.Find(&tags)

	c.HTML(http.StatusOK, "articles/edit.html", gin.H{
		"title":      "编辑文章",
		"article":    article,
		"categories": categories,
		"tags":       tags,
	})
}

// UpdateArticle 更新文章
func (h *ArticleHandler) UpdateArticle(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "无效的文章ID",
		})
		return
	}

	var form struct {
		Title       string   `form:"title" binding:"required"`
		Slug        string   `form:"slug" binding:"required"`
		ContentMD   string   `form:"content_md" binding:"required"`
		CategoryID  *uint    `form:"category_id"`
		TagIDs      []uint   `form:"tag_ids[]"`
		IsPublished bool     `form:"is_published"`
	}

	if err := c.ShouldBind(&form); err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "表单数据无效",
		})
		return
	}

	var article model.Article
	if err := h.db.First(&article, id).Error; err != nil {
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

	// 开启事务
	tx := h.db.Begin()

	// 更新文章
	article.Title = form.Title
	article.Slug = form.Slug
	article.ContentMD = form.ContentMD
	article.ContentHTML = form.ContentMD // 暂时直接使用Markdown
	article.CategoryID = form.CategoryID
	article.IsPublished = form.IsPublished

	if err := tx.Save(&article).Error; err != nil {
		tx.Rollback()
		c.HTML(http.StatusInternalServerError, "error.html", gin.H{
			"error": "更新文章失败",
		})
		return
	}

	// 更新标签关联
	if len(form.TagIDs) > 0 {
		var tags []model.Tag
		if err := tx.Find(&tags, form.TagIDs).Error; err != nil {
			tx.Rollback()
			c.HTML(http.StatusInternalServerError, "error.html", gin.H{
				"error": "关联标签失败",
			})
			return
		}
		if err := tx.Model(&article).Association("Tags").Replace(tags); err != nil {
			tx.Rollback()
			c.HTML(http.StatusInternalServerError, "error.html", gin.H{
				"error": "关联标签失败",
			})
			return
		}
	} else {
		// 清空标签关联
		if err := tx.Model(&article).Association("Tags").Clear(); err != nil {
			tx.Rollback()
			c.HTML(http.StatusInternalServerError, "error.html", gin.H{
				"error": "清空标签失败",
			})
			return
		}
	}

	tx.Commit()

	c.Redirect(http.StatusFound, "/articles/"+strconv.FormatUint(uint64(article.ID), 10))
}

// DeleteArticle 删除文章
func (h *ArticleHandler) DeleteArticle(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "无效的文章ID",
		})
		return
	}

	if err := h.db.Delete(&model.Article{}, id).Error; err != nil {
		c.HTML(http.StatusInternalServerError, "error.html", gin.H{
			"error": "删除文章失败",
		})
		return
	}

	c.Redirect(http.StatusFound, "/articles")
}