package main

import (
	"context"
	"time"

	"github.com/go-rod/rod"
	"github.com/xpzouying/xiaohongshu-mcp/internal/browserpool"
	"github.com/xpzouying/xiaohongshu-mcp/xiaohongshu"
)

// FeedsListResponse Feeds列表响应
type FeedsListResponse struct {
	Feeds []xiaohongshu.Feed `json:"feeds"`
	Count int                `json:"count"`
}

type UserProfileResponse = xiaohongshu.UserProfileResponse

func feedsList(feeds []xiaohongshu.Feed, err error) (*FeedsListResponse, error) {
	if err != nil {
		return nil, err
	}
	return &FeedsListResponse{Feeds: feeds, Count: len(feeds)}, nil
}

// ListFeeds 获取Feeds列表
func (s *XiaohongshuService) ListFeeds(ctx context.Context) (*FeedsListResponse, error) {
	return browserpool.WithPage(ctx, s.browsers, func(page *rod.Page) (*FeedsListResponse, error) {
		return feedsList(xiaohongshu.NewFeedsListAction(page).GetFeedsList(ctx))
	})
}

func (s *XiaohongshuService) SearchFeeds(ctx context.Context, keyword string, filters ...xiaohongshu.FilterOption) (*FeedsListResponse, error) {
	return browserpool.WithPage(ctx, s.browsers, func(page *rod.Page) (*FeedsListResponse, error) {
		return feedsList(xiaohongshu.NewSearchAction(page).Search(ctx, keyword, filters...))
	})
}

// GetFeedDetail 获取Feed详情
func (s *XiaohongshuService) GetFeedDetail(ctx context.Context, feedID, xsecToken string, loadAllComments bool) (*FeedDetailResponse, error) {
	return s.GetFeedDetailWithConfig(ctx, feedID, xsecToken, loadAllComments, xiaohongshu.DefaultFeedDetailConfig())
}

// GetFeedDetailWithConfig 使用配置获取Feed详情
func (s *XiaohongshuService) GetFeedDetailWithConfig(ctx context.Context, feedID, xsecToken string, loadAllComments bool, config xiaohongshu.FeedDetailConfig) (*FeedDetailResponse, error) {
	// 在页面自身的期限之外预留一分钟给关页和浏览器清理。
	hold := xiaohongshu.FeedDetailTimeout(loadAllComments) + time.Minute
	page, cleanup, err := s.browsers.OpenPage(ctx, hold)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	action := xiaohongshu.NewFeedDetailAction(page)

	result, err := action.GetFeedDetailWithConfig(ctx, feedID, xsecToken, loadAllComments, config)
	if err != nil {
		return nil, err
	}

	response := &FeedDetailResponse{
		FeedID: feedID,
		Data:   result,
	}

	return response, nil
}

// UserProfile 获取用户信息
func (s *XiaohongshuService) UserProfile(ctx context.Context, userID, xsecToken, tab string) (*UserProfileResponse, error) {
	parsed, err := xiaohongshu.ParseProfileTab(tab)
	if err != nil {
		return nil, err
	}

	return browserpool.WithPage(ctx, s.browsers, func(page *rod.Page) (*UserProfileResponse, error) {
		return xiaohongshu.NewUserProfileAction(page).UserProfile(ctx, userID, xsecToken, parsed)
	})
}

// GetMyProfile 获取当前登录用户的个人信息
func (s *XiaohongshuService) GetMyProfile(ctx context.Context, tab string) (*UserProfileResponse, error) {
	parsed, err := xiaohongshu.ParseProfileTab(tab)
	if err != nil {
		return nil, err
	}

	return browserpool.WithPage(ctx, s.browsers, func(page *rod.Page) (*UserProfileResponse, error) {
		return xiaohongshu.NewUserProfileAction(page).GetMyProfileViaSidebar(ctx, parsed)
	})
}
