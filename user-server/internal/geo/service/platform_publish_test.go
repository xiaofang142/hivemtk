package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/geo/dto"
	"hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/geo/repository"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func platformTestService(t *testing.T) (*PlatformService, repository.GeoArticleRepository, repository.GeoPublishRecordRepository) {
	t.Helper()
	db := testutil.NewTestDB(t, &model.GeoPlatformAccount{}, &model.GeoPublishRecord{}, &model.GeoArticle{})
	if db == nil {
		t.Fatal("测试库不可达：平台发布契约判不了")
	}
	accountRepo := repository.NewGeoPlatformAccountRepositoryWithDB(db)
	recordRepo := repository.NewGeoPublishRecordRepositoryWithDB(db)
	articleRepo := repository.NewGeoArticleRepositoryWithDB(db)
	return NewPlatformService(accountRepo, recordRepo, articleRepo), articleRepo, recordRepo
}

type publishResultContextKey struct{}

type publishResultContextRepo struct {
	repository.GeoPublishRecordRepository
	update func(context.Context, *model.GeoPublishRecord) error
}

func (r *publishResultContextRepo) UpdateResult(ctx context.Context, record *model.GeoPublishRecord) error {
	return r.update(ctx, record)
}

func TestPlatformService_PublishResultWriteContext(t *testing.T) {
	for _, status := range []string{PublishStatusCopied, PublishStatusFailed} {
		t.Run(status, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), publishResultContextKey{}, "publish-review")
			ctx = tenant.WithTenantID(ctx, 43)
			ctx, cancel := context.WithTimeout(ctx, time.Hour)
			defer cancel()
			cancel()

			var writeCtx context.Context
			updates := 0
			repo := &publishResultContextRepo{update: func(ctx context.Context, record *model.GeoPublishRecord) error {
				updates++
				writeCtx = ctx
				if ctx.Err() != nil {
					t.Errorf("请求已取消不应阻止终态回填，实际: %v", ctx.Err())
				}
				deadline, ok := ctx.Deadline()
				remaining := time.Until(deadline)
				if !ok || remaining <= 0 || remaining > 5*time.Second {
					t.Errorf("回填必须有独立且不超过 5 秒的预算，实际 deadline=%v remaining=%v", ok, remaining)
				}
				if id, ok := tenant.FromContext(ctx); !ok || id != 43 {
					t.Errorf("回填必须保留原租户，实际 tenant=%d bound=%v", id, ok)
				}
				if ctx.Value(publishResultContextKey{}) != "publish-review" {
					t.Error("回填必须保留请求上下文的值")
				}
				if record.Status != status {
					t.Errorf("回填状态应为 %s，实际 %s", status, record.Status)
				}
				return context.DeadlineExceeded
			}}
			svc := &PlatformService{recordRepo: repo}
			record := &model.GeoPublishRecord{ID: "publish-review", Platform: "webhook"}
			if status == PublishStatusCopied {
				resp := svc.markPublished(ctx, record, "https://example.com/published")
				if resp.Status != PublishStatusCopied || resp.ID != record.ID || resp.PublishedURL != record.PublishedURL {
					t.Fatalf("台账回填超时不能改写远端成功结果，实际: %+v", resp)
				}
			} else {
				svc.markPublishFailed(ctx, record, "remote rejected")
				if record.Error != "remote rejected" {
					t.Fatalf("回填失败不能覆盖远端错误，实际: %s", record.Error)
				}
			}
			if updates != 1 {
				t.Fatalf("终态回填应仅执行一次，实际 %d 次", updates)
			}
			if writeCtx.Err() != context.Canceled {
				t.Fatalf("返回后必须释放回填上下文，实际: %v", writeCtx.Err())
			}
		})
	}
}

