package controller

import (
	"fmt"
	"strings"

	"hivemtk-user/internal/config"

	"github.com/gin-gonic/gin"
)

func deriveTelegramWebhookURL(c *gin.Context, accountID uint) string {
	return deriveTelegramWebhookURLWithBase(c, accountID, config.GetPublicBaseURLFor(c.Request.Context()))
}

func deriveTelegramWebhookURLWithBase(c *gin.Context, accountID uint, publicBase string) string {
	if publicBase != "" {
		return strings.TrimRight(publicBase, "/") + fmt.Sprintf("/api/webhook/telegram/%d", accountID)
	}
	scheme := "https"
	if h := c.GetHeader("X-Forwarded-Proto"); h != "" {
		scheme = h
	} else if c != nil && c.Request != nil && c.Request.TLS == nil {
		scheme = "http"
	}
	host := ""
	if c != nil {
		host = c.GetHeader("X-Forwarded-Host")
		if host == "" && c.Request != nil {
			host = c.Request.Host
		}
	}
	return fmt.Sprintf("%s://%s/api/webhook/telegram/%d", scheme, host, accountID)
}
