package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"reflect"
	"runtime/debug"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sirupsen/logrus"
)

// Helper functions for annotation pointers
func boolPtr(b bool) *bool { return &b }

// MCP 工具参数结构体定义

// PublishContentArgs 发布内容的参数
type PublishContentArgs struct {
	Title      string   `json:"title" jsonschema:"内容标题（小红书限制：最多20个中文字或英文单词）"`
	Content    string   `json:"content" jsonschema:"正文内容，不包含以#开头的标签内容，所有话题标签都用tags参数来生成和提供即可"`
	Images     []string `json:"images" jsonschema:"图片路径列表（至少需要1张图片）。支持两种方式：1. HTTP/HTTPS图片链接（自动下载）；2. 本地图片绝对路径（推荐，如:/Users/user/image.jpg）"`
	Tags       []string `json:"tags,omitempty" jsonschema:"话题标签列表（可选参数），如 [美食, 旅行, 生活]"`
	ScheduleAt string   `json:"schedule_at,omitempty" jsonschema:"定时发布时间（可选），ISO8601格式如 2024-01-20T10:30:00+08:00，支持1小时至14天内。不填则立即发布"`
	IsOriginal bool     `json:"is_original,omitempty" jsonschema:"是否声明原创（可选），true为声明原创，false或不填则不声明"`
	Visibility string   `json:"visibility,omitempty" jsonschema:"可见范围（可选），支持: 公开可见(默认)、仅自己可见、仅互关好友可见。不填则默认公开可见"`
	Products   []string `json:"products,omitempty" jsonschema:"商品关键词列表（可选），用于绑定带货商品。填写商品名称或商品ID，系统会自动搜索并选择第一个匹配结果。需账号已开通商品功能。示例: [面膜, 防晒霜SPF50]"`
}

// PublishVideoArgs 发布视频的参数（仅支持本地单个视频文件）
type PublishVideoArgs struct {
	Title      string   `json:"title" jsonschema:"内容标题（小红书限制：最多20个中文字或英文单词）"`
	Content    string   `json:"content" jsonschema:"正文内容，不包含以#开头的标签内容，所有话题标签都用tags参数来生成和提供即可"`
	Video      string   `json:"video" jsonschema:"本地视频绝对路径（仅支持单个视频文件，如:/Users/user/video.mp4）"`
	Tags       []string `json:"tags,omitempty" jsonschema:"话题标签列表（可选参数），如 [美食, 旅行, 生活]"`
	ScheduleAt string   `json:"schedule_at,omitempty" jsonschema:"定时发布时间（可选），ISO8601格式如 2024-01-20T10:30:00+08:00，支持1小时至14天内。不填则立即发布"`
	Visibility string   `json:"visibility,omitempty" jsonschema:"可见范围（可选），支持: 公开可见(默认)、仅自己可见、仅互关好友可见。不填则默认公开可见"`
	Products   []string `json:"products,omitempty" jsonschema:"商品关键词列表（可选），用于绑定带货商品。填写商品名称或商品ID，系统会自动搜索并选择第一个匹配结果。需账号已开通商品功能。示例: [面膜, 防晒霜SPF50]"`
}

// SearchFeedsArgs 搜索内容的参数
type SearchFeedsArgs struct {
	Keyword string       `json:"keyword" jsonschema:"搜索关键词"`
	Filters FilterOption `json:"filters,omitempty" jsonschema:"筛选选项"`
}

// FilterOption 筛选选项结构体
type FilterOption struct {
	SortBy      string `json:"sort_by,omitempty" jsonschema:"排序依据: 综合|最新|最多点赞|最多评论|最多收藏,默认为'综合'"`
	NoteType    string `json:"note_type,omitempty" jsonschema:"笔记类型: 不限|视频|图文,默认为'不限'"`
	PublishTime string `json:"publish_time,omitempty" jsonschema:"发布时间: 不限|一天内|一周内|半年内,默认为'不限'"`
	SearchScope string `json:"search_scope,omitempty" jsonschema:"搜索范围: 不限|已看过|未看过|已关注,默认为'不限'"`
	Location    string `json:"location,omitempty" jsonschema:"位置距离: 不限|同城|附近,默认为'不限'"`
}

