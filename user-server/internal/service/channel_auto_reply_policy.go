package service

import (
	"os"
	"sort"
	"strings"
	"sync/atomic"

	"hivemtk-user/internal/model"
)

const (
	autoReplyDeniedMarkersEnv     = "AI_AUTO_REPLY_DENIED_MARKERS"
	autoReplyDeniedChannelsEnv    = "AI_AUTO_REPLY_DENIED_CHANNELS"
	autoReplyDefaultDeniedMarkers = "sagex"
	autoReplyReasonChannelPolicy  = "channel_policy_disabled"
	autoReplySageXMarker          = "sagex"
	autoReplySageXContextMarker   = "ctx.sagex"
	autoReplySageXSourcePackage   = "ctx.source_package"
)

type ChannelAutoReplyDecision struct {
	Allowed bool
	Reason  string
	Source  string
}

type channelAutoReplyPolicy struct {
	deniedMarkers  map[string]string
	deniedChannels map[string]struct{}
}

var channelAutoReplyPolicyHolder atomic.Pointer[channelAutoReplyPolicy]

func init() {
	channelAutoReplyPolicyHolder.Store(newChannelAutoReplyPolicy(
		resolveAutoReplyDeniedMarkers(),
		os.Getenv(autoReplyDeniedChannelsEnv),
	))
}

func resolveAutoReplyDeniedMarkers() string {
	if value, ok := os.LookupEnv(autoReplyDeniedMarkersEnv); ok {
		return value
	}
	return autoReplyDefaultDeniedMarkers
}

func newChannelAutoReplyPolicy(deniedMarkers, deniedChannels string) *channelAutoReplyPolicy {
	policy := &channelAutoReplyPolicy{
		deniedMarkers:  make(map[string]string, 2),
		deniedChannels: make(map[string]struct{}, 2),
	}
	for _, marker := range splitAutoReplyPolicyList(deniedMarkers) {
		policy.deniedMarkers[marker] = marker + "_notification"
	}
	for _, channel := range splitAutoReplyPolicyList(deniedChannels) {
		policy.deniedChannels[channel] = struct{}{}
	}
	return policy
}

func splitAutoReplyPolicyList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	values := make([]string, 0, len(parts))
	for _, part := range parts {
		value := strings.ToLower(strings.TrimSpace(part))
		if value != "" {
			values = append(values, value)
		}
	}
	return values
}

func (p *channelAutoReplyPolicy) Decide(event *model.MessageEvent) ChannelAutoReplyDecision {
	if p == nil || event == nil {
		return ChannelAutoReplyDecision{Allowed: true, Source: "no_policy"}
	}
	markerKeys := make([]string, 0, len(event.Extra))
	for key := range event.Extra {
		markerKeys = append(markerKeys, key)
	}
	sort.Strings(markerKeys)
	for _, key := range markerKeys {
		marker := strings.ToLower(strings.TrimSpace(key))
		if reason, denied := p.deniedMarkers[marker]; denied {
			return ChannelAutoReplyDecision{Allowed: false, Reason: reason, Source: "marker:" + marker}
		}
		trustedSageXSource, isBoolean := event.Extra[key].(bool)
		if marker == autoReplySageXContextMarker && isBoolean && trustedSageXSource {
			if reason, denied := p.deniedMarkers[autoReplySageXMarker]; denied {
				return ChannelAutoReplyDecision{Allowed: false, Reason: reason, Source: "marker:" + marker}
			}
		}
	}
	channel := strings.ToLower(strings.TrimSpace(event.Channel))
	if channel == model.ChannelWeComCS && event.MsgType != model.MsgTypeText {
		return ChannelAutoReplyDecision{Allowed: false, Reason: "non_text_message", Source: "channel:" + channel}
	}
	if _, denied := p.deniedChannels[channel]; denied {
		return ChannelAutoReplyDecision{Allowed: false, Reason: autoReplyReasonChannelPolicy, Source: "channel:" + channel}
	}
	return ChannelAutoReplyDecision{Allowed: true, Source: "default"}
}

func ResolveChannelAutoReplyPolicy(event *model.MessageEvent) ChannelAutoReplyDecision {
	return channelAutoReplyPolicyHolder.Load().Decide(event)
}

func copySageXSourceMarkers(destination, source model.JSONMap) {
	if destination == nil || source == nil {
		return
	}
	for _, key := range []string{autoReplySageXMarker, autoReplySageXContextMarker, autoReplySageXSourcePackage} {
		if value, exists := source[key]; exists {
			destination[key] = value
		}
	}
}

func SetChannelAutoReplyPolicyForTest(deniedMarkers, deniedChannels string) func() {
	previous := channelAutoReplyPolicyHolder.Load()
	channelAutoReplyPolicyHolder.Store(newChannelAutoReplyPolicy(deniedMarkers, deniedChannels))
	return func() { channelAutoReplyPolicyHolder.Store(previous) }
}
