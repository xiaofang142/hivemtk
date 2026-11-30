package cards

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
)

// recordingShortLinkService 是 ShortLinkService 的内存替身：
// 只实现 GenerateShortLink 用到的四个方法；其余方法由嵌入的接口兜底，
// 一旦被误调用即 panic，从而暴露越界依赖。
type recordingShortLinkService struct {
	ShortLinkService
	code      string
	genErr    error
	createErr error
	deleteErr error
	validate  bool // 打开后用真实 validateTargetURL 拒绝非 https 目标
	nextID    uint

	genCalls    int
	genReq      *dto.GenerateShortCodeRequest
	createCalls int
	createReq   *dto.CreateShortLinkRequest
	deleted     []uint
	links       map[uint]*dto.ShortLinkResponse
}

func newRecordingShortLinkService() *recordingShortLinkService {
	return &recordingShortLinkService{
		code:   "Ab3xY9",
		nextID: 100,
		links:  map[uint]*dto.ShortLinkResponse{},
	}
}

func (f *recordingShortLinkService) GenerateShortCode(_ context.Context, req *dto.GenerateShortCodeRequest) (*dto.GenerateShortCodeResponse, error) {
	f.genCalls++
	cp := *req
	f.genReq = &cp
	if f.genErr != nil {
		return nil, f.genErr
	}
	return &dto.GenerateShortCodeResponse{ShortCode: f.code}, nil
}

func (f *recordingShortLinkService) Create(_ context.Context, req *dto.CreateShortLinkRequest) (*dto.ShortLinkResponse, error) {
	f.createCalls++
	cp := *req
	f.createReq = &cp
	if f.validate {
		if err := validateTargetURL(req.OriginalURL); err != nil {
			return nil, err
		}
	}
	if f.createErr != nil {
		return nil, f.createErr
	}
	id := f.nextID
	f.nextID++
	resp := &dto.ShortLinkResponse{
		ID:          id,
		ShortCode:   req.ShortCode,
		OriginalURL: req.OriginalURL,
		Title:       req.Title,
		Description: req.Description,
		DomainID:    req.DomainID,
	}
	f.links[id] = resp
	return resp, nil
}

func (f *recordingShortLinkService) GetByID(_ context.Context, id uint) (*dto.ShortLinkResponse, error) {
	if resp, ok := f.links[id]; ok {
		return resp, nil
	}
	return nil, errors.New("not found")
}

func (f *recordingShortLinkService) Delete(_ context.Context, id uint) error {
	f.deleted = append(f.deleted, id)
	delete(f.links, id)
	return f.deleteErr
}

func newTikTokCardForShortLink(oldLink uint, redirect string) *faCardRepo {
	return &faCardRepo{card: &model.TikTokCard{
		ID:           7,
		ShortLinkID:  oldLink,
		RedirectURL:  redirect,
		Title:        "t",
		Description:  "d",
		DomainPoolID: 9,
	}}
}

// 非 https 目标必须被 ShortLinkService.Create 的目标校验拒绝，
// 且在任何写卡/删链动作之前返回（D-44 + FA-CARD-01）。
func TestTikTokShortLink_NonHTTPSRejectedNoWrite(t *testing.T) {
	cardRepo := newTikTokCardForShortLink(11, "http://example.com")
	slSvc := newRecordingShortLinkService()
	slSvc.validate = true
	slSvc.links[11] = &dto.ShortLinkResponse{ID: 11, ShortCode: "old"}
	svc := &tiktokCardService{repo: cardRepo, shortLinkService: slSvc}

	if _, err := svc.GenerateShortLink(context.Background(), 7); err == nil {
		t.Fatal("非 https 目标应被 ShortLinkService.Create 拒绝")
	}
	if cardRepo.updateCalls != 0 {
		t.Fatalf("校验失败不应写卡, updateCalls=%d", cardRepo.updateCalls)
	}
	if cardRepo.card.ShortLinkID != 11 {
		t.Fatalf("校验失败应保持旧关联, got %d", cardRepo.card.ShortLinkID)
	}
	if slSvc.createCalls != 1 {
		t.Fatalf("应调用 ShortLinkService.Create 一次, got %d", slSvc.createCalls)
	}
	if len(slSvc.deleted) != 0 {
		t.Fatalf("校验失败不应删除任何短链, deleted=%v", slSvc.deleted)
	}
}

