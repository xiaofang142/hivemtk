package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

const ChannelIdentifyCodeGraceEnv = "CHANNEL_IDENTIFY_GRACE_SECONDS"

const defaultIdentifyGraceSeconds = 60

var ErrIdentifyAccountRequired = errors.New("识别码定位需要明确的账号 ID")
var ErrWeComRotationForbidden = errors.New("仅管理员可重置企业微信应用或微信客服识别码")

func MemberIdentifyCodeChannels(ctx context.Context, tenantID uint) map[uint]bool {
	channels, err := repository.NewChannelRepository().List(ctx, repository.ChannelListOptions{TenantID: tenantID, IncludeGlobal: true})
	if err != nil {
		return nil
	}
	visible := make(map[uint]bool, len(channels))
	for _, channel := range channels {
		visible[channel.ID] = !IsWeComManagedChannel(channel.Code)
	}
	return visible
}

func MemberIdentifyCodeGroups(ctx context.Context, tenantID uint) map[string]bool {
	enabled := true
	groups, err := repository.NewChannelGroupRepository().List(ctx, repository.ChannelGroupListOptions{Enabled: &enabled})
	if err != nil {
		return nil
	}
	visible := make(map[string]bool, len(groups))
	for _, group := range groups {
		visible[group.Code] = !IsWeComManagedGroup(group.Code)
	}
	return visible
}

type ChannelIdentifyService interface {
	List(ctx context.Context, tenantID uint) ([]dto.ChannelIdentifyCodeView, error)
	RotateForUser(ctx context.Context, tenantID, channelID, accountID uint, isAdmin bool) (*dto.ChannelIdentifyCodeView, error)
	CreateOrRotateForAccount(ctx context.Context, tenantID, channelID, accountID uint) (*dto.ChannelIdentifyCodeView, error)
}

type channelIdentifyService struct {
	accountRepo repository.ChannelAccountRepository
	channels    ChannelMasterService
}

func NewChannelIdentifyService() ChannelIdentifyService {
	return NewChannelIdentifyServiceWithRepos(repository.NewChannelAccountRepository())
}

func NewChannelIdentifyServiceWithRepos(accounts repository.ChannelAccountRepository) ChannelIdentifyService {
	return &channelIdentifyService{accountRepo: accounts, channels: NewChannelMasterService()}
}

func generateIdentifyCode() (string, error) {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "cid_" + base64.RawURLEncoding.EncodeToString(b), nil
}

func identifyGraceWindow() time.Duration {
	raw := os.Getenv(ChannelIdentifyCodeGraceEnv)
	if raw == "" {
		return defaultIdentifyGraceSeconds * time.Second
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return defaultIdentifyGraceSeconds * time.Second
	}
	return time.Duration(n) * time.Second
}

func (s *channelIdentifyService) List(ctx context.Context, tenantID uint) ([]dto.ChannelIdentifyCodeView, error) {
	if tenantID == 0 {
		return nil, ErrChannelAccountInvalid
	}
	if s.accountRepo == nil || !s.accountRepo.Available() {
		return nil, repository.ErrChannelStoreUnavailable
	}
	accounts, err := s.accountRepo.List(ctx, repository.ChannelAccountListOptions{TenantID: tenantID, Limit: 1000})
	if err != nil {
		return nil, err
	}
	out := make([]dto.ChannelIdentifyCodeView, 0, len(accounts))
	seen := make(map[string]bool, len(accounts))
	for i := range accounts {
		acc := &accounts[i]
		code := strings.TrimSpace(acc.IdentifyCode)
		if code == "" || seen[code] {
			continue
		}
		seen[code] = true
		out = append(out, dto.ChannelIdentifyCodeView{
			ID: acc.ID, ChannelID: acc.ChannelID, GroupCode: acc.GroupCode,
			AccountID: acc.ID, AccountName: acc.Name,
			Code: code, Version: 1,
		})
	}
	return out, nil
}

var ErrChannelIdentifyNotFound = fmt.Errorf("渠道识别码不存在")

func (s *channelIdentifyService) RotateForUser(ctx context.Context, tenantID, channelID, accountID uint, isAdmin bool) (*dto.ChannelIdentifyCodeView, error) {
	if !isAdmin {
		if channelID != 0 {
			channel, err := s.channels.Get(ctx, tenantID, channelID)
			if errors.Is(err, ErrChannelNotFound) {
				return nil, ErrIdentifyAccountRequired
			}
			if err != nil {
				return nil, err
			}
			if IsWeComManagedChannel(channel.Code) {
				return nil, ErrWeComRotationForbidden
			}
		} else if acc, err := s.accountRepo.GetByID(ctx, tenantID, accountID); err != nil {
			return nil, err
		} else if acc != nil && IsWeComManagedGroup(acc.GroupCode) {
			return nil, ErrWeComRotationForbidden
		}
	}
	return s.CreateOrRotateForAccount(ctx, tenantID, channelID, accountID)
}

func (s *channelIdentifyService) CreateOrRotateForAccount(ctx context.Context, tenantID, channelID, accountID uint) (*dto.ChannelIdentifyCodeView, error) {
	if accountID == 0 || s.accountRepo == nil || !s.accountRepo.Available() {
		return nil, ErrIdentifyAccountRequired
	}
	acc, err := s.accountRepo.GetByID(ctx, tenantID, accountID)
	if err != nil {
		return nil, err
	}
	if acc == nil || (channelID != 0 && acc.ChannelID != channelID && acc.GroupCode == "") {
		return nil, ErrIdentifyAccountRequired
	}
	if channelID == 0 {
		channelID = acc.ChannelID
	}
	return s.rotateAccount(ctx, tenantID, channelID, acc)
}

func (s *channelIdentifyService) rotateAccount(ctx context.Context, tenantID, channelID uint, acc *model.ChannelAccount) (*dto.ChannelIdentifyCodeView, error) {
	if tenantID == 0 || acc == nil || acc.ID == 0 {
		return nil, ErrIdentifyAccountRequired
	}
	code, err := generateIdentifyCode()
	if err != nil {
		return nil, err
	}
	updates := map[string]any{"identify_code": code, "prev_code": "", "prev_valid_until": nil}
	if grace := identifyGraceWindow(); grace > 0 {
		old := strings.TrimSpace(acc.IdentifyCode)
		if old != "" && old != code {
			until := time.Now().Add(grace)
			updates["prev_code"] = old
			updates["prev_valid_until"] = &until
		}
	}
	if err := s.accountRepo.Update(ctx, tenantID, acc.ID, updates); err != nil {
		return nil, err
	}
	return &dto.ChannelIdentifyCodeView{
		ID: acc.ID, ChannelID: channelID, GroupCode: acc.GroupCode,
		AccountID: acc.ID, AccountName: acc.Name,
		Code: code, Version: 1,
	}, nil
}