func TestPlatformService_PublishWordPress(t *testing.T) {
	t.Setenv("GEO_ALLOW_PRIVATE_PUBLISH_HOSTS", "1")
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		w.Header().Set("Content-Type", "text/xml")
		_, _ = w.Write([]byte(`<?xml version="1.0"?><methodResponse><params><param><value><string>42</string></value></param></params></methodResponse>`))
	}))
	defer srv.Close()

	svc, articleRepo, recordRepo := platformTestService(t)
	ctx := context.Background()
	if _, err := svc.SaveAccount(ctx, &dto.SavePlatformAccountRequest{
		Platform: "wordpress", AccountName: "main",
		Credentials: map[string]string{
			"endpoint": srv.URL + "/xmlrpc.php",
			"username": "editor",
			"password": "app-password",
		},
	}); err != nil {
		t.Fatalf("保存 WordPress 账号失败: %v", err)
	}
	article := &model.GeoArticle{Title: "GEO 指南", Content: "<p>正文</p>", Keyword: "geo"}
	if err := articleRepo.Create(ctx, article); err != nil {
		t.Fatalf("写文章失败: %v", err)
	}

	resp, err := svc.Publish(ctx, &dto.PublishRequest{ArticleID: article.ID, Platform: "wordpress"})
	if err != nil {
		t.Fatalf("WordPress 发布失败: %v", err)
	}
	if resp.Status != PublishStatusCopied || !strings.Contains(resp.PublishedURL, "?p=42") {
		t.Fatalf("发布结果不对: %+v", resp)
	}
	for _, want := range []string{"wp.newPost", "editor", "app-password", "GEO 指南", "正文"} {
		if !strings.Contains(gotBody, want) {
			t.Fatalf("XML-RPC 请求缺少 %q: %s", want, gotBody)
		}
	}
	list, total, err := recordRepo.GetList(ctx, article.ID, "wordpress", 1, 10)
	if err != nil || total != 1 || list[0].Status != PublishStatusCopied {
		t.Fatalf("发布记录未落库: total=%d err=%v", total, err)
	}
}

