package server

import (
	"context"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"personal-blog/internal/config"
	"personal-blog/internal/handler"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Server 封装HTTP服务器
type Server struct {
	cfg    *config.Config
	db     *gorm.DB
	router *gin.Engine
	server *http.Server
}

// NewServer 创建新的HTTP服务器实例
func NewServer(cfg *config.Config, db *gorm.DB) *Server {
	// 设置Gin模式
	if cfg.Debug {
		gin.SetMode(gin.DebugMode)
	} else {
		gin.SetMode(gin.ReleaseMode)
	}

	router := gin.Default()

	// 设置模板函数
	router.SetFuncMap(template.FuncMap{
		"safeHTML": func(str string) template.HTML {
			return template.HTML(str)
		},
	})

	// 加载HTML模板（使用跨平台路径）
	router.LoadHTMLGlob(strings.ReplaceAll(filepath.Join("web", "templates", "*.html"), "\\", "/"))
	router.LoadHTMLGlob(strings.ReplaceAll(filepath.Join("web", "templates", "articles", "*.html"), "\\", "/"))
	router.LoadHTMLGlob(strings.ReplaceAll(filepath.Join("web", "templates", "categories", "*.html"), "\\", "/"))
	router.LoadHTMLGlob(strings.ReplaceAll(filepath.Join("web", "templates", "tags", "*.html"), "\\", "/"))

	srv := &Server{
		cfg:    cfg,
		db:     db,
		router: router,
	}

	// 注册中间件和路由
	srv.setupMiddleware()
	srv.setupRoutes()

	return srv
}

// setupMiddleware 设置全局中间件
func (s *Server) setupMiddleware() {
	// 恢复中间件
	s.router.Use(gin.Recovery())

	// 日志中间件
	s.router.Use(gin.Logger())

	// 静态文件服务
	s.router.Static("/static", "web/static")
	s.router.StaticFile("/favicon.ico", "web/static/favicon.ico")
}

// setupRoutes 设置应用路由
func (s *Server) setupRoutes() {
	// 创建处理器实例
	articleHandler := handler.NewArticleHandler(s.db)
	categoryHandler := handler.NewCategoryHandler(s.db)
	tagHandler := handler.NewTagHandler(s.db)
	commentHandler := handler.NewCommentHandler(s.db)

	// 主页
	s.router.GET("/", handler.HomeHandler)

	// 评论路由（需要在文章路由之前定义，避免路径冲突）
	s.router.POST("/articles/:id/comments", commentHandler.CreateComment)
	s.router.POST("/articles/:id/comments/:comment_id/delete", commentHandler.DeleteComment)

	// 文章路由
	s.router.GET("/articles", articleHandler.ListArticles)
	s.router.GET("/articles/new", articleHandler.NewArticle)
	s.router.POST("/articles", articleHandler.CreateArticle)
	s.router.GET("/articles/:id", articleHandler.ShowArticle)
	s.router.GET("/articles/:id/edit", articleHandler.EditArticle)
	s.router.POST("/articles/:id", articleHandler.UpdateArticle) // 使用POST模拟PUT
	s.router.POST("/articles/:id/delete", articleHandler.DeleteArticle)

	// 分类路由
	s.router.GET("/categories", categoryHandler.ListCategories)
	s.router.GET("/categories/new", categoryHandler.NewCategory)
	s.router.POST("/categories", categoryHandler.CreateCategory)
	s.router.GET("/categories/:id", categoryHandler.ShowCategory)
	s.router.GET("/categories/:id/edit", categoryHandler.EditCategory)
	s.router.POST("/categories/:id", categoryHandler.UpdateCategory)
	s.router.POST("/categories/:id/delete", categoryHandler.DeleteCategory)

	// 标签路由
	s.router.GET("/tags", tagHandler.ListTags)
	s.router.GET("/tags/new", tagHandler.NewTag)
	s.router.POST("/tags", tagHandler.CreateTag)
	s.router.GET("/tags/:id", tagHandler.ShowTag)
	s.router.GET("/tags/:id/edit", tagHandler.EditTag)
	s.router.POST("/tags/:id", tagHandler.UpdateTag)
	s.router.POST("/tags/:id/delete", tagHandler.DeleteTag)

	// 健康检查
	s.router.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status": "ok",
			"time":   time.Now().Format(time.RFC3339),
		})
	})

	// 404处理
	s.router.NoRoute(func(c *gin.Context) {
		c.HTML(http.StatusNotFound, "404.html", nil)
	})
}

// Start 启动HTTP服务器
func (s *Server) Start() error {
	// 创建HTTP服务器
	s.server = &http.Server{
		Addr:    s.cfg.Addr,
		Handler: s.router,
	}

	// 优雅关闭
	go s.gracefulShutdown()

	// 启动服务器
	log.Printf("HTTP服务器启动在 %s", s.cfg.Addr)
	if err := s.server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("服务器启动失败: %w", err)
	}

	return nil
}

// gracefulShutdown 处理优雅关闭
func (s *Server) gracefulShutdown() {
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	<-quit
	log.Println("正在关闭服务器...")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := s.server.Shutdown(ctx); err != nil {
		log.Fatalf("服务器关闭失败: %v", err)
	}

	log.Println("服务器已关闭")
}