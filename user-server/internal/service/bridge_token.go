package service

import (
	"context"
	"errors"

	"hivemtk-user/internal/repository"
)

var ErrLegacyBridgeTokenRetired = errors.New("旧 Bridge 通道凭证已退役，请在账号识别码管理页重置识别码")

type BridgeTokenService struct {
	accounts repository.ChannelAccountRepository
}

func NewBridgeTokenService() *BridgeTokenService {
	return &BridgeTokenService{accounts: repository.NewChannelAccountRepository()}
}

func (s *BridgeTokenService) Status(ctx context.Context) map[string]any {
	count := 0
	if s != nil && s.accounts != nil && s.accounts.Available() {
		codes, err := s.accounts.ValidIdentifyCodes(ctx)
		if err == nil {
			count = len(codes)
		}
	}
	return map[string]any{
		"retired":         true,
		"identify_codes":  count,
		"main_configured": count > 0,
		"prev_configured": false,
		"source":          "channel_accounts.identify_code（账号级，一账号一码）",
		"token":           "",
		"message":         "旧 Bridge token 已退役，请使用账号识别码",
	}
}

func (s *BridgeTokenService) Reset(context.Context) (string, error) {
	return "", ErrLegacyBridgeTokenRetired
}