// FeedDetailArgs 获取Feed详情的参数
type FeedDetailArgs struct {
	Ref              string `json:"ref,omitempty" jsonschema:"笔记的 ref，取自 search_feeds / list_feeds 返回的 ref 字段。传了 ref 就不用再传 feed_id 和 xsec_token"`
	FeedID           string `json:"feed_id,omitempty" jsonschema:"小红书笔记ID。没有 ref 时才需要，要和 xsec_token 一起给"`
	XsecToken        string `json:"xsec_token,omitempty" jsonschema:"访问令牌。没有 ref 时才需要，要和 feed_id 一起给"`
	LoadAllComments  bool   `json:"load_all_comments,omitempty" jsonschema:"是否加载全部评论。false仅返回首屏已加载的评论（默认，不保证固定条数），true滚动加载更多评论"`
	Limit            int    `json:"limit,omitempty" jsonschema:"【仅当load_all_comments为true时生效】限制加载的一级评论数量。例如20表示最多加载20条，默认20"`
	ClickMoreReplies bool   `json:"click_more_replies,omitempty" jsonschema:"【仅当load_all_comments为true时生效】是否展开二级回复。true展开子评论，false不展开（默认）"`
	ReplyLimit       int    `json:"reply_limit,omitempty" jsonschema:"【仅当click_more_replies为true时生效】跳过回复数过多的评论。例如10表示跳过超过10条回复的，默认10"`
	ScrollSpeed      string `json:"scroll_speed,omitempty" jsonschema:"【仅当load_all_comments为true时生效】滚动速度slow慢速、normal正常、fast快速"`
	IncludeImages    bool   `json:"include_images,omitempty" jsonschema:"是否连每张图的尺寸与地址一起返回。默认false，只给images张数；只有要转交图片地址时才需要true；需要看图时按需调用get_feed_image"`
}

// UserProfileArgs 获取用户主页的参数
type UserProfileArgs struct {
	Ref       string `json:"ref,omitempty" jsonschema:"ref，取自任意笔记或评论的 ref 字段——会翻到那条笔记的作者、或那条评论的评论者的主页。传了 ref 就不用再传 user_id 和 xsec_token"`
	UserID    string `json:"user_id,omitempty" jsonschema:"小红书用户ID。没有 ref 时才需要，要和 xsec_token 一起给"`
	XsecToken string `json:"xsec_token,omitempty" jsonschema:"访问令牌。没有 ref 时才需要，要和 user_id 一起给"`
	Tab       string `json:"tab,omitempty" jsonschema:"主页 tab: note(笔记,默认)|fav(收藏)|liked(点赞)。收藏和点赞可能被对方设为不公开"`
}

// MyProfileArgs 我的主页参数
type MyProfileArgs struct {
	Tab string `json:"tab,omitempty" jsonschema:"主页 tab: note(笔记,默认)|fav(收藏)|liked(点赞)"`
}

// PostCommentArgs 发表评论的参数
type PostCommentArgs struct {
	Ref       string `json:"ref,omitempty" jsonschema:"笔记的 ref，取自 search_feeds / list_feeds 返回的 ref 字段。传了 ref 就不用再传 feed_id 和 xsec_token"`
	FeedID    string `json:"feed_id,omitempty" jsonschema:"小红书笔记ID。没有 ref 时才需要，要和 xsec_token 一起给"`
	XsecToken string `json:"xsec_token,omitempty" jsonschema:"访问令牌。没有 ref 时才需要，要和 feed_id 一起给"`
	Content   string `json:"content" jsonschema:"评论内容"`
}

// ReplyCommentArgs 回复评论的参数
type ReplyCommentArgs struct {
	Ref       string `json:"ref,omitempty" jsonschema:"评论的 ref，取自 get_feed_detail 返回的 commentList[].ref。传了 ref 就不用再传 feed_id / xsec_token / comment_id / user_id"`
	FeedID    string `json:"feed_id,omitempty" jsonschema:"小红书笔记ID。没有 ref 时才需要，要和 xsec_token 一起给"`
	XsecToken string `json:"xsec_token,omitempty" jsonschema:"访问令牌。没有 ref 时才需要，要和 feed_id 一起给"`
	CommentID string `json:"comment_id,omitempty" jsonschema:"目标评论ID，从评论列表获取"`
	UserID    string `json:"user_id,omitempty" jsonschema:"目标评论用户ID，从评论列表获取"`
	Content   string `json:"content" jsonschema:"回复内容"`
}

// LikeFeedArgs 点赞参数
type LikeFeedArgs struct {
	Ref       string `json:"ref,omitempty" jsonschema:"笔记的 ref，取自 search_feeds / list_feeds 返回的 ref 字段。传了 ref 就不用再传 feed_id 和 xsec_token"`
	FeedID    string `json:"feed_id,omitempty" jsonschema:"小红书笔记ID。没有 ref 时才需要，要和 xsec_token 一起给"`
	XsecToken string `json:"xsec_token,omitempty" jsonschema:"访问令牌。没有 ref 时才需要，要和 feed_id 一起给"`
	Unlike    bool   `json:"unlike,omitempty" jsonschema:"是否取消点赞，true为取消点赞，false或未设置则为点赞"`
}

