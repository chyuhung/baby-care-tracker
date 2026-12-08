package main

import (
	"baby-care-tracker/database"
	"baby-care-tracker/handlers"
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

//go:embed dist
var embeddedDist embed.FS

func getEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// SPAHandler serves the SPA index.html for all non-API, non-asset routes
func SPAHandler(staticDir string) gin.HandlerFunc {
	subFS, _ := fs.Sub(embeddedDist, "dist")
	return func(c *gin.Context) {
		path := c.Request.URL.Path

		// Skip API and WebSocket
		if strings.HasPrefix(path, "/api") || path == "/ws" {
			c.Status(404)
			return
		}

		// If requesting a file that exists, serve it directly
		if staticDir != "" {
			filePath := filepath.Join(staticDir, filepath.Clean(strings.TrimPrefix(path, "/")))
			if info, err := os.Stat(filePath); err == nil && !info.IsDir() {
				http.ServeFile(c.Writer, c.Request, filePath)
				return
			}
		} else {
			// Embedded mode: try to serve the exact file first
			cleanPath := strings.TrimPrefix(path, "/")
			if cleanPath != "" {
				if _, err := embeddedDist.ReadFile("dist/" + cleanPath); err == nil {
					http.FileServer(http.FS(subFS)).ServeHTTP(c.Writer, c.Request)
					return
				}
			}
		}

		// Serve index.html for SPA
		// 必须每次协商：index.html 引用带内容 hash 的 assets，缓存住旧的就会指向
		// 已在新版本里删除的文件（表现为整个 App 白屏，且用户清缓存才能恢复）。
		c.Header("Cache-Control", "no-cache")
		if staticDir != "" {
			http.ServeFile(c.Writer, c.Request, filepath.Join(staticDir, "index.html"))
		} else {
			// Embedded mode: serve index.html for SPA
			data, err := embeddedDist.ReadFile("dist/index.html")
			if err != nil {
				c.Status(404)
				return
			}
			c.Data(200, "text/html; charset=utf-8", data)
		}
	}
}

func main() {
	// Create data directory
	dataDir := getEnv("DATA_DIR", "/app/data")
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		log.Fatal("无法创建数据目录:", err)
	}

	// Init DB
	dbPath := filepath.Join(dataDir, "app.db")
	if err := database.InitDB(dbPath); err != nil {
		log.Fatal("数据库初始化失败:", err)
	}

	// 每日快照：SQLite 是单文件放在数据卷里，宿主机磁盘坏 / 误删 / 容器卷清空
	// 就是孩子全部记录归零。备份失败不影响服务，只是少一份副本，故 fail-soft。
	if err := database.InitBackups(dbPath); err != nil {
		log.Printf("⚠️ 备份目录创建失败，自动备份已禁用: %v", err)
	} else {
		database.StartDailyBackup()
	}

	// Start WebSocket Hub
	go handlers.Hub.Run()

	// Config Gin
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	// 不用 gin.Default()：其访问日志原样打印 RawQuery，而 WebSocket 用
	// /ws?token=<JWT>（浏览器 WS 不能带 Authorization 头）连接，7 天有效期的 token
	// 会被写进 docker logs —— 能看日志的人即可冒充用户。这里保留默认格式但脱敏 token。
	r.Use(gin.LoggerWithFormatter(logFormatter), gin.Recovery())
	// 静态资源缓存：assets 文件名带内容 hash，内容一变名字就变，可放心一年 immutable
	// （否则每次冷启动都要多一轮 304 协商）；sw.js 必须每次校验，否则 Service Worker 更新延迟。
	r.Use(staticCacheControl)
	// 单实例直连、无反向代理：不信任任何代理头，c.ClientIP() 只取 RemoteAddr，
	// 杜绝伪造 X-Forwarded-For 绕过 /auth 与 /family 的每 IP 限流。
	_ = r.SetTrustedProxies(nil)

	// Health check：必须真的探一次库。只回 ok 的话，磁盘写满 / 库被锁死 /
	// 数据卷没挂上（容器内是空目录）时 Docker 仍报 healthy，故障要被用户投诉才发现。
	r.GET("/api/health", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
		defer cancel()
		if err := database.DB.PingContext(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "error": "数据库不可用"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok", "app": "Baby Care Tracker"})
	})

	// API routes
	api := r.Group("/api")
	{
		// 认证端点无鉴权保护，且可被脚本滥用（撞库 / 注册垃圾账号），加每 IP 限流
		api.POST("/auth/register", handlers.RateLimit(10, time.Minute), handlers.Register)
		api.POST("/auth/login", handlers.RateLimit(20, time.Minute), handlers.Login)

		protected := api.Group("")
		protected.Use(JWTAuth())
		{
			protected.GET("/me", handlers.GetCurrentUser)

			protected.GET("/babies", handlers.GetBabies)
			protected.GET("/babies/:id", handlers.GetBaby)
			protected.POST("/babies", handlers.CreateBaby)
			protected.PUT("/babies/:id", handlers.UpdateBaby)
			protected.DELETE("/babies/:id", handlers.DeleteBaby)
			protected.GET("/babies/:id/stats", handlers.GetStats)
			protected.GET("/babies/:id/trend", handlers.GetTrendStats)
			protected.GET("/babies/:id/latest-feeding", handlers.GetLatestFeeding)
			protected.GET("/babies/:id/latest-temperature", handlers.GetLatestTemperature)
			protected.GET("/babies/:id/latest-supplement", handlers.GetLatestSupplement)

			protected.GET("/babies/:id/records", handlers.GetRecords)
			protected.GET("/babies/:id/records/count", handlers.GetRecordsCount)
			protected.GET("/babies/:id/export", handlers.ExportRecords)
			protected.GET("/babies/:id/growth", handlers.GetGrowthRecords)
			protected.GET("/babies/:id/growth/stats", handlers.GetGrowthStats)
			protected.GET("/babies/:id/growth/reference", handlers.GetGrowthReference)
			protected.POST("/babies/:id/growth", handlers.CreateGrowthRecord)
			protected.PUT("/growth/:id", handlers.UpdateGrowthRecord)
			protected.DELETE("/growth/:id", handlers.DeleteGrowthRecord)
			protected.POST("/babies/:id/feeding", handlers.CreateFeeding)
			protected.POST("/babies/:id/diaper", handlers.CreateDiaper)
			protected.POST("/babies/:id/sleep/start", handlers.StartSleep)
			protected.PUT("/babies/:id/sleep/:sid/stop", handlers.StopSleep)
			protected.GET("/babies/:id/sleep/current", handlers.GetCurrentSleep)
			protected.POST("/babies/:id/temperature", handlers.CreateTemperature)
			protected.POST("/babies/:id/supplement", handlers.CreateSupplement)
			protected.POST("/babies/:id/outdoor/start", handlers.StartOutdoor)
			protected.PUT("/babies/:id/outdoor/:oid/stop", handlers.StopOutdoor)
			protected.GET("/babies/:id/outdoor/current", handlers.GetCurrentOutdoor)
			protected.GET("/records/:id", handlers.GetRecord)
			protected.PUT("/records/:id", handlers.UpdateRecord)
			protected.DELETE("/records/:id", handlers.DeleteRecord)

			protected.GET("/family", handlers.GetMyFamily)
			protected.POST("/family/join", handlers.RateLimit(10, time.Minute), handlers.JoinFamily)
			protected.POST("/family/leave", handlers.LeaveFamily)
			protected.POST("/family/regenerate-code", handlers.RateLimit(5, time.Minute), handlers.RegenerateInviteCode)

			// 整库快照下载（含账号与全部记录，与 CSV/PDF 导出是两种东西）
			protected.GET("/backup", handlers.DownloadBackup)
		}
	}

	// Favicon
	r.GET("/favicon.ico", func(c *gin.Context) {
		c.Data(200, "image/svg+xml", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><text y=".9em" font-size="90">👶</text></svg>`))
	})

	// WebSocket
	r.GET("/ws", handlers.HandleWebSocket)

	// SPA static files - use external dir if available, else embedded
	staticDir := getDistDir()
	if staticDir != "" {
		log.Printf("📁 使用前端资源: %s", staticDir)
		r.Static("/assets", filepath.Join(staticDir, "assets"))
	} else {
		log.Println("📦 使用内嵌前端资源")
	}

	// SPA catch-all: must be last route registered
	r.NoRoute(SPAHandler(staticDir))

	port := getEnv("PORT", "8080")
	srv := &http.Server{Addr: ":" + port, Handler: r}

	// 不用 r.Run()：它没有退出路径。docker stop / compose down 发 SIGTERM 后
	// 直接 SIGKILL，正在写的记录被截断、WAL 只能靠下次启动回滚恢复。
	serverErr := make(chan error, 1)
	go func() {
		log.Printf("🚀 Baby Care Tracker 启动中: http://0.0.0.0:%s", port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-serverErr:
		log.Fatal("服务器启动失败:", err)
	case sig := <-quit:
		log.Printf("⏹️ 收到 %s，正在优雅关闭…", sig)
	}

	// 给在途请求 10s 收尾（WebSocket 是 hijacked 连接，Shutdown 不等它，不会卡住）
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("⚠️ 优雅关闭超时，强制退出: %v", err)
	}
	database.Close()
	log.Println("👋 已退出")
}

// staticCacheControl 给静态资源打缓存头（SPA 的 index.html 由 SPAHandler 单独处理）
func staticCacheControl(c *gin.Context) {
	p := c.Request.URL.Path
	switch {
	case strings.HasPrefix(p, "/assets/"):
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
	case p == "/sw.js":
		c.Header("Cache-Control", "no-cache")
	}
	c.Next()
}

// logFormatter 复刻 gin 默认访问日志，但对 query 中的令牌脱敏（见 main 里的说明）。
// 注意用 Request.URL.Path 拼 query，而不是 gin 的 p.Path —— 后者已经带上了 RawQuery，
// 再拼一次会变成 /ws?token=x?token=*** 这种半脱敏的怪东西。
func logFormatter(p gin.LogFormatterParams) string {
	path := p.Request.URL.Path
	if q := p.Request.URL.RawQuery; q != "" {
		path += "?" + redactToken(q)
	}
	return fmt.Sprintf("[GIN] %s | %3d | %13v | %15s | %-7s %s\n",
		p.TimeStamp.Format("2006/01/02 - 15:04:05"), p.StatusCode, p.Latency, p.ClientIP, p.Method, path)
}

// redactToken 把 token=/access_token= 的值替换成 ***，其余参数原样保留
func redactToken(raw string) string {
	parts := strings.Split(raw, "&")
	for i, kv := range parts {
		k, _, ok := strings.Cut(kv, "=")
		if ok && (strings.EqualFold(k, "token") || strings.EqualFold(k, "access_token")) {
			parts[i] = k + "=***"
		}
	}
	return strings.Join(parts, "&")
}

func getDistDir() string {
	for _, dir := range []string{"frontend/dist", "dist"} {
		if fileExists(filepath.Join(dir, "index.html")) {
			return dir
		}
	}
	return ""
}

// JWT middleware
func JWTAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.JSON(401, gin.H{"error": "未登录"})
			c.Abort()
			return
		}

		tokenString := strings.TrimPrefix(authHeader, "Bearer ")
		if tokenString == authHeader {
			c.JSON(401, gin.H{"error": "Token格式错误"})
			c.Abort()
			return
		}

		token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
			return handlers.JWTSecret, nil
		})
		if err != nil || !token.Valid {
			c.JSON(401, gin.H{"error": "Token无效或已过期"})
			c.Abort()
			return
		}

		claims, ok := token.Claims.(jwt.MapClaims)
		if !ok {
			c.JSON(401, gin.H{"error": "Token解析失败"})
			c.Abort()
			return
		}

		uid, ok := claims["uid"].(float64)
		if !ok {
			c.JSON(401, gin.H{"error": "Token缺少用户信息"})
			c.Abort()
			return
		}

		c.Set("user_id", int64(uid))
		handlers.EnsureUserHasFamily(int64(uid))
		c.Next()
	}
}
