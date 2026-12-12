package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/go-rod/rod"
	"github.com/sirupsen/logrus"
	"github.com/xpzouying/xiaohongshu-mcp/internal/browserpool"
	"github.com/xpzouying/xiaohongshu-mcp/pkg/downloader"
	"github.com/xpzouying/xiaohongshu-mcp/pkg/xhsutil"
	"github.com/xpzouying/xiaohongshu-mcp/xiaohongshu"
)

// PublishRequest 发布请求
type PublishRequest struct {
	Title      string   `json:"title" binding:"required"`
	Content    string   `json:"content" binding:"required"`
	Images     []string `json:"images" binding:"required,min=1"`
	Tags       []string `json:"tags,omitempty"`
	ScheduleAt string   `json:"schedule_at,omitempty"` // 定时发布时间，ISO8601格式，为空则立即发布
	IsOriginal bool     `json:"is_original,omitempty"` // 是否声明原创
	Visibility string   `json:"visibility,omitempty"`  // 可见范围: "公开可见"(默认), "仅自己可见", "仅互关好友可见"
	Products   []string `json:"products,omitempty"`    // 商品关键词列表，用于绑定带货商品
}

// PublishResponse 发布响应
type PublishResponse struct {
	Title   string `json:"title"`
	Content string `json:"content"`
	Images  int    `json:"images"`
	Status  string `json:"status"`
}

// PublishVideoRequest 发布视频请求（仅支持本地单个视频文件）
type PublishVideoRequest struct {
	Title      string   `json:"title" binding:"required"`
	Content    string   `json:"content" binding:"required"`
	Video      string   `json:"video" binding:"required"`
	Tags       []string `json:"tags,omitempty"`
	ScheduleAt string   `json:"schedule_at,omitempty"` // 定时发布时间，ISO8601格式，为空则立即发布
	Visibility string   `json:"visibility,omitempty"`  // 可见范围: "公开可见"(默认), "仅自己可见", "仅互关好友可见"
	Products   []string `json:"products,omitempty"`    // 商品关键词列表，用于绑定带货商品
}

// PublishVideoResponse 发布视频响应
type PublishVideoResponse struct {
	Title   string `json:"title"`
	Content string `json:"content"`
	Video   string `json:"video"`
	Status  string `json:"status"`
}

// 图文和视频均允许在 1 小时到 14 天后发布，含上下限。
func publishSchedule(value string, now time.Time) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil, fmt.Errorf("定时发布时间格式错误，请使用 ISO8601 格式: %v", err)
	}

	minTime := now.Add(time.Hour)
	maxTime := now.Add(14 * 24 * time.Hour)

	if t.Before(minTime) {
		return nil, fmt.Errorf("定时发布时间必须至少在1小时后，当前设置: %s，最早可选: %s",
			t.Format("2006-01-02 15:04"), minTime.Format("2006-01-02 15:04"))
	}
	if t.After(maxTime) {
		return nil, fmt.Errorf("定时发布时间不能超过14天，当前设置: %s，最晚可选: %s",
			t.Format("2006-01-02 15:04"), maxTime.Format("2006-01-02 15:04"))
	}

	logrus.Infof("设置定时发布时间: %s", t.Format("2006-01-02 15:04"))

	return &t, nil
}

// PublishContent 发布内容
func (s *XiaohongshuService) PublishContent(ctx context.Context, req *PublishRequest) (*PublishResponse, error) {
	// 验证标题长度（小红书限制：最大20个字）
	if xhsutil.CalcTitleLength(req.Title) > 20 {
		return nil, fmt.Errorf("标题长度超过限制")
	}

	imagePaths, err := downloader.NewImageProcessor().ProcessImages(req.Images)
	if err != nil {
		return nil, err
	}

	scheduleTime, err := publishSchedule(req.ScheduleAt, time.Now())
	if err != nil {
		return nil, err
	}
	content := xiaohongshu.PublishImageContent{
		Title:        req.Title,
		Content:      req.Content,
		Tags:         req.Tags,
		ImagePaths:   imagePaths,
		ScheduleTime: scheduleTime,
		IsOriginal:   req.IsOriginal,
		Visibility:   req.Visibility,
		Products:     req.Products,
	}

	return browserpool.WithPage(ctx, s.browsers, func(page *rod.Page) (*PublishResponse, error) {
		action, err := xiaohongshu.NewPublishImageAction(page)
		if err != nil {
			return nil, err
		}
		if err := action.Publish(ctx, content); err != nil {
			return nil, err
		}
		return &PublishResponse{
			Title:   req.Title,
			Content: req.Content,
			Images:  len(imagePaths),
			Status:  "发布完成",
		}, nil
	})
}

// PublishVideo 发布视频（本地文件）
func (s *XiaohongshuService) PublishVideo(ctx context.Context, req *PublishVideoRequest) (*PublishVideoResponse, error) {
	// 标题长度校验（小红书限制：最大20个字）
	if xhsutil.CalcTitleLength(req.Title) > 20 {
		return nil, fmt.Errorf("标题长度超过限制")
	}

	// 本地视频文件校验
	if req.Video == "" {
		return nil, fmt.Errorf("必须提供本地视频文件")
	}
	if _, err := os.Stat(req.Video); err != nil {
		return nil, fmt.Errorf("视频文件不存在或不可访问: %v", err)
	}

	scheduleTime, err := publishSchedule(req.ScheduleAt, time.Now())
	if err != nil {
		return nil, err
	}
	content := xiaohongshu.PublishVideoContent{
		Title:        req.Title,
		Content:      req.Content,
		Tags:         req.Tags,
		VideoPath:    req.Video,
		ScheduleTime: scheduleTime,
		Visibility:   req.Visibility,
		Products:     req.Products,
	}

	return browserpool.WithPage(ctx, s.browsers, func(page *rod.Page) (*PublishVideoResponse, error) {
		action, err := xiaohongshu.NewPublishVideoAction(page)
		if err != nil {
			return nil, err
		}
		if err := action.PublishVideo(ctx, content); err != nil {
			return nil, err
		}
		return &PublishVideoResponse{
			Title:   req.Title,
			Content: req.Content,
			Video:   req.Video,
			Status:  "发布完成",
		}, nil
	})
}
