package service

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	cardsvc "hivemtk-user/internal/service/cards"

	"gorm.io/gorm"
)

type recordingLeadShortLinkStore struct {
	targetURL string
	shortCode string
	title     string
}

func (s *recordingLeadShortLinkStore) Ensure(_ context.Context, targetURL, shortCode, title string) (string, error) {
	s.targetURL = targetURL
	s.shortCode = shortCode
	s.title = title
	return shortCode, nil
}

type updatingLeadShortLinkService struct {
	cardsvc.ShortLinkService
	existing *dto.ShortLinkResponse
	updated  *dto.UpdateShortLinkRequest
}

func (s *updatingLeadShortLinkService) GetByShortCode(_ context.Context, _ string) (*dto.ShortLinkResponse, error) {
	if s.existing == nil {
		return nil, gorm.ErrRecordNotFound
	}
	return s.existing, nil
}

func (s *updatingLeadShortLinkService) Update(_ context.Context, req *dto.UpdateShortLinkRequest) (*dto.ShortLinkResponse, error) {
	s.updated = req
	return &dto.ShortLinkResponse{ID: req.ID, ShortCode: req.ShortCode, OriginalURL: req.OriginalURL}, nil
}

func TestBuildLeadNotifyShortLinkUsesConfiguredFrontendBase(t *testing.T) {
	t.Setenv("FRONTEND_URL", "https://frontend.example.com/")
	t.Setenv("PUBLIC_BASE_URL", "https://api.example.com")
	SetGlobalForTest(nil)
	store := &recordingLeadShortLinkStore{}
	svc := &LeadNotifyService{shortLinks: store}

	got := svc.buildLeadNotifyShortLink(context.Background(), "clue-123")
	wantTarget := "https://frontend.example.com/#/clue/list?clue_id=clue-123"
	if store.targetURL != wantTarget {
		t.Fatalf("短链目标 = %q，期望 %q", store.targetURL, wantTarget)
	}
	wantLink := "https://frontend.example.com/api/s/" + store.shortCode
	if got != wantLink {
		t.Fatalf("通知短链 = %q，期望 %q", got, wantLink)
	}
	if strings.Contains(got, "api.example.com") || strings.Contains(store.targetURL, "api.example.com") {
		t.Fatalf("通知链接不得指向 API 域名：link=%q target=%q", got, store.targetURL)
	}
}

func TestLeadNotifyShortLinkEnsureUpdatesLegacyHostForSameClue(t *testing.T) {
	const oldURL = "https://api.example.com/clue/list?clue_id=clue-123"
	const newURL = "https://frontend.example.com/#/clue/list?clue_id=clue-123"
	shortService := &updatingLeadShortLinkService{
		existing: &dto.ShortLinkResponse{
			ID:          9,
			ShortCode:   "cabc1234567",
			OriginalURL: oldURL,
			Title:       "线索详情通知",
			Status:      1,
		},
	}
	adapter := &leadNotifyShortLinkAdapter{svc: shortService}

	code, err := adapter.Ensure(context.Background(), newURL, "cabc1234567", "线索详情通知")
	if err != nil {
		t.Fatalf("Ensure 更新旧地址失败：%v", err)
	}
	if code != "cabc1234567" {
		t.Fatalf("短码 = %q", code)
	}
	if shortService.updated == nil || shortService.updated.OriginalURL != newURL {
		t.Fatalf("旧短链未更新到前端基址：%+v", shortService.updated)
	}
	if shortService.updated.Status != 1 {
		t.Fatalf("更新后状态 = %d，期望保持启用", shortService.updated.Status)
	}
}

func TestLeadNotifyShortLinkEnsureRejectsDifferentClue(t *testing.T) {
	shortService := &updatingLeadShortLinkService{
		existing: &dto.ShortLinkResponse{
			ID:          9,
			ShortCode:   "cabc1234567",
			OriginalURL: "https://api.example.com/clue/list?clue_id=other-clue",
		},
	}
	adapter := &leadNotifyShortLinkAdapter{svc: shortService}

	if _, err := adapter.Ensure(context.Background(), "https://frontend.example.com/#/clue/list?clue_id=clue-123", "cabc1234567", "线索详情通知"); err == nil {
		t.Fatal("短码指向其他线索时必须拒绝改指向")
	}
	if shortService.updated != nil {
		t.Fatal("指向其他线索时不得更新")
	}
}

func TestNormalizeNotificationLinkHostsReplacesApiBaseWithFrontendBase(t *testing.T) {
	t.Setenv("FRONTEND_URL", "https://frontend.example.com/")
	t.Setenv("PUBLIC_BASE_URL", "https://api.example.com/")
	SetGlobalForTest(nil)
	list := []model.Notification{
		{Link: "https://api.example.com/api/s/cabc1234567"},
		{Link: "/badCase/list"},
		{Link: "https://other.example.com/x"},
	}

	normalizeNotificationLinkHosts(context.Background(), list)

	if list[0].Link != "https://frontend.example.com/api/s/cabc1234567" {
		t.Fatalf("旧 API 域名链接 = %q", list[0].Link)
	}
	if list[1].Link != "/badCase/list" || list[2].Link != "https://other.example.com/x" {
		t.Fatalf("无关链接被改写：%+v", list)
	}
}