// FavoriteFeedArgs 收藏参数
type FavoriteFeedArgs struct {
	Ref        string `json:"ref,omitempty" jsonschema:"笔记的 ref，取自 search_feeds / list_feeds 返回的 ref 字段。传了 ref 就不用再传 feed_id 和 xsec_token"`
	FeedID     string `json:"feed_id,omitempty" jsonschema:"小红书笔记ID。没有 ref 时才需要，要和 xsec_token 一起给"`
	XsecToken  string `json:"xsec_token,omitempty" jsonschema:"访问令牌。没有 ref 时才需要，要和 feed_id 一起给"`
	Unfavorite bool   `json:"unfavorite,omitempty" jsonschema:"是否取消收藏，true为取消收藏，false或未设置则为收藏"`
}

// ListNotificationsArgs 通知列表参数
type ListNotificationsArgs struct {
	Tab   string `json:"tab,omitempty" jsonschema:"通知分区: mentions(评论和@,默认)|likes(赞和收藏)|connections(新增关注)"`
	Limit int    `json:"limit,omitempty" jsonschema:"返回条数上限，默认20"`
}

// LikeNotificationArgs 通知点赞参数
type LikeNotificationArgs struct {
	CommentID string `json:"comment_id" jsonschema:"目标评论ID，从 list_notifications 的 comment_id 字段获取"`
	Unlike    bool   `json:"unlike,omitempty" jsonschema:"是否取消点赞，true为取消点赞，false或未设置则为点赞"`
}

// ReplyNotificationArgs 通知回复参数
type ReplyNotificationArgs struct {
	CommentID string `json:"comment_id" jsonschema:"目标评论ID，从 list_notifications 的 comment_id 字段获取"`
	Content   string `json:"content" jsonschema:"回复内容"`
}

func nullableStringArrayToolSchema[Args any]() *jsonschema.Schema {
	schema, err := jsonschema.For[Args](&jsonschema.ForOptions{
		TypeSchemas: map[reflect.Type]*jsonschema.Schema{
			reflect.TypeFor[[]string](): {
				AnyOf: []*jsonschema.Schema{
					{Type: "array", Items: &jsonschema.Schema{Type: "string"}},
					{Type: "null"},
				},
			},
		},
	})
	if err != nil {
		panic(fmt.Errorf("build MCP input schema: %w", err))
	}
	return schema
}

// InitMCPServer 初始化 MCP Server
func InitMCPServer(appServer *AppServer) *mcp.Server {
	// 创建 MCP Server
	server := mcp.NewServer(
		&mcp.Implementation{
			Name:    "xiaohongshu-mcp",
			Version: currentBuildIdentity().Version,
		},
		nil,
	)

	// 注册所有工具
	registerTools(server, appServer)

	logrus.Info("MCP Server initialized with official SDK")

	return server
}

func withPanicRecovery[T any](
	toolName string,
	handler func(context.Context, *mcp.CallToolRequest, T) (*mcp.CallToolResult, any, error),
) func(context.Context, *mcp.CallToolRequest, T) (*mcp.CallToolResult, any, error) {

	return func(ctx context.Context, req *mcp.CallToolRequest, args T) (result *mcp.CallToolResult, resp any, err error) {
		ctx, cancel := bindReadCancellation(ctx, toolName)
		defer cancel()
		requestID := newMCPRequestID()
		ctx = context.WithValue(ctx, mcpRequestIDKey{}, requestID)
		logger := logrus.WithFields(logrus.Fields{"tool": toolName, "request_id": requestID})
		defer func() {
			if recovered := recover(); recovered != nil {
				logger.WithField("panic", recovered).Errorf("Tool handler panicked\n%s", debug.Stack())
				var cause error
				if value, ok := recovered.(error); ok {
					cause = value
				} else if ctx.Err() != nil {
					cause = ctx.Err()
				} else {
					cause = fmt.Errorf("%v", recovered)
				}
				info := classifyMCPError(cause, "内部错误")
				result = convertToMCPResult(newMCPErrorResult(info, info.Message))
				resp, err = nil, nil
			} else if err != nil {
				logger.WithError(err).Error("Tool handler failed")
				info := classifyMCPError(err, "")
				result = convertToMCPResult(newMCPErrorResult(info, info.Message))
				resp, err = nil, nil
			}
			if resp != nil {
				if result == nil {
					result = &mcp.CallToolResult{}
				}
				result.StructuredContent = resp
				resp = nil
			}
			result = decorateMCPResult(result, requestID)
			guardMutationRetry(toolName, result)
			logger.WithField("is_error", result.IsError).Info("Tool handler completed")
		}()
		return handler(ctx, req, args)
	}
}

