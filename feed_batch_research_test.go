package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xpzouying/xiaohongshu-mcp/xiaohongshu"
)

func TestBatchResearchPartialSuccessAndDedup(t *testing.T) {
	s := &AppServer{refs: newRefTable()}
	target := refTarget{FeedID: "0123456789abcdef01234567", XsecToken: "actual-token"}
	a := s.refs.put(target)
	duplicate := s.refs.put(target)
	b := s.refs.put(refTarget{FeedID: "1123456789abcdef01234567", XsecToken: "token-b"})
	// 旧句柄接近到期时，详情返回不能把到期时间伪装成新注册的一小时。
	expiry := time.Now().Add(time.Minute).UTC()
	entry := s.refs.items[a]
	entry.expiresAt = expiry
	s.refs.items[a] = entry
	calls := 0
	result := s.handleGetFeedDetailsWithFetch(context.Background(), FeedDetailsArgs{Refs: []string{a, "expired", b, duplicate, a}},
		func(ctx context.Context, targets []feedTarget, config xiaohongshu.FeedDetailConfig) []feedDetailResult {
			calls++
			require.Len(t, targets, 2)
			assert.Equal(t, feedTarget{FeedID: target.FeedID, XsecToken: target.XsecToken}, targets[0])
			return []feedDetailResult{
				{detail: &xiaohongshu.FeedDetailResponse{Note: xiaohongshu.FeedDetail{Title: "success"}, Comments: xiaohongshu.CommentList{List: []xiaohongshu.Comment{{ID: "comment", UserInfo: xiaohongshu.User{UserID: "author"}}}}}},
				{err: context.DeadlineExceeded},
			}
		})
	require.False(t, result.IsError)
	assert.Equal(t, 1, calls)
	var view noteBatchView
	require.NoError(t, json.Unmarshal([]byte(result.Content[0].Text), &view))
	assert.Equal(t, 5, view.Count)
	assert.Equal(t, 2, view.Failed)
	assert.Equal(t, []string{a, "expired", b, duplicate}, []string{view.Notes[0].Ref, view.Notes[1].Ref, view.Notes[2].Ref, view.Notes[3].Ref})
	assert.Equal(t, "success", view.Notes[3].Title)
	assert.Equal(t, target.FeedID, view.Notes[0].NoteID)
	require.NotNil(t, view.Notes[1].ErrorInfo)
	assert.Equal(t, "REF_EXPIRED", view.Notes[1].ErrorInfo.Code)
	require.NotNil(t, view.Notes[2].ErrorInfo)
	assert.NotEmpty(t, view.Notes[2].ErrorInfo.NextAction)
	assert.True(t, view.Notes[2].ErrorInfo.Retryable)
	actualExpiry, err := time.Parse(time.RFC3339Nano, view.Notes[0].RefExpiresAt)
	require.NoError(t, err)
	assert.WithinDuration(t, expiry, actualExpiry, time.Second)
	for position, ref := range map[int]string{0: a, 3: duplicate, 4: a} {
		note := view.Notes[position]
		require.Len(t, note.CommentList, 1)
		assert.Equal(t, ref, note.Ref)
		assert.Equal(t, s.refs.expiresAt(ref), note.RefExpiresAt)
		assert.Equal(t, view.Notes[0].CommentList[0].Ref, note.CommentList[0].Ref)
	}
	comment, ok := s.refs.lookup(view.Notes[0].CommentList[0].Ref)
	require.True(t, ok)
	assert.Equal(t, refTarget{FeedID: target.FeedID, XsecToken: target.XsecToken, UserID: "author", CommentID: "comment"}, comment)
}

func TestBatchResearchInvalidFetchResults(t *testing.T) {
	for _, tc := range []struct {
		name    string
		results []feedDetailResult
	}{
		{"missing", nil}, {"nil detail", []feedDetailResult{{}}},
		{"failure", []feedDetailResult{{err: errors.New("temporary failure")}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &AppServer{refs: newRefTable()}
			ref := s.refs.put(refTarget{FeedID: "note", XsecToken: "token"})
			result := s.handleGetFeedDetailsWithFetch(context.Background(), FeedDetailsArgs{Refs: []string{ref}},
				func(context.Context, []feedTarget, xiaohongshu.FeedDetailConfig) []feedDetailResult {
					return tc.results
				})
			require.True(t, result.IsError)
			var view noteBatchView
			require.NoError(t, json.Unmarshal([]byte(result.Content[0].Text), &view))
			assert.Equal(t, 1, view.Failed)
			assert.NotEmpty(t, view.Notes[0].Error)
		})
	}
}

func TestBatchOptionalCommentCoverage(t *testing.T) {
	server := &AppServer{refs: newRefTable()}
	ref := server.refs.put(refTarget{FeedID: "note", XsecToken: "tok"})
	for _, skip := range []bool{false, true} {
		result := server.handleGetFeedDetailsWithFetch(context.Background(), FeedDetailsArgs{Refs: []string{ref}, SkipComments: skip}, func(_ context.Context, _ []feedTarget, config xiaohongshu.FeedDetailConfig) []feedDetailResult {
			require.Equal(t, skip, config.SkipComments)
			return []feedDetailResult{{detail: &xiaohongshu.FeedDetailResponse{Note: xiaohongshu.FeedDetail{Title: "body", InteractInfo: xiaohongshu.InteractInfo{CommentCount: "9"}}}}}
		})
		var view noteBatchView
		require.NoError(t, json.Unmarshal([]byte(result.Content[0].Text), &view))
		note := view.Notes[0]
		require.Equal(t, "9", note.Comments)
		require.Equal(t, "body", note.Title)
		if skip {
			require.Equal(t, "not_requested", note.Coverage.Comments.Mode)
			require.Nil(t, note.Coverage.Comments.TopLevelComplete)
		} else {
			require.Equal(t, "first_screen", note.Coverage.Comments.Mode)
		}
	}
}
