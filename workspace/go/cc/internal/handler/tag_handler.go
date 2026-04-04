package handler

import (
	"net/http"
	"strconv"

	"personal-blog/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// TagHandler 标签处理器
type TagHandler struct {
	db *gorm.DB
}

// NewTagHandler 创建标签处理器实例
func NewTagHandler(db *gorm.DB) *TagHandler {
	return &TagHandler{db: db}
}

// ListTags 获取标签列表
func (h *TagHandler) ListTags(c *gin.Context) {
	var tags []model.Tag
	if err := h.db.Preload("Articles").Find(&tags).Error; err != nil {
		c.HTML(http.StatusInternalServerError, "error.html", gin.H{
			"error": "获取标签列表失败",
		})
		return
	}

	c.HTML(http.StatusOK, "tags/list.html", gin.H{
		"title": "标签管理",
		"tags":  tags,
	})
}

// ShowTag 显示标签详情
func (h *TagHandler) ShowTag(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "无效的标签ID",
		})
		return
	}

	var tag model.Tag
	if err := h.db.Preload("Articles").First(&tag, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.HTML(http.StatusNotFound, "error.html", gin.H{
				"error": "标签不存在",
			})
		} else {
			c.HTML(http.StatusInternalServerError, "error.html", gin.H{
				"error": "获取标签失败",
			})
		}
		return
	}

	c.HTML(http.StatusOK, "tags/show.html", gin.H{
		"title": tag.Name,
		"tag":   tag,
	})
}

// NewTag 显示新建标签表单
func (h *TagHandler) NewTag(c *gin.Context) {
	c.HTML(http.StatusOK, "tags/new.html", gin.H{
		"title": "新建标签",
	})
}

// CreateTag 创建标签
func (h *TagHandler) CreateTag(c *gin.Context) {
	var form struct {
		Name string `form:"name" binding:"required"`
		Slug string `form:"slug" binding:"required"`
	}

	if err := c.ShouldBind(&form); err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "表单数据无效",
		})
		return
	}

	tag := model.Tag{
		Name: form.Name,
		Slug: form.Slug,
	}

	if err := h.db.Create(&tag).Error; err != nil {
		c.HTML(http.StatusInternalServerError, "error.html", gin.H{
			"error": "创建标签失败",
		})
		return
	}

	c.Redirect(http.StatusFound, "/tags")
}

// EditTag 显示编辑标签表单
func (h *TagHandler) EditTag(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "无效的标签ID",
		})
		return
	}

	var tag model.Tag
	if err := h.db.First(&tag, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.HTML(http.StatusNotFound, "error.html", gin.H{
				"error": "标签不存在",
			})
		} else {
			c.HTML(http.StatusInternalServerError, "error.html", gin.H{
				"error": "获取标签失败",
			})
		}
		return
	}

	c.HTML(http.StatusOK, "tags/edit.html", gin.H{
		"title": "编辑标签",
		"tag":   tag,
	})
}

// UpdateTag 更新标签
func (h *TagHandler) UpdateTag(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "无效的标签ID",
		})
		return
	}

	var form struct {
		Name string `form:"name" binding:"required"`
		Slug string `form:"slug" binding:"required"`
	}

	if err := c.ShouldBind(&form); err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "表单数据无效",
		})
		return
	}

	var tag model.Tag
	if err := h.db.First(&tag, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.HTML(http.StatusNotFound, "error.html", gin.H{
				"error": "标签不存在",
			})
		} else {
			c.HTML(http.StatusInternalServerError, "error.html", gin.H{
				"error": "获取标签失败",
			})
		}
		return
	}

	tag.Name = form.Name
	tag.Slug = form.Slug

	if err := h.db.Save(&tag).Error; err != nil {
		c.HTML(http.StatusInternalServerError, "error.html", gin.H{
			"error": "更新标签失败",
		})
		return
	}

	c.Redirect(http.StatusFound, "/tags")
}

// DeleteTag 删除标签
func (h *TagHandler) DeleteTag(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "无效的标签ID",
		})
		return
	}

	// 检查是否有文章使用此标签
	var count int64
	h.db.Model(&model.ArticleTag{}).Where("tag_id = ?", id).Count(&count)
	if count > 0 {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "无法删除标签，仍有文章使用此标签",
		})
		return
	}

	if err := h.db.Delete(&model.Tag{}, id).Error; err != nil {
		c.HTML(http.StatusInternalServerError, "error.html", gin.H{
			"error": "删除标签失败",
		})
		return
	}

	c.Redirect(http.StatusFound, "/tags")
}