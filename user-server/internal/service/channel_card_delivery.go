package service

import (
	"net"
	"net/url"
	"strings"
	"unicode"

	"hivemtk-user/internal/channelcaps"
	"hivemtk-user/internal/pkg/urlguard"
)

func outboundSupportsRichCards(channel WebhookChannel) bool {
	return channelcaps.SupportsRichCards(string(channel))
}

func channelCardPrompt(platform string) string {
	if outboundSupportsRichCards(WebhookChannel(platform)) {
		return "\n\n# 当前渠道交付能力\n当前渠道支持富卡。card.show 仅构造卡片，不代表已送达或客户已点击；正文仍须直接回答问题，不得声称操作已执行。"
	}
	return "\n\n# 当前渠道交付能力\n当前渠道仅支持文字。必须用完整文字直接回答问题；card.show 如有调用仅提供结构化事实，系统会转换为同一条文字。不得声称已经展示卡片、让客户点击卡片或声称按钮操作已执行。链接只使用可信来源，不得编造。"
}

func cardPublicHTTPSLink(raw string) string {
	if raw == "" || strings.ContainsFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host == "" || u.Opaque != "" {
		return ""
	}
	if port := u.Port(); port != "" && port != "443" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if ip := net.ParseIP(host); ip != nil {
		if urlguard.CheckIP(ip) != nil || ip.IsMulticast() {
			return ""
		}
	} else {
		labels := strings.Split(host, ".")
		if len(labels) < 2 || len(host) > 253 {
			return ""
		}
		for _, suffix := range []string{"localhost", "local", "internal", "lan", "home", "test", "invalid"} {
			if labels[len(labels)-1] == suffix {
				return ""
			}
		}
		last := labels[len(labels)-1]
		if !strings.ContainsAny(last, "abcdefghijklmnopqrstuvwxyz") || strings.HasPrefix(last, "0x") {
			return ""
		}
		for _, label := range labels {
			if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
				return ""
			}
			for _, r := range label {
				if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '-' {
					return ""
				}
			}
		}
	}
	for key := range u.Query() {
		switch strings.ToLower(key) {
		case "password", "access_token", "authorization", "cookie", "session", "secret":
			return ""
		}
	}
	return raw
}
