package cards

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

// fakeShortLinkSyncService 是纯内存短链服务：未实现的方法由嵌入的 nil 接口兜底，
// 一旦被测代码误调 Create/Delete 等就会 panic；Create/Delete 另记调用次数便于断言。
type fakeShortLinkSyncService struct {
	ShortLinkService
	current    *dto.ShortLinkResponse
	getErr     error
	updateErr  error
	getCalls   int
	updateReqs []*dto.UpdateShortLinkRequest
	createCall int
	deleteCall int
}

func (f *fakeShortLinkSyncService) GetByID(_ context.Context, _ uint) (*dto.ShortLinkResponse, error) {
	f.getCalls++
	return f.current, f.getErr
}

func (f *fakeShortLinkSyncService) Update(_ context.Context, req *dto.UpdateShortLinkRequest) (*dto.ShortLinkResponse, error) {
	f.updateReqs = append(f.updateReqs, req)
	return f.current, f.updateErr
}

func (f *fakeShortLinkSyncService) Create(_ context.Context, _ *dto.CreateShortLinkRequest) (*dto.ShortLinkResponse, error) {
	f.createCall++
	return nil, nil
}

func (f *fakeShortLinkSyncService) Delete(_ context.Context, _ uint) error {
	f.deleteCall++
	return nil
}

// fakeDouyinSyncRepo 只覆盖 douyin Update 用到的两个仓储方法。
type fakeDouyinSyncRepo struct {
	repository.DouyinCardRepository
	card *model.DouyinCard
}

func (f *fakeDouyinSyncRepo) GetByID(_ context.Context, _ uint) (*model.DouyinCard, error) {
	copied := *f.card
	return &copied, nil
}

func (f *fakeDouyinSyncRepo) Update(_ context.Context, card *model.DouyinCard) (*model.DouyinCard, error) {
	copied := *card
	f.card = &copied
	return &copied, nil
}

func TestSyncCardShortLinkTargetUpdatesOnlyOriginalURL(t *testing.T) {
	expire := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	links := &fakeShortLinkSyncService{
		current: &dto.ShortLinkResponse{
			ID:          7,
			ShortCode:   "abc",
			OriginalURL: "https://old.example.com/path",
			Title:       "t",
			Description: "d",
			DomainID:    7,
			ExpireTime:  &expire,
			Status:      1,
		},
	}

	if err := syncCardShortLinkTarget(context.Background(), links, 7, "https://new.example.com/path"); err != nil {
		t.Fatalf("syncCardShortLinkTarget 返回错误: %v", err)
	}

	if len(links.updateReqs) != 1 {
		t.Fatalf("期望调用 1 次 Update，实际 %d 次", len(links.updateReqs))
	}
	req := links.updateReqs[0]
	if req.ID != 7 {
		t.Errorf("ID 应为 7，实际 %d", req.ID)
	}
	if req.OriginalURL != "https://new.example.com/path" {
		t.Errorf("OriginalURL 应为新地址，实际 %q", req.OriginalURL)
	}
	if req.Title != "t" || req.Description != "d" {
		t.Errorf("Title/Description 应保持旧值，实际 %q/%q", req.Title, req.Description)
	}
	if req.DomainID != 7 {
		t.Errorf("DomainID 应保持 7，实际 %d", req.DomainID)
	}
	if req.Status != 1 {
		t.Errorf("Status 应保持 1，实际 %d", req.Status)
	}
	if req.ExpireTime == nil || !req.ExpireTime.Equal(expire) {
		t.Errorf("ExpireTime 应保持旧值，实际 %v", req.ExpireTime)
	}
	if req.ShortCode != "" {
		t.Errorf("ShortCode 应留空，实际 %q", req.ShortCode)
	}
	if req.Password != "" || req.ClearPassword {
		t.Errorf("Password/ClearPassword 应留空，实际 %q/%v", req.Password, req.ClearPassword)
	}
	if links.createCall != 0 || links.deleteCall != 0 {
		t.Errorf("不应调用 Create/Delete，实际 %d/%d 次", links.createCall, links.deleteCall)
	}
}

func TestSyncCardShortLinkTargetSkipsWhenNoShortLink(t *testing.T) {
	links := &fakeShortLinkSyncService{
		current: &dto.ShortLinkResponse{ID: 7, ShortCode: "abc"},
	}

	if err := syncCardShortLinkTarget(context.Background(), links, 0, "https://new.example.com"); err != nil {
		t.Fatalf("无短链时应返回 nil，实际 %v", err)
	}
	if links.getCalls != 0 || len(links.updateReqs) != 0 || links.createCall != 0 || links.deleteCall != 0 {
		t.Errorf("无短链时不应触碰任何短链服务方法：get=%d update=%d create=%d delete=%d",
			links.getCalls, len(links.updateReqs), links.createCall, links.deleteCall)
	}
}

func TestSyncCardShortLinkTargetSkipsEmptyTarget(t *testing.T) {
	links := &fakeShortLinkSyncService{current: &dto.ShortLinkResponse{ID: 7}}

	if err := syncCardShortLinkTarget(context.Background(), links, 7, ""); err != nil {
		t.Fatalf("空目标应跳过并返回 nil，实际 %v", err)
	}
	if len(links.updateReqs) != 0 {
		t.Errorf("空目标不应调用 Update，实际 %d 次", len(links.updateReqs))
	}
}

func TestDouyinCardShortLinkSyncOnRedirectEdit(t *testing.T) {
	domainID := uint(7)
	links := &fakeShortLinkSyncService{
		current: &dto.ShortLinkResponse{
			ID:          7,
			ShortCode:   "abc",
			OriginalURL: "https://old.example.com/path",
			Title:       "t",
			DomainID:    domainID,
			Status:      1,
		},
	}
	repo := &fakeDouyinSyncRepo{
		card: &model.DouyinCard{
			ID:           1,
			ShortLinkID:  7,
			DomainPoolID: domainID,
			RedirectURL:  "https://old.example.com/path",
		},
	}
	svc := &douyinCardService{repo: repo, shortLinkService: links}

	resp, err := svc.Update(context.Background(), &dto.DouyinCardUpdateRequest{
		ID:           1,
		RedirectURL:  "https://new.example.com/path",
		DomainPoolID: domainID,
	})
	if err != nil {
		t.Fatalf("douyin Update 返回错误: %v", err)
	}
	if resp.RedirectURL != "https://new.example.com/path" {
		t.Errorf("卡片跳转地址应为新地址，实际 %q", resp.RedirectURL)
	}
	if repo.card.RedirectURL != "https://new.example.com/path" {
		t.Errorf("仓储中的跳转地址应为新地址，实际 %q", repo.card.RedirectURL)
	}
	if len(links.updateReqs) != 1 {
		t.Fatalf("期望调用 1 次短链 Update，实际 %d 次", len(links.updateReqs))
	}
	if got := links.updateReqs[0].OriginalURL; got != "https://new.example.com/path" {
		t.Errorf("短链目标应同步为新地址，实际 %q", got)
	}
	if links.createCall != 0 || links.deleteCall != 0 {
		t.Errorf("仅改跳转地址不应重建短链，Create/Delete 实际 %d/%d 次", links.createCall, links.deleteCall)
	}
}
