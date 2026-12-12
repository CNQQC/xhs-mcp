package main

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// setupRoutes 设置路由配置
func setupRoutes(appServer *AppServer) *gin.Engine {
	// 设置 Gin 模式
	gin.SetMode(gin.ReleaseMode)

	router := gin.New()
	router.Use(gin.LoggerWithConfig(gin.LoggerConfig{Skip: skipVerifyAccessLog}))
	router.Use(gin.Recovery())

	// 添加中间件
	router.Use(errorHandlingMiddleware())
	router.Use(corsMiddleware())

	// 健康检查
	router.GET("/health", healthHandler)

	// 验证网页。故意放在 Bearer 鉴权组之外：手机浏览器发不了 Authorization 头，
	// 路径里那个 32 字节随机 token 本身就是凭证（见 verify_link.go）。
	router.GET(verifyPathPrefix+":token", appServer.verifyPageHandler)
	router.GET(verifyPathPrefix+":token/state", appServer.verifyStateHandler)

	// MCP 端点 - 使用官方 SDK 的 Streamable HTTP Handler
	mcpHandler := mcp.NewStreamableHTTPHandler(
		func(r *http.Request) *mcp.Server {
			return appServer.mcpServer
		},
		&mcp.StreamableHTTPOptions{
			JSONResponse: true, // 支持 JSON 响应
			// 换取客户端可跳过 initialize 握手直接调工具。代价是服务端无法反向
			// 请求客户端（sampling / elicitation / roots），眼下一处都没用到；
			// 要用得先摘掉这行。
			Stateless: true,
		},
	)
	protected := router.Group("")
	protected.Use(authMiddleware(appServer.authToken))

	serveMCP := gin.WrapH(statelessMCPHandler(mcpHandler))
	protected.Any("/mcp", serveMCP)
	protected.Any("/mcp/*path", serveMCP)

	// API 路由组
	api := protected.Group("/api/v1")
	{
		api.GET("/login/status", appServer.checkLoginStatusHandler)
		api.GET("/login/qrcode", appServer.getLoginQrcodeHandler)
		api.DELETE("/login/cookies", appServer.deleteCookiesHandler)
		api.GET("/verification/qrcode", appServer.getVerificationQrcodeHandler)
		api.POST("/publish", appServer.publishHandler)
		api.POST("/publish_video", appServer.publishVideoHandler)
		api.GET("/feeds/list", appServer.listFeedsHandler)
		api.GET("/feeds/search", appServer.searchFeedsHandler)
		api.POST("/feeds/search", appServer.searchFeedsHandler)
		api.POST("/feeds/detail", appServer.getFeedDetailHandler)
		api.POST("/user/profile", appServer.userProfileHandler)
		api.POST("/feeds/comment", appServer.postCommentHandler)
		api.POST("/feeds/comment/reply", appServer.replyCommentHandler)
		api.POST("/feeds/like", appServer.likeFeedHandler)
		api.POST("/feeds/favorite", appServer.favoriteFeedHandler)
		api.GET("/user/me", appServer.myProfileHandler)
		api.GET("/notifications/unread", appServer.getUnreadCountHandler)
		api.GET("/notifications/list", appServer.listNotificationsHandler)
		api.POST("/notifications/list", appServer.listNotificationsHandler)
		api.POST("/notifications/reply", appServer.replyNotificationHandler)
		api.POST("/notifications/like", appServer.likeNotificationHandler)
	}

	return router
}

// skipVerifyAccessLog 把 /verify/* 挡在访问日志之外。
//
// gin.Logger 会把完整请求路径写进日志，而这条路径里就是那个唯一凭证——照写就等于
// 把它落进磁盘、再随日志采集流到别处去。别的路由照常记。
func skipVerifyAccessLog(c *gin.Context) bool {
	return strings.HasPrefix(c.Request.URL.Path, verifyPathPrefix)
}
