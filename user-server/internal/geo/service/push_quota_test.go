package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"hivemtk-user/internal/geo/model"
)

type capturedPushRecords struct {
	failingRecordRepo
	rows []*model.GeoPushRecord
}

func (capture *capturedPushRecords) BatchCreate(_ context.Context, rows []*model.GeoPushRecord) error {
	capture.rows = rows
	return nil
}

func TestManualPushAggregateDoesNotAttributeSuccessToFirstURL(t *testing.T) {
	client := &http.Client{Transport: crawlerSourceTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":1}`))}, nil
	})}
	capture := &capturedPushRecords{}
	svc := &PushService{
		configs: &stubPusherConfigRepo{}, records: capture, quota: NewQuotaManager(),
		pushers: map[string]Pusher{"baidu": &BaiduPusher{Site: "news.example.test", Token: "fixture", cli: client}},
	}
	urls := []string{"https://news.example.test/1", "https://news.example.test/2"}
	records, err := svc.PushManual(context.Background(), urls, []string{"baidu"})
	if err == nil || len(records) != 0 || len(capture.rows) != 2 || svc.quota.Used("baidu") != 1 {
		t.Fatalf("部分受理应保留两条尝试和一次扣额，实际回执 %d，尝试 %d，扣额 %d", len(records), len(capture.rows), svc.quota.Used("baidu"))
	}
	for _, row := range capture.rows {
		if row.SuccessCount != 0 || row.FailCount != 0 || row.ErrorMsg == "" {
			t.Fatal("总数不能作为地址级别回执")
		}
	}
}

func TestQuotaAfterLimitReduction(t *testing.T) {
	quota := NewQuotaManager()
	quota.SetUsed("baidu", 51)
	quota.SetLimit("baidu", 50)
	svc := &PushService{quota: quota, pushers: map[string]Pusher{"baidu": &stubPusher{name: "baidu"}}}
	status := svc.QuotaStatus(context.Background())["baidu"].(map[string]any)
	if status["remain"] != 0 || status["used"] != 51 || quota.Allow("baidu", 1) {
		t.Fatalf("超额后必须显示已用量和零可用额度，实际为 %v", status)
	}
	quota.SetLimit("baidu", -1)
	if quota.Remain("baidu") != -1 || !quota.Allow("baidu", 1) {
		t.Fatal("负数上限应允许继续推送")
	}
}

func TestManualPushTimeoutHasNoDefinitiveOutcome(t *testing.T) {
	client := &http.Client{Transport: crawlerSourceTransport(func(*http.Request) (*http.Response, error) {
		return nil, context.DeadlineExceeded
	})}
	svc := &PushService{
		configs: &stubPusherConfigRepo{}, records: &failingRecordRepo{},
		pushers: map[string]Pusher{
			"indexnow": &IndexNowPusher{Host: "news.example.test", Key: "fixture", cli: client},
			"baidu":    &BaiduPusher{Site: "news.example.test", Token: "fixture", cli: client},
			"google":   &stubPusher{name: "google"},
		},
	}
	records, err := svc.PushManual(context.Background(), []string{"https://news.example.test/"}, []string{"indexnow", "baidu", "google"})
	if err == nil || len(records) != 1 || records[0].Platform != "google" || records[0].SuccessCount != 1 {
		t.Fatalf("超时不能当作已拒绝，预期仅一个可确认回执，实际 %d", len(records))
	}
}

func TestManualPushRequiresTrustworthyReceipt(t *testing.T) {
	for _, example := range []struct {
		status             int
		body               string
		accepted, rejected int
	}{
		{200, `{}`, 0, 0},
		{200, `{"success":2}`, 0, 0},
		{503, ``, 0, 0},
		{408, ``, 0, 0},
		{400, `{"error":410}`, 0, 1},
		{200, `{"success":0}`, 0, 1},
		{200, `{"success":1}`, 1, 0},
	} {
		client := &http.Client{Transport: crawlerSourceTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: example.status, Body: io.NopCloser(strings.NewReader(example.body))}, nil
		})}
		svc := &PushService{
			configs: &stubPusherConfigRepo{}, records: &failingRecordRepo{},
			pushers: map[string]Pusher{"baidu": &BaiduPusher{Site: "news.example.test", Token: "fixture", cli: client}},
		}
		records, err := svc.PushManual(context.Background(), []string{"https://news.example.test/"}, []string{"baidu"})
		if (err == nil) != (example.accepted == 1) || len(records) != example.accepted+example.rejected ||
			(len(records) == 1 && (records[0].SuccessCount != example.accepted || records[0].FailCount != example.rejected)) {
			t.Errorf("HTTP %d %q 返回 %d 条确定回执，错误 %v", example.status, example.body, len(records), err)
		}
	}
}
