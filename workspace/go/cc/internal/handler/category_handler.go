package handler

import (
	"net/http"
	"strconv"

	"personal-blog/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// CategoryHandler 分类处理器
type CategoryHandler struct {
	db *gorm.DB
}

// NewCategoryHandler 创建分类处理器实例
func NewCategoryHandler(db *gorm.DB) *CategoryHandler {
	return &CategoryHandler{db: db}
}

// ListCategories 获取分类列表
func (h *CategoryHandler) ListCategories(c *gin.Context) {
	var categories []model.Category
	if err := h.db.Preload("Articles").Find(&categories).Error; err != nil {
		c.HTML(http.StatusInternalServerError, "error.html", gin.H{
			"error": "获取分类列表失败",
		})
		return
	}

	c.HTML(http.StatusOK, "categories/list.html", gin.H{
		"title":      "分类管理",
		"categories": categories,
	})
}

// ShowCategory 显示分类详情
func (h *CategoryHandler) ShowCategory(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "无效的分类ID",
		})
		return
	}

	var category model.Category
	if err := h.db.Preload("Articles").First(&category, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.HTML(http.StatusNotFound, "error.html", gin.H{
				"error": "分类不存在",
			})
		} else {
			c.HTML(http.StatusInternalServerError, "error.html", gin.H{
				"error": "获取分类失败",
			})
		}
		return
	}

	c.HTML(http.StatusOK, "categories/show.html", gin.H{
		"title":    category.Name,
		"category": category,
	})
}

// NewCategory 显示新建分类表单
func (h *CategoryHandler) NewCategory(c *gin.Context) {
	c.HTML(http.StatusOK, "categories/new.html", gin.H{
		"title": "新建分类",
	})
}

// CreateCategory 创建分类
func (h *CategoryHandler) CreateCategory(c *gin.Context) {
	var form struct {
		Name        string `form:"name" binding:"required"`
		Slug        string `form:"slug" binding:"required"`
		Description string `form:"description"`
	}

	if err := c.ShouldBind(&form); err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "表单数据无效",
		})
		return
	}

	category := model.Category{
		Name:        form.Name,
		Slug:        form.Slug,
		Description: form.Description,
	}

	if err := h.db.Create(&category).Error; err != nil {
		c.HTML(http.StatusInternalServerError, "error.html", gin.H{
			"error": "创建分类失败",
		})
		return
	}

	c.Redirect(http.StatusFound, "/categories")
}

// EditCategory 显示编辑分类表单
func (h *CategoryHandler) EditCategory(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "无效的分类ID",
		})
		return
	}

	var category model.Category
	if err := h.db.First(&category, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.HTML(http.StatusNotFound, "error.html", gin.H{
				"error": "分类不存在",
			})
		} else {
			c.HTML(http.StatusInternalServerError, "error.html", gin.H{
				"error": "获取分类失败",
			})
		}
		return
	}

	c.HTML(http.StatusOK, "categories/edit.html", gin.H{
		"title":    "编辑分类",
		"category": category,
	})
}

// UpdateCategory 更新分类
func (h *CategoryHandler) UpdateCategory(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "无效的分类ID",
		})
		return
	}

	var form struct {
		Name        string `form:"name" binding:"required"`
		Slug        string `form:"slug" binding:"required"`
		Description string `form:"description"`
	}

	if err := c.ShouldBind(&form); err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "表单数据无效",
		})
		return
	}

	var category model.Category
	if err := h.db.First(&category, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.HTML(http.StatusNotFound, "error.html", gin.H{
				"error": "分类不存在",
			})
		} else {
			c.HTML(http.StatusInternalServerError, "error.html", gin.H{
				"error": "获取分类失败",
			})
		}
		return
	}

	category.Name = form.Name
	category.Slug = form.Slug
	category.Description = form.Description

	if err := h.db.Save(&category).Error; err != nil {
		c.HTML(http.StatusInternalServerError, "error.html", gin.H{
			"error": "更新分类失败",
		})
		return
	}

	c.Redirect(http.StatusFound, "/categories")
}

// DeleteCategory 删除分类
func (h *CategoryHandler) DeleteCategory(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "无效的分类ID",
		})
		return
	}

	// 检查是否有文章使用此分类
	var count int64
	h.db.Model(&model.Article{}).Where("category_id = ?", id).Count(&count)
	if count > 0 {
		c.HTML(http.StatusBadRequest, "error.html", gin.H{
			"error": "无法删除分类，仍有文章使用此分类",
		})
		return
	}

	if err := h.db.Delete(&model.Category{}, id).Error; err != nil {
		c.HTML(http.StatusInternalServerError, "error.html", gin.H{
			"error": "删除分类失败",
		})
		return
	}

	c.Redirect(http.StatusFound, "/categories")
}