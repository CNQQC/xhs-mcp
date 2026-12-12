package main

import (
	"context"
	"fmt"

	"github.com/sirupsen/logrus"
	xhserrors "github.com/xpzouying/xiaohongshu-mcp/errors"
	"github.com/xpzouying/xiaohongshu-mcp/xiaohongshu"
)

// FeedDetailsArgs get_feed_details 的参数
type FeedDetailsArgs struct {
	Refs          []string `json:"refs" jsonschema:"笔记 ref 列表，取自 search_feeds / list_feeds / user_profile 返回的 ref，一次最多6条"`
	IncludeImages bool     `json:"include_images,omitempty" jsonschema:"是否连每张图的尺寸与地址一起返回，默认false只给张数"`
	SkipComments  bool     `json:"skip_comments,omitempty" jsonschema:"只需笔记内容时设为true，不等待或返回评论列表；默认false仍读取首屏评论"`
}

// errBatchRefExpired 批量工具里单条 ref 失效时的提示。
const errBatchRefExpired = "ref 无效或已过期，请重新调用 search_feeds / list_feeds 取新的 ref"

// handleGetFeedDetails 批量获取详情。单条失败只记在那一条上，不影响其余。
func (s *AppServer) handleGetFeedDetails(ctx context.Context, args FeedDetailsArgs) *MCPToolResult {
	return s.handleGetFeedDetailsWithFetch(ctx, args, s.xiaohongshuService.GetFeedDetails)
}

// 注入抓取函数，离线验证部分失败、去重与输入顺序，不启动真实浏览器。
func (s *AppServer) handleGetFeedDetailsWithFetch(ctx context.Context, args FeedDetailsArgs,
	fetch func(context.Context, []feedTarget, xiaohongshu.FeedDetailConfig) []feedDetailResult,
) *MCPToolResult {
	if len(args.Refs) == 0 {
		return newMCPErrorResult(xhserrors.ErrInvalidArgument, "批量获取Feed详情失败: refs 不能为空")
	}
	if len(args.Refs) > feedBatchMax {
		return newMCPErrorResult(xhserrors.ErrInvalidArgument, fmt.Sprintf(
			"批量获取Feed详情失败: 一次最多 %d 条，本次 %d 条，请分批调用", feedBatchMax, len(args.Refs)))
	}

	// 相同笔记与访问令牌只抓一次；返回项仍严格保持请求的数量、顺序和 ref。
	notes := make([]noteBatchItem, len(args.Refs))
	var targets []feedTarget
	var positions [][]int
	seen := make(map[feedTarget]int)
	setFailure := func(i int, target feedTarget, err error, message string) {
		info := classifyMCPError(err, message)
		info.RequestID = requestIDFromContext(ctx)
		notes[i] = noteBatchItem{
			noteDetailView: noteDetailView{Ref: args.Refs[i], NoteID: target.FeedID},
			Error:          message, ErrorInfo: info,
		}
	}
	for i, ref := range args.Refs {
		target, ok := s.refs.lookup(ref)
		if !ok {
			setFailure(i, feedTarget{}, xhserrors.ErrRefExpired, errBatchRefExpired)
			continue
		}
		key := feedTarget{FeedID: target.FeedID, XsecToken: target.XsecToken}
		if j, exists := seen[key]; exists {
			positions[j] = append(positions[j], i)
			continue
		}
		seen[key] = len(targets)
		targets = append(targets, key)
		positions = append(positions, []int{i})
	}

	logrus.Infof("MCP: 批量获取Feed详情 - 共 %d 条，去重后有效 %d 条", len(args.Refs), len(targets))
	if len(targets) > 0 {
		config := xiaohongshu.DefaultFeedDetailConfig()
		config.IncludeImages = args.IncludeImages
		config.SkipComments = args.SkipComments
		results := fetch(ctx, targets, config)
		for j, target := range targets {
			r := feedDetailResult{err: fmt.Errorf("内部错误: 批量详情未返回结果")}
			if j < len(results) {
				r = results[j]
			}
			if r.err == nil && r.detail == nil {
				r.err = fmt.Errorf("内部错误: 批量详情返回空结果")
			}
			if r.err != nil {
				for _, i := range positions[j] {
					setFailure(i, target, r.err, r.err.Error())
				}
				continue
			}
			firstRef := args.Refs[positions[j][0]]
			view := toNoteDetailViewWithRef(s.refs, target.FeedID, target.XsecToken, r.detail, firstRef)
			applyDetailRequestCoverage(&view, false, config)
			for _, i := range positions[j] {
				item := view
				if args.Refs[i] != firstRef {
					item.Ref = args.Refs[i]
					item.RefExpiresAt = s.refs.expiresAt(item.Ref)
				}
				notes[i] = noteBatchItem{noteDetailView: item}
			}
		}
	}

	view := noteBatchView{Notes: notes, Count: len(notes)}
	for _, n := range notes {
		if n.Error != "" {
			view.Failed++
		}
	}

	result := marshalResult(view, "批量获取Feed详情")
	// 全军覆没才算工具报错；部分失败看各条的 error
	if view.Failed == view.Count {
		result.IsError = true
	}
	return result
}