// registerTools 注册所有 MCP 工具
func registerTools(server *mcp.Server, appServer *AppServer) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_diagnostics",
		Description: "返回进程存活状态、实际构建版本及基础限制。不启动浏览器、不检查登录、不读取 cookies；alive 仅表示进程存活，不能作为小红书已登录或浏览器可用的证据。",
		Annotations: &mcp.ToolAnnotations{Title: "Get Diagnostics", ReadOnlyHint: true},
	}, withPanicRecovery("get_diagnostics", func(ctx context.Context, req *mcp.CallToolRequest, _ any) (*mcp.CallToolResult, any, error) {
		snapshot := diagnosticsSnapshot()
		result := marshalResult(snapshot, "获取诊断")
		result.StructuredContent = snapshot
		return convertToMCPResult(result), nil, nil
	}))

	// 工具 1: 检查登录状态
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "check_login_status",
			Description: "检查小红书登录状态",
			Annotations: &mcp.ToolAnnotations{
				Title:        "Check Login Status",
				ReadOnlyHint: true,
			},
		},
		withPanicRecovery("check_login_status", func(ctx context.Context, req *mcp.CallToolRequest, _ any) (*mcp.CallToolResult, any, error) {
			result := appServer.handleCheckLoginStatus(ctx)
			return convertToMCPResult(result), nil, nil
		}),
	)

	// 工具 2: 获取登录二维码
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "get_login_qrcode",
			Description: "获取登录二维码（返回 Base64 图片和超时时间）",
			Annotations: &mcp.ToolAnnotations{
				Title:        "Get Login QR Code",
				ReadOnlyHint: true,
			},
		},
		withPanicRecovery("get_login_qrcode", func(ctx context.Context, req *mcp.CallToolRequest, _ any) (*mcp.CallToolResult, any, error) {
			result := appServer.handleGetLoginQrcode(ctx)
			return convertToMCPResult(result), nil, nil
		}),
	)

	// 工具 3: 删除 cookies（登录重置）
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "delete_cookies",
			Description: "删除 cookies 文件，重置登录状态。删除后需要重新登录。",
			Annotations: &mcp.ToolAnnotations{
				Title:           "Delete Cookies",
				DestructiveHint: boolPtr(true),
			},
		},
		withPanicRecovery("delete_cookies", func(ctx context.Context, req *mcp.CallToolRequest, _ any) (*mcp.CallToolResult, any, error) {
			result := appServer.handleDeleteCookies(ctx)
			return convertToMCPResult(result), nil, nil
		}),
	)

	// 工具 4: 发布内容
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "publish_content",
			Description: "发布小红书图文内容",
			InputSchema: nullableStringArrayToolSchema[PublishContentArgs](),
			Annotations: &mcp.ToolAnnotations{
				Title:           "Publish Content",
				DestructiveHint: boolPtr(true),
			},
		},
		withPanicRecovery("publish_content", func(ctx context.Context, req *mcp.CallToolRequest, args PublishContentArgs) (*mcp.CallToolResult, any, error) {
			// 转换参数格式到现有的 handler
			argsMap := map[string]interface{}{
				"title":       args.Title,
				"content":     args.Content,
				"images":      convertStringsToInterfaces(args.Images),
				"tags":        convertStringsToInterfaces(args.Tags),
				"schedule_at": args.ScheduleAt,
				"is_original": args.IsOriginal,
				"visibility":  args.Visibility,
				"products":    convertStringsToInterfaces(args.Products),
			}
			result := appServer.handlePublishContent(ctx, argsMap)
			return convertToMCPResult(result), nil, nil
		}),
	)

	// 工具 5: 获取Feed列表
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "list_feeds",
			Description: "获取首页 Feeds 列表。每条只给能读的内容（标题、作者、点赞/评论/收藏数，视频还有时长），外加一个 ref——想看详情、点赞、收藏、评论、翻作者主页，把那条的 ref 传给对应工具即可，不必再传 id 和 token。ref 在服务重启后失效，失效了重新调本工具取一份新的。",
			Annotations: &mcp.ToolAnnotations{
				Title:        "List Feeds",
				ReadOnlyHint: true,
			},
		},
		withPanicRecovery("list_feeds", func(ctx context.Context, req *mcp.CallToolRequest, _ any) (*mcp.CallToolResult, any, error) {
			result := appServer.handleListFeeds(ctx)
			return convertToMCPResult(result), nil, nil
		}),
	)

	// 工具 6: 搜索内容
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "search_feeds",
			Description: "搜索小红书内容（需要已登录）。每条只给能读的内容（标题、作者、点赞/评论/收藏数，视频还有时长），外加一个 ref——想看详情、点赞、收藏、评论、翻作者主页，把那条的 ref 传给对应工具即可，不必再传 id 和 token。ref 在服务重启后失效，失效了重新调本工具取一份新的。",
			Annotations: &mcp.ToolAnnotations{
				Title:        "Search Feeds",
				ReadOnlyHint: true,
			},
		},
		withPanicRecovery("search_feeds", func(ctx context.Context, req *mcp.CallToolRequest, args SearchFeedsArgs) (*mcp.CallToolResult, any, error) {
			result := appServer.handleSearchFeeds(ctx, args)
			return convertToMCPResult(result), nil, nil
		}),
	)

	// 工具 7: 获取Feed详情
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "get_feed_detail",
			Description: "获取小红书笔记详情，返回笔记正文、作者、发布时间与 IP 归属地、互动数据（点赞/评论/收藏数）及评论列表。笔记和每条评论都带 ref：回复某条评论时把该评论的 ref 传给 reply_comment_in_feed 即可。图片默认只给张数 images，需要每张图的尺寸与地址时设 include_images=true（不返回可见图片）。只有明确需要识图、OCR 或分析构图时才调用 get_feed_image；普通正文阅读与总结不要取图。视频笔记在可获取时返回顶层 subtitle 字幕正文与 subtitleLang 语种；字幕可能缺失或不完整，不能当作完整视频转录，也不代表看过视频画面。请结合 coverage 和 warnings 判断内容覆盖情况。默认返回首屏已加载的评论（不保证固定条数），如需更多评论请设置load_all_comments=true",
			Annotations: &mcp.ToolAnnotations{
				Title:        "Get Feed Detail",
				ReadOnlyHint: true,
			},
		},
		withPanicRecovery("get_feed_detail", func(ctx context.Context, req *mcp.CallToolRequest, args FeedDetailArgs) (*mcp.CallToolResult, any, error) {
			target, ok := appServer.resolveFeed(args.Ref, args.FeedID, args.XsecToken)
			if !ok {
				return convertToMCPResult(refArgumentError(args.Ref, "feed_id")), nil, nil
			}

			argsMap := map[string]interface{}{
				"feed_id":           target.FeedID,
				"xsec_token":        target.XsecToken,
				"load_all_comments": args.LoadAllComments,
				"include_images":    args.IncludeImages,
			}

			// 只有当 load_all_comments=true 时，才处理其他参数
			if args.LoadAllComments {
				argsMap["click_more_replies"] = args.ClickMoreReplies

				// 设置评论数量限制，默认20
				limit := args.Limit
				if limit <= 0 {
					limit = 20
				}
				argsMap["max_comment_items"] = limit

				// 设置回复数量阈值，默认10
				replyLimit := args.ReplyLimit
				if replyLimit <= 0 {
					replyLimit = 10
				}
				argsMap["max_replies_threshold"] = replyLimit

				if args.ScrollSpeed != "" {
					argsMap["scroll_speed"] = args.ScrollSpeed
				}
			}

			result := appServer.handleGetFeedDetail(ctx, argsMap)
			return convertToMCPResult(result), nil, nil
		}),
	)

	// 批量详情：一个浏览器里并发开多个标签页，一次返回多条
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "get_feed_details",
			Description: "批量获取多条小红书笔记详情，一次最多6条，并发抓取、一次返回，比逐条调用 get_feed_detail 更快。传 search_feeds / list_feeds 返回的 ref 列表即可。每条内容与 get_feed_detail 默认返回一致（正文、作者、时间、互动数据、视频字幕、首屏已加载的评论），返回的 notes 与 refs 一一对应（顺序相同、ref 原样带回）；单条失败时保留 ref、原始 error 文本及结构化 error_info（code、retryable、next_action、request_id），不影响其余。只筛笔记内容时可传 skip_comments=true，不等待或返回评论列表；默认仍取首屏评论。需要加载更多评论时，对单条用 get_feed_detail 并设 load_all_comments=true。",
			InputSchema: nullableStringArrayToolSchema[FeedDetailsArgs](),
			Annotations: &mcp.ToolAnnotations{
				Title:        "Get Feed Details (Batch)",
				ReadOnlyHint: true,
			},
		},
		withPanicRecovery("get_feed_details", func(ctx context.Context, req *mcp.CallToolRequest, args FeedDetailsArgs) (*mcp.CallToolResult, any, error) {
			return convertToMCPResult(appServer.handleGetFeedDetails(ctx, args)), nil, nil
		}),
	)

	// 显式取图通道，与低成本的文字详情分离。
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "get_feed_image",
			Description: "获取笔记中指定的一张实际图片，返回 MCP image 内容供支持视觉的模型查看。仅当用户任务有明确视觉需求（识别物体、读取图中文字/OCR、分析配色或构图、比较图片）且文字详情不足时调用。普通搜索、正文阅读、总结、互动操作不要调用，也不要自动遍历所有图片。代价：每次会重新访问笔记详情并额外下载一张图片，增加网络流量与延迟，并消耗视觉 token/上下文，具体计费依模型和客户端而定；下载超时30秒，单图上限10 MiB。优先传 ref，image_index 从1开始，默认只取第1张。视频笔记只支持图片列表中的静态图，不提取视频帧。",
			Annotations: &mcp.ToolAnnotations{Title: "Get Feed Image", ReadOnlyHint: true},
		},
		withPanicRecovery("get_feed_image", func(ctx context.Context, req *mcp.CallToolRequest, args FeedImageArgs) (*mcp.CallToolResult, any, error) {
			return convertToMCPResult(appServer.handleGetFeedImage(ctx, args)), nil, nil
		}),
	)

	// 工具 8: 获取用户主页
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "user_profile",
			Description: "获取指定的小红书用户主页，返回昵称、小红书号、简介、IP 归属地，关注/粉丝/获赞量，以及指定 tab 下的笔记（同样带 ref）。传任意笔记或评论的 ref 即可翻到对应作者的主页。tab 可选 note(笔记,默认)、fav(收藏)、liked(点赞)，后两者可能被对方设为不公开",
			Annotations: &mcp.ToolAnnotations{
				Title:        "User Profile",
				ReadOnlyHint: true,
			},
		},
		withPanicRecovery("user_profile", func(ctx context.Context, req *mcp.CallToolRequest, args UserProfileArgs) (*mcp.CallToolResult, any, error) {
			target, ok := appServer.resolveUser(args.Ref, args.UserID, args.XsecToken)
			if !ok {
				return convertToMCPResult(refArgumentError(args.Ref, "user_id")), nil, nil
			}

			argsMap := map[string]interface{}{
				"user_id":    target.UserID,
				"xsec_token": target.XsecToken,
				"tab":        args.Tab,
			}
			result := appServer.handleUserProfile(ctx, argsMap)
			return convertToMCPResult(result), nil, nil
		}),
	)

	// 工具 9: 发表评论
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "post_comment_to_feed",
			Description: "发表评论到小红书笔记",
			Annotations: &mcp.ToolAnnotations{
				Title:           "Post Comment",
				DestructiveHint: boolPtr(true),
			},
		},
		withPanicRecovery("post_comment_to_feed", func(ctx context.Context, req *mcp.CallToolRequest, args PostCommentArgs) (*mcp.CallToolResult, any, error) {
			target, ok := appServer.resolveFeed(args.Ref, args.FeedID, args.XsecToken)
			if !ok {
				return convertToMCPResult(refArgumentError(args.Ref, "feed_id")), nil, nil
			}

			argsMap := map[string]interface{}{
				"feed_id":    target.FeedID,
				"xsec_token": target.XsecToken,
				"content":    args.Content,
			}
			result := appServer.handlePostComment(ctx, argsMap)
			return convertToMCPResult(result), nil, nil
		}),
	)

	// 工具 10: 回复评论
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "reply_comment_in_feed",
			Description: "回复小红书笔记下的指定评论",
			Annotations: &mcp.ToolAnnotations{
				Title:           "Reply Comment",
				DestructiveHint: boolPtr(true),
			},
		},
		withPanicRecovery("reply_comment_in_feed", func(ctx context.Context, req *mcp.CallToolRequest, args ReplyCommentArgs) (*mcp.CallToolResult, any, error) {
			target, ok := appServer.resolveFeed(args.Ref, args.FeedID, args.XsecToken)
			if !ok {
				return convertToMCPResult(refArgumentError(args.Ref, "feed_id")), nil, nil
			}

			// 评论 ref 自带 comment_id 和评论者 user_id，两者都从 ref 取；
			// 没走 ref 的老路仍然自己传。
			commentID, userID := args.CommentID, args.UserID
			if args.Ref != "" {
				commentID, userID = target.CommentID, target.UserID
			}

			if commentID == "" && userID == "" {
				return &mcp.CallToolResult{
					IsError: true,
					Content: []mcp.Content{&mcp.TextContent{Text: "缺少 comment_id 或 user_id（用 get_feed_detail 里 commentList[].ref 更省事）"}},
				}, nil, nil
			}

			argsMap := map[string]interface{}{
				"feed_id":    target.FeedID,
				"xsec_token": target.XsecToken,
				"comment_id": commentID,
				"user_id":    userID,
				"content":    args.Content,
			}
			result := appServer.handleReplyComment(ctx, argsMap)
			return convertToMCPResult(result), nil, nil
		}),
	)

	// 工具 11: 发布视频（仅本地文件）
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "publish_with_video",
			Description: "发布小红书视频内容（仅支持本地单个视频文件）",
			InputSchema: nullableStringArrayToolSchema[PublishVideoArgs](),
			Annotations: &mcp.ToolAnnotations{
				Title:           "Publish Video",
				DestructiveHint: boolPtr(true),
			},
		},
		withPanicRecovery("publish_with_video", func(ctx context.Context, req *mcp.CallToolRequest, args PublishVideoArgs) (*mcp.CallToolResult, any, error) {
			argsMap := map[string]interface{}{
				"title":       args.Title,
				"content":     args.Content,
				"video":       args.Video,
				"tags":        convertStringsToInterfaces(args.Tags),
				"schedule_at": args.ScheduleAt,
				"visibility":  args.Visibility,
				"products":    convertStringsToInterfaces(args.Products),
			}
			result := appServer.handlePublishVideo(ctx, argsMap)
			return convertToMCPResult(result), nil, nil
		}),
	)

	// 工具 12: 点赞笔记
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "like_feed",
			Description: "为指定笔记点赞或取消点赞（如已点赞将跳过点赞，如未点赞将跳过取消点赞）",
			Annotations: &mcp.ToolAnnotations{
				Title:           "Like Feed",
				DestructiveHint: boolPtr(true),
			},
		},
		withPanicRecovery("like_feed", func(ctx context.Context, req *mcp.CallToolRequest, args LikeFeedArgs) (*mcp.CallToolResult, any, error) {
			target, ok := appServer.resolveFeed(args.Ref, args.FeedID, args.XsecToken)
			if !ok {
				return convertToMCPResult(refArgumentError(args.Ref, "feed_id")), nil, nil
			}

			argsMap := map[string]interface{}{
				"feed_id":    target.FeedID,
				"xsec_token": target.XsecToken,
				"unlike":     args.Unlike,
			}
			result := appServer.handleLikeFeed(ctx, argsMap)
			return convertToMCPResult(result), nil, nil
		}),
	)

	// 工具 13: 收藏笔记
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "favorite_feed",
			Description: "收藏指定笔记或取消收藏（如已收藏将跳过收藏，如未收藏将跳过取消收藏）",
			Annotations: &mcp.ToolAnnotations{
				Title:           "Favorite Feed",
				DestructiveHint: boolPtr(true),
			},
		},
		withPanicRecovery("favorite_feed", func(ctx context.Context, req *mcp.CallToolRequest, args FavoriteFeedArgs) (*mcp.CallToolResult, any, error) {
			target, ok := appServer.resolveFeed(args.Ref, args.FeedID, args.XsecToken)
			if !ok {
				return convertToMCPResult(refArgumentError(args.Ref, "feed_id")), nil, nil
			}

			argsMap := map[string]interface{}{
				"feed_id":    target.FeedID,
				"xsec_token": target.XsecToken,
				"unfavorite": args.Unfavorite,
			}
			result := appServer.handleFavoriteFeed(ctx, argsMap)
			return convertToMCPResult(result), nil, nil
		}),
	)

	// 工具 14: 获取我的主页
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "get_my_profile",
			Description: "获取当前登录用户的主页，返回用户基本信息，关注、粉丝、获赞量，以及指定 tab 下的内容。tab 可选 note(自己发的笔记,默认)、fav(自己收藏的)、liked(自己点赞的)",
			Annotations: &mcp.ToolAnnotations{
				Title:        "Get My Profile",
				ReadOnlyHint: true,
			},
		},
		withPanicRecovery("get_my_profile", func(ctx context.Context, req *mcp.CallToolRequest, args MyProfileArgs) (*mcp.CallToolResult, any, error) {
			result := appServer.handleGetMyProfile(ctx, args.Tab)
			return convertToMCPResult(result), nil, nil
		}),
	)

	// 工具 15: 通知未读数
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "get_unread_count",
			Description: "获取通知未读数，返回「评论和@」「赞和收藏」「新增关注」三个分区各自的未读条数。不会清除未读标记。查看具体内容用 list_notifications。",
			Annotations: &mcp.ToolAnnotations{
				Title:        "Get Unread Count",
				ReadOnlyHint: true,
			},
		},
		withPanicRecovery("get_unread_count", func(ctx context.Context, req *mcp.CallToolRequest, _ any) (*mcp.CallToolResult, any, error) {
			result := appServer.handleGetUnreadCount(ctx)
			return convertToMCPResult(result), nil, nil
		}),
	)

	// 工具 16: 通知列表
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "list_notifications",
			Description: "获取通知列表。返回评论内容、评论者、以及对应笔记的 feed_id 和 xsec_token（可用于 get_feed_detail 读原帖）。已删除或不可见的条目会被过滤，过滤数量见 filtered 字段。注意：会清除该分区的未读标记，只需要未读数时用 get_unread_count。",
			Annotations: &mcp.ToolAnnotations{
				Title:        "List Notifications",
				ReadOnlyHint: false,
			},
		},
		withPanicRecovery("list_notifications", func(ctx context.Context, req *mcp.CallToolRequest, args ListNotificationsArgs) (*mcp.CallToolResult, any, error) {
			result := appServer.handleListNotifications(ctx, args.Tab, args.Limit)
			return convertToMCPResult(result), nil, nil
		}),
	)

	// 工具 17: 回复通知里的评论
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "reply_notification",
			Description: "回复「评论和@」里的一条评论。comment_id 从 list_notifications 获取。适合处理收到的评论，无需先定位笔记。",
			Annotations: &mcp.ToolAnnotations{
				Title:           "Reply Notification",
				DestructiveHint: boolPtr(true),
			},
		},
		withPanicRecovery("reply_notification", func(ctx context.Context, req *mcp.CallToolRequest, args ReplyNotificationArgs) (*mcp.CallToolResult, any, error) {
			result := appServer.handleReplyNotification(ctx, args.CommentID, args.Content)
			return convertToMCPResult(result), nil, nil
		}),
	)

	// 工具 18: 给通知里的评论点赞
	mcp.AddTool(server,
		&mcp.Tool{
			Name:        "like_notification",
			Description: "给「评论和@」里的一条评论点赞或取消点赞。comment_id 从 list_notifications 获取（其 liked 字段是当前状态）。已是目标状态时跳过。",
			Annotations: &mcp.ToolAnnotations{
				Title:           "Like Notification",
				DestructiveHint: boolPtr(true),
			},
		},
		withPanicRecovery("like_notification", func(ctx context.Context, req *mcp.CallToolRequest, args LikeNotificationArgs) (*mcp.CallToolResult, any, error) {
			result := appServer.handleLikeNotification(ctx, args.CommentID, args.Unlike)
			return convertToMCPResult(result), nil, nil
		}),
	)

	// 工具 19: 取安全验证二维码
	mcp.AddTool(server,
		&mcp.Tool{
			Name: "get_verification_qrcode",
			Description: "取小红书安全验证二维码。当 search_feeds 报「被小红书安全验证拦截」时用它取码，" +
				"用已登录该账号的小红书 App 扫码完成验证。二维码约 1 分钟失效，请即取即扫；" +
				"验证通过后 cookies 会自动保存，重试原来的操作即可。" +
				"返回里同时给一条一次性验证网页链接，手机浏览器打开就是一张会自动保鲜的大二维码，" +
				"适合人不在电脑前的时候。",
			Annotations: &mcp.ToolAnnotations{
				Title:        "Get Verification QR Code",
				ReadOnlyHint: true,
			},
		},
		withPanicRecovery("get_verification_qrcode", func(ctx context.Context, req *mcp.CallToolRequest, _ any) (*mcp.CallToolResult, any, error) {
			result := appServer.handleGetVerificationQrcode(ctx)
			return convertToMCPResult(result), nil, nil
		}),
	)

	logrus.Infof("Registered %d MCP tools", 22)
}

