package main

import (
	"context"

	"github.com/go-rod/rod"
	"github.com/xpzouying/xiaohongshu-mcp/internal/browserpool"
	"github.com/xpzouying/xiaohongshu-mcp/xiaohongshu"
)

// PostCommentToFeed 发表评论到Feed
func (s *XiaohongshuService) PostCommentToFeed(ctx context.Context, feedID, xsecToken, content string) (*PostCommentResponse, error) {
	return browserpool.WithPage(ctx, s.browsers, func(page *rod.Page) (*PostCommentResponse, error) {
		action := xiaohongshu.NewCommentFeedAction(page)

		if err := action.PostComment(ctx, feedID, xsecToken, content); err != nil {
			return nil, err
		}

		return &PostCommentResponse{FeedID: feedID, Success: true, Message: "评论发表成功"}, nil
	})
}

func (s *XiaohongshuService) interact(ctx context.Context, feedID, message string, run func(*rod.Page) error) (*ActionResult, error) {
	return browserpool.WithPage(ctx, s.browsers, func(page *rod.Page) (*ActionResult, error) {
		if err := run(page); err != nil {
			return nil, err
		}
		return &ActionResult{FeedID: feedID, Success: true, Message: message}, nil
	})
}

// LikeFeed 点赞笔记
func (s *XiaohongshuService) LikeFeed(ctx context.Context, feedID, xsecToken string) (*ActionResult, error) {
	return s.interact(ctx, feedID, "点赞成功或已点赞", func(page *rod.Page) error {
		return xiaohongshu.NewLikeAction(page).Like(ctx, feedID, xsecToken)
	})
}

// UnlikeFeed 取消点赞笔记
func (s *XiaohongshuService) UnlikeFeed(ctx context.Context, feedID, xsecToken string) (*ActionResult, error) {
	return s.interact(ctx, feedID, "取消点赞成功或未点赞", func(page *rod.Page) error {
		return xiaohongshu.NewLikeAction(page).Unlike(ctx, feedID, xsecToken)
	})
}

// FavoriteFeed 收藏笔记
func (s *XiaohongshuService) FavoriteFeed(ctx context.Context, feedID, xsecToken string) (*ActionResult, error) {
	return s.interact(ctx, feedID, "收藏成功或已收藏", func(page *rod.Page) error {
		return xiaohongshu.NewFavoriteAction(page).Favorite(ctx, feedID, xsecToken)
	})
}

// UnfavoriteFeed 取消收藏笔记
func (s *XiaohongshuService) UnfavoriteFeed(ctx context.Context, feedID, xsecToken string) (*ActionResult, error) {
	return s.interact(ctx, feedID, "取消收藏成功或未收藏", func(page *rod.Page) error {
		return xiaohongshu.NewFavoriteAction(page).Unfavorite(ctx, feedID, xsecToken)
	})
}

// ReplyCommentToFeed 回复指定评论
func (s *XiaohongshuService) ReplyCommentToFeed(ctx context.Context, feedID, xsecToken, commentID, userID, content string) (*ReplyCommentResponse, error) {
	return browserpool.WithPage(ctx, s.browsers, func(page *rod.Page) (*ReplyCommentResponse, error) {
		action := xiaohongshu.NewCommentFeedAction(page)

		if err := action.ReplyToComment(ctx, feedID, xsecToken, commentID, userID, content); err != nil {
			return nil, err
		}

		return &ReplyCommentResponse{
			FeedID:          feedID,
			TargetCommentID: commentID,
			TargetUserID:    userID,
			Success:         true,
			Message:         "评论回复成功",
		}, nil
	})
}
