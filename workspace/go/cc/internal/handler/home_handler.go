package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// HomeHandler 处理主页请求
func HomeHandler(c *gin.Context) {
	c.HTML(http.StatusOK, "index.html", gin.H{
		"title": "个人博客",
	})
}