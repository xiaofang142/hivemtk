package service

import (
	"errors"
	"strings"

	"hivemtk-user/internal/channelbot/core"
)

var ErrWhatsAppProviderUnsupported = errors.New("whatsapp provider unsupported")

func WhatsAppSendOutcome(receipt string, err error) string {
	if err == nil && strings.TrimSpace(receipt) != "" {
		return "sent"
	}
	var rejected *core.APIError
	var pacing *ChannelError
	if errors.Is(err, ErrWhatsAppProviderUnsupported) ||
		(errors.As(err, &pacing) && pacing.Category == CategoryRateLimited) ||
		(errors.As(err, &rejected) && rejected.Channel == "whatsapp" && rejected.StatusCode >= 400 &&
			rejected.StatusCode < 500 && rejected.StatusCode != 408 && rejected.Code != "") {
		return "failed"
	}
	return "uncertain"
}