// convertToMCPResult 将自定义的 MCPToolResult 转换为官方 SDK 的格式
func convertToMCPResult(result *MCPToolResult) *mcp.CallToolResult {
	if result == nil {
		return &mcp.CallToolResult{}
	}
	var contents []mcp.Content
	for _, c := range result.Content {
		switch c.Type {
		case "text":
			contents = append(contents, &mcp.TextContent{Text: c.Text})
		case "image":
			// 解码 base64 字符串为 []byte
			imageData, err := base64.StdEncoding.DecodeString(c.Data)
			if err != nil {
				logrus.WithError(err).Error("Failed to decode base64 image data")
				// 如果解码失败，添加错误文本
				contents = append(contents, &mcp.TextContent{
					Text: "图片数据解码失败: " + err.Error(),
				})
			} else {
				contents = append(contents, &mcp.ImageContent{
					Data:     imageData,
					MIMEType: c.MimeType,
				})
			}
		}
	}

	return &mcp.CallToolResult{
		Content:           contents,
		IsError:           result.IsError,
		StructuredContent: result.StructuredContent,
	}
}

// convertStringsToInterfaces 辅助函数：将 []string 转换为 []interface{}
func convertStringsToInterfaces(strs []string) []interface{} {
	result := make([]interface{}, len(strs))
	for i, s := range strs {
		result[i] = s
	}
	return result
}