func TestPlatformService_PublishWebhookSigned(t *testing.T) {
	t.Setenv("GEO_ALLOW_PRIVATE_PUBLISH_HOSTS", "1")
	const secret = "s3cr3t"
	var gotSig string
	var gotPayload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write(raw)
		gotSig = r.Header.Get("X-GEO-Signature")
		_ = json.Unmarshal(raw, &gotPayload)
		want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if gotSig != want {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"url":"https://published.example/post/1"}`))
	}))
	defer srv.Close()

	svc, articleRepo, _ := platformTestService(t)
	ctx := context.Background()
	if _, err := svc.SaveAccount(ctx, &dto.SavePlatformAccountRequest{
		Platform: "webhook", AccountName: "cms",
		Credentials: map[string]string{"url": srv.URL + "/hook", "secret": secret},
	}); err != nil {
		t.Fatalf("保存 Webhook 账号失败: %v", err)
	}
	article := &model.GeoArticle{Title: "Webhook 测试", Content: "正文"}
	if err := articleRepo.Create(ctx, article); err != nil {
		t.Fatalf("写文章失败: %v", err)
	}

	resp, err := svc.Publish(ctx, &dto.PublishRequest{ArticleID: article.ID, Platform: "webhook"})
	if err != nil {
		t.Fatalf("Webhook 发布失败: %v", err)
	}
	if resp.PublishedURL != "https://published.example/post/1" {
		t.Fatalf("未采用远端返回 URL: %+v", resp)
	}
	art, _ := gotPayload["article"].(map[string]any)
	if art == nil || art["title"] != "Webhook 测试" {
		t.Fatalf("Webhook 负载不对: %+v", gotPayload)
	}
	if !strings.HasPrefix(gotSig, "sha256=") {
		t.Fatalf("缺少 HMAC 签名: %q", gotSig)
	}
}

func TestPlatformService_CapabilitiesHonest(t *testing.T) {
	svc, _, _ := platformTestService(t)
	infos := svc.ListPlatforms(context.Background())
	byName := map[string]dto.PlatformInfo{}
	for _, p := range infos {
		byName[p.Name] = p
	}
	for _, name := range []string{"github_readme", "github_blog", "wordpress", "webhook"} {
		if byName[name].Capability != "real_api" {
			t.Fatalf("%s 能力标记应为 real_api，实际 %q", name, byName[name].Capability)
		}
	}
	if byName["medium"].Capability != "manual" {
		t.Fatalf("Medium 没有开放写接口，应标 manual，实际 %q", byName["medium"].Capability)
	}
}

type flakyPublishRecordRepo struct {
	repository.GeoPublishRecordRepository
	createErr error
	updateErr error
}

func (r *flakyPublishRecordRepo) Create(ctx context.Context, record *model.GeoPublishRecord) error {
	if r.createErr != nil {
		return r.createErr
	}
	return r.GeoPublishRecordRepository.Create(ctx, record)
}

func (r *flakyPublishRecordRepo) UpdateResult(ctx context.Context, record *model.GeoPublishRecord) error {
	if r.updateErr != nil {
		return r.updateErr
	}
	return r.GeoPublishRecordRepository.UpdateResult(ctx, record)
}

func savePublishWebhookAccount(t *testing.T, svc *PlatformService, url string) {
	t.Helper()
	if _, err := svc.SaveAccount(context.Background(), &dto.SavePlatformAccountRequest{
		Platform:    "webhook",
		AccountName: "hook",
		Credentials: map[string]string{"url": url},
	}); err != nil {
		t.Fatalf("保存 Webhook 账号失败: %v", err)
	}
}

func TestPlatformService_PublishLedgerBeforeRemote(t *testing.T) {
	t.Setenv("GEO_ALLOW_PRIVATE_PUBLISH_HOSTS", "1")
	ctx := context.Background()
	svc, articleRepo, recordRepo := platformTestService(t)
	article := &model.GeoArticle{Title: "账本先行", Content: "正文"}
	if err := articleRepo.Create(ctx, article); err != nil {
		t.Fatalf("创建文章失败: %v", err)
	}

	seen := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, _, err := recordRepo.GetList(context.Background(), article.ID, "webhook", 1, 10)
		switch {
		case err != nil:
			seen <- "err:" + err.Error()
		case len(list) != 1:
			seen <- fmt.Sprintf("records=%d", len(list))
		default:
			seen <- list[0].Status
		}
		_, _ = w.Write([]byte(`{"url":"https://published.example/post/2"}`))
	}))
	defer srv.Close()
	savePublishWebhookAccount(t, svc, srv.URL+"/hook")

	resp, err := svc.Publish(ctx, &dto.PublishRequest{ArticleID: article.ID, Platform: "webhook"})
	if err != nil {
		t.Fatalf("发布失败: %v", err)
	}
	if got := <-seen; got != PublishStatusRunning {
		t.Fatalf("远端调用时本地应已有一条 running 记录，实际 %q", got)
	}
	list, total, err := recordRepo.GetList(ctx, article.ID, "webhook", 1, 10)
	if err != nil || total != 1 {
		t.Fatalf("应只有一条发布记录: total=%d err=%v", total, err)
	}
	rec := list[0]
	if rec.ID != resp.ID || rec.Status != PublishStatusCopied || rec.PublishedURL != "https://published.example/post/2" || rec.PublishedAt.IsZero() {
		t.Fatalf("记录未回填成功结果: %+v resp=%+v", rec, resp)
	}
}

func TestPlatformService_PublishRemoteFailureMarksRecord(t *testing.T) {
	t.Setenv("GEO_ALLOW_PRIVATE_PUBLISH_HOSTS", "1")
	ctx := context.Background()
	svc, articleRepo, recordRepo := platformTestService(t)
	article := &model.GeoArticle{Title: "远端失败", Content: "正文"}
	if err := articleRepo.Create(ctx, article); err != nil {
		t.Fatalf("创建文章失败: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("boom"))
	}))
	defer srv.Close()
	savePublishWebhookAccount(t, svc, srv.URL+"/hook")

	if _, err := svc.Publish(ctx, &dto.PublishRequest{ArticleID: article.ID, Platform: "webhook"}); err == nil {
		t.Fatal("远端 500 应返回错误")
	}
	list, total, err := recordRepo.GetList(ctx, article.ID, "webhook", 1, 10)
	if err != nil || total != 1 {
		t.Fatalf("失败也应只留一条记录: total=%d err=%v", total, err)
	}
	if list[0].Status != PublishStatusFailed || !strings.Contains(list[0].Error, "boom") {
		t.Fatalf("记录应为 failed 并带失败原因: %+v", list[0])
	}
}

func TestPlatformService_PublishLedgerWriteFailureSkipsRemote(t *testing.T) {
	t.Setenv("GEO_ALLOW_PRIVATE_PUBLISH_HOSTS", "1")
	ctx := context.Background()
	svc, articleRepo, recordRepo := platformTestService(t)
	article := &model.GeoArticle{Title: "账本写不进", Content: "正文"}
	if err := articleRepo.Create(ctx, article); err != nil {
		t.Fatalf("创建文章失败: %v", err)
	}
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	savePublishWebhookAccount(t, svc, srv.URL+"/hook")
	svc.recordRepo = &flakyPublishRecordRepo{GeoPublishRecordRepository: recordRepo, createErr: errors.New("db down")}

	_, err := svc.Publish(ctx, &dto.PublishRequest{ArticleID: article.ID, Platform: "webhook"})
	if err == nil || !strings.Contains(err.Error(), "未发起远端发布") {
		t.Fatalf("账本写失败应直接报错且说明未发远端，实际 %v", err)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("账本写失败时不应调用远端，实际调用 %d 次", n)
	}
}

func TestPlatformService_PublishBackfillFailureStillSucceeds(t *testing.T) {
	t.Setenv("GEO_ALLOW_PRIVATE_PUBLISH_HOSTS", "1")
	ctx := context.Background()
	svc, articleRepo, recordRepo := platformTestService(t)
	article := &model.GeoArticle{Title: "回填失败", Content: "正文"}
	if err := articleRepo.Create(ctx, article); err != nil {
		t.Fatalf("创建文章失败: %v", err)
	}
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"url":"https://published.example/post/3"}`))
	}))
	defer srv.Close()
	savePublishWebhookAccount(t, svc, srv.URL+"/hook")
	svc.recordRepo = &flakyPublishRecordRepo{GeoPublishRecordRepository: recordRepo, updateErr: errors.New("db down")}

	resp, err := svc.Publish(ctx, &dto.PublishRequest{ArticleID: article.ID, Platform: "webhook"})
	if err != nil {
		t.Fatalf("远端已发成功，回填失败不应让调用方重试: %v", err)
	}
	if resp.Status != PublishStatusCopied || resp.PublishedURL != "https://published.example/post/3" || hits.Load() != 1 {
		t.Fatalf("应返回成功结果且只调一次远端: resp=%+v hits=%d", resp, hits.Load())
	}
	list, _, err := recordRepo.GetList(ctx, article.ID, "webhook", 1, 10)
	if err != nil || len(list) != 1 || list[0].Status != PublishStatusRunning {
		t.Fatalf("回填失败时记录应停在 running 供人工核对: list=%+v err=%v", list, err)
	}
}

