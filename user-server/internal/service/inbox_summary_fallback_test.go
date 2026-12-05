package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"hivemtk-user/internal/aiagent/llm"
)

func TestInboxSummaryExtractiveFallback(t *testing.T) {
	for _, test := range []struct {
		name   string
		result *llm.DispatchResult
		err    error
		reason string
	}{
		{name: "rate limit", err: errors.New("429 private provider details"), reason: "model_unavailable"},
		{name: "model timeout", err: context.DeadlineExceeded, reason: "timeout"},
		{name: "nil response", reason: "invalid_output"},
		{name: "missing headline", result: &llm.DispatchResult{Content: `{"overview":"unsupported partial answer"}`}, reason: "invalid_output"},
		{name: "malformed JSON", result: &llm.DispatchResult{Content: `{"overview":`}, reason: "invalid_output"},
		{name: "truncated output", err: llm.ErrLLMOutputTruncated, reason: "invalid_output"},
	} {
		t.Run(test.name, func(t *testing.T) {
			rows := []map[string]any{
				{"sender_id": "a", "sender_name": "林", "content": strings.Repeat("中文🙂", 5000) + "最新结尾"},
				{"sender_id": "b", "sender_name": "周", "content": "second newest"},
				{"sender_id": "a", "sender_name": "林", "content": "third newest"},
				{"sender_id": "a", "sender_name": "林", "content": "excluded oldest"},
				{"sender_id": "b", "content_type": "image", "content": "excluded image"},
			}
			poster, err := summarizeInboxMessages(t.Context(), rows, 205, "en", func(context.Context, llm.DispatchRequest) (*llm.DispatchResult, error) {
				return test.result, test.err
			})
			if err != nil || poster == nil {
				t.Fatalf("expected an explicitly marked extractive fallback, got %v", err)
			}
			assertInboxSummaryMode(t, poster, "extractive", test.reason)
			if poster.MessageCount != 5 || poster.TotalMessages != 205 || poster.ParticipantCount != 2 || poster.TextCount != 3 || len(poster.Quotes) != 3 {
				t.Fatalf("incorrect source counts: %+v", poster)
			}
			if poster.Quotes[0].ID != 3 || poster.Quotes[2].ID != 1 || !strings.HasSuffix(poster.Quotes[2].Text, "最新结尾") || utf8.RuneCountInString(poster.Quotes[2].Text) > inboxSummaryExcerptLimit {
				t.Fatalf("latest source excerpts lost or unbounded: %+v", poster.Quotes)
			}
			if poster.Model != "" || len(poster.Topics) != 0 || poster.Mood != "" || len(poster.WatchItems) != 0 || len(poster.Decisions) != 0 || poster.Overview == "" || poster.Headline == "" {
				t.Fatalf("fallback must describe its source without invented analysis: %+v", poster)
			}
			encoded, _ := json.Marshal(poster)
			if strings.Contains(string(encoded), "private provider details") || strings.Contains(string(encoded), "unsupported partial answer") || strings.Contains(string(encoded), "excluded oldest") || strings.Contains(string(encoded), "excluded image") {
				t.Fatal("fallback leaked a provider failure, invalid response, or excluded source")
			}
		})
	}
}

func TestInboxSummaryCanceledRequestDoesNotReturnFallback(t *testing.T) {
	for _, cancelDuringDispatch := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		if !cancelDuringDispatch {
			cancel()
		}
		called := false
		poster, err := summarizeInboxMessages(ctx, []map[string]any{{"content": "source"}}, 1, "en", func(context.Context, llm.DispatchRequest) (*llm.DispatchResult, error) {
			called = true
			cancel()
			return nil, context.Canceled
		})
		cancel()
		if poster != nil || !errors.Is(err, context.Canceled) || (!cancelDuringDispatch && called) {
			t.Fatalf("cancelDuringDispatch=%v called=%v poster=%v error=%v", cancelDuringDispatch, called, poster != nil, err)
		}
	}
}

func TestInboxSummaryBusyReturnsFallback(t *testing.T) {
	for index := 0; index < cap(inboxSummaryInferenceSlots); index++ {
		inboxSummaryInferenceSlots <- struct{}{}
	}
	t.Cleanup(func() {
		for index := 0; index < cap(inboxSummaryInferenceSlots); index++ {
			<-inboxSummaryInferenceSlots
		}
	})
	poster, err := summarizeInboxMessages(t.Context(), []map[string]any{{"content": "source"}}, 1, "zh", dispatchInboxSummary)
	if err != nil || poster == nil {
		t.Fatalf("busy inference must return an extractive fallback: %v", err)
	}
	assertInboxSummaryMode(t, poster, "extractive", "busy")
	if !strings.Contains(poster.Overview, "原文") {
		t.Fatal("expected a Chinese fallback explanation")
	}
}

func assertInboxSummaryMode(t *testing.T, poster *InboxConversationSummary, mode, reason string) {
	t.Helper()
	encoded, err := json.Marshal(poster)
	if err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(encoded, &response); err != nil {
		t.Fatal(err)
	}
	if response["generation_mode"] != mode || response["fallback_reason"] != reason {
		t.Fatalf("expected generation_mode=%q fallback_reason=%q, got %v/%v", mode, reason, response["generation_mode"], response["fallback_reason"])
	}
}
