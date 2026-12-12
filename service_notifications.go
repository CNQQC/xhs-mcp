package main

import (
	"context"

	"github.com/go-rod/rod"
	"github.com/xpzouying/xiaohongshu-mcp/internal/browserpool"
	"github.com/xpzouying/xiaohongshu-mcp/xiaohongshu"
)

// GetUnreadCount 获取通知未读数
func (s *XiaohongshuService) GetUnreadCount(ctx context.Context) (*xiaohongshu.NotificationCount, error) {
	return browserpool.WithPage(ctx, s.browsers, func(page *rod.Page) (*xiaohongshu.NotificationCount, error) {
		return xiaohongshu.NewNotificationAction(page).UnreadCount(ctx)
	})
}

// ListNotifications 获取指定分区的通知列表
func (s *XiaohongshuService) ListNotifications(ctx context.Context, tab string, limit int) (*xiaohongshu.NotificationList, error) {
	parsed, err := xiaohongshu.ParseNotificationTab(tab)
	if err != nil {
		return nil, err
	}

	return browserpool.WithPage(ctx, s.browsers, func(page *rod.Page) (*xiaohongshu.NotificationList, error) {
		return xiaohongshu.NewNotificationAction(page).List(ctx, parsed, limit)
	})
}

// LikeNotification 给通知里的评论点赞或取消点赞
func (s *XiaohongshuService) LikeNotification(ctx context.Context, commentID string, unlike bool) (*xiaohongshu.NotificationLikeResult, error) {
	return browserpool.WithPage(ctx, s.browsers, func(page *rod.Page) (*xiaohongshu.NotificationLikeResult, error) {
		return xiaohongshu.NewNotificationAction(page).Like(ctx, commentID, unlike)
	})
}

// ReplyNotification 在通知页就地回复评论
func (s *XiaohongshuService) ReplyNotification(ctx context.Context, commentID, content string) (*xiaohongshu.NotificationReplyResult, error) {
	return browserpool.WithPage(ctx, s.browsers, func(page *rod.Page) (*xiaohongshu.NotificationReplyResult, error) {
		return xiaohongshu.NewNotificationAction(page).Reply(ctx, commentID, content)
	})
}