func TestPlatformService_PublishGitHubUnparsedSuccess(t *testing.T) {
	ctx := context.Background()
	svc, articleRepo, recordRepo := platformTestService(t)
	article := &model.GeoArticle{Title: "GitHub", Content: "正文"}
	if err := articleRepo.Create(ctx, article); err != nil {
		t.Fatalf("创建文章失败: %v", err)
	}
	if _, err := svc.SaveAccount(ctx, &dto.SavePlatformAccountRequest{
		Platform:    "github_readme",
		AccountName: "octo",
		Credentials: map[string]string{"user": "octo", "access_token": "tok", "repo": "blog"},
	}); err != nil {
		t.Fatalf("保存 GitHub 账号失败: %v", err)
	}
	var puts atomic.Int32
	svc.httpClient = &http.Client{Transport: crawlerSourceTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodGet {
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(`{}`)), Header: make(http.Header)}, nil
		}
		puts.Add(1)
		return &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader("not json")), Header: make(http.Header)}, nil
	})}

	resp, err := svc.Publish(ctx, &dto.PublishRequest{ArticleID: article.ID, Platform: "github_readme"})
	if err != nil {
		t.Fatalf("GitHub 已返回 2xx，响应解析失败不应算发布失败: %v", err)
	}
	if resp.Status != PublishStatusCopied || puts.Load() != 1 {
		t.Fatalf("应成功且只 PUT 一次: resp=%+v puts=%d", resp, puts.Load())
	}
	list, total, err := recordRepo.GetList(ctx, article.ID, "github_readme", 1, 10)
	if err != nil || total != 1 || list[0].Status != PublishStatusCopied {
		t.Fatalf("记录应为 copied: list=%+v total=%d err=%v", list, total, err)
	}
}