// https 目标：短码来自 GenerateShortCode，建链请求字段正确，
// 卡片关联新链 ID，成功后旧链被删除。
func TestTikTokShortLink_UsesValidatedServiceAndRecyclesOld(t *testing.T) {
	cardRepo := newTikTokCardForShortLink(11, "https://example.com/go")
	slSvc := newRecordingShortLinkService()
	slSvc.validate = true
	slSvc.links[11] = &dto.ShortLinkResponse{ID: 11, ShortCode: "old"}
	svc := &tiktokCardService{repo: cardRepo, shortLinkService: slSvc}

	resp, err := svc.GenerateShortLink(context.Background(), 7)
	if err != nil {
		t.Fatalf("https 目标应成功: %v", err)
	}
	if slSvc.genCalls != 1 || slSvc.genReq == nil || slSvc.genReq.Length != 6 {
		t.Fatalf("应通过 GenerateShortCode(Length=6) 取短码, genCalls=%d req=%+v", slSvc.genCalls, slSvc.genReq)
	}
	if slSvc.createCalls != 1 || slSvc.createReq == nil {
		t.Fatalf("应调用 ShortLinkService.Create 一次, got %d", slSvc.createCalls)
	}
	cr := slSvc.createReq
	if cr.ShortCode != slSvc.code {
		t.Fatalf("短码应来自 GenerateShortCode, got %q want %q", cr.ShortCode, slSvc.code)
	}
	if cr.OriginalURL != "https://example.com/go" {
		t.Fatalf("OriginalURL 错误, got %q", cr.OriginalURL)
	}
	if cr.DomainID != 0 {
		t.Fatalf("DomainID 应为 0（不再回退到跨租户默认域）, got %d", cr.DomainID)
	}
	if cr.Title != "t" || cr.Description != "d" {
		t.Fatalf("Title/Description 未透传, got %+v", cr)
	}
	if cardRepo.card.ShortLinkID != 100 {
		t.Fatalf("卡片应关联新短链 ID, got %d", cardRepo.card.ShortLinkID)
	}
	if resp.ShortCode != slSvc.code || resp.ShortLinkURL != "/s/"+slSvc.code {
		t.Fatalf("响应短码/短链 URL 错误, got %+v", resp)
	}
	if len(slSvc.deleted) != 1 || slSvc.deleted[0] != 11 {
		t.Fatalf("成功后应删除旧链 11, deleted=%v", slSvc.deleted)
	}
	if _, ok := slSvc.links[11]; ok {
		t.Fatal("旧链应已从服务中删除")
	}
	if _, ok := slSvc.links[100]; !ok {
		t.Fatal("新链应存在于服务中")
	}
}

// 短码生成失败：不建链、不写卡、不删旧链。
func TestTikTokShortLink_GenerateCodeFailureNoWrite(t *testing.T) {
	cardRepo := newTikTokCardForShortLink(11, "https://example.com/go")
	slSvc := newRecordingShortLinkService()
	slSvc.genErr = errors.New("gen boom")
	slSvc.links[11] = &dto.ShortLinkResponse{ID: 11, ShortCode: "old"}
	svc := &tiktokCardService{repo: cardRepo, shortLinkService: slSvc}

	if _, err := svc.GenerateShortLink(context.Background(), 7); err == nil {
		t.Fatal("短码生成失败应返回错误")
	}
	if slSvc.createCalls != 0 {
		t.Fatalf("短码失败不应建链, createCalls=%d", slSvc.createCalls)
	}
	if cardRepo.updateCalls != 0 || cardRepo.card.ShortLinkID != 11 {
		t.Fatalf("短码失败不应改卡, updateCalls=%d ShortLinkID=%d", cardRepo.updateCalls, cardRepo.card.ShortLinkID)
	}
	if len(slSvc.deleted) != 0 {
		t.Fatalf("短码失败不应删链, deleted=%v", slSvc.deleted)
	}
}

// 静态判据：源码必须走 ShortLinkService，不得绕过服务建链、
// 不得使用确定性短码或硬编码跨租户域。
func TestTikTokShortLink_SourceUsesValidatedService(t *testing.T) {
	src, err := os.ReadFile("tiktok_card.go")
	if err != nil {
		t.Fatalf("读取源码失败: %v", err)
	}
	s := string(src)
	if !strings.Contains(s, "s.shortLinkService.Create(") {
		t.Fatal("GenerateShortLink 必须经 ShortLinkService.Create")
	}
	if !strings.Contains(s, "s.shortLinkService.GenerateShortCode(") {
		t.Fatal("短码必须来自 ShortLinkService.GenerateShortCode")
	}
	if strings.Contains(s, "s.shortLinkRepo.Create(") {
		t.Fatal("不得绕过服务直接 shortLinkRepo.Create")
	}
	if strings.Contains(s, "generateRandomCode") {
		t.Fatal("不得使用确定性短码 generateRandomCode")
	}
	if strings.Contains(s, "DomainID: 1") || strings.Contains(s, "DomainID = 1") {
		t.Fatal("不得硬编码跨租户默认域")
	}
}
