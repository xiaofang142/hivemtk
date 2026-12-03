package service

import (
	"os"
	"strings"
	"sync/atomic"

	"hivemtk-user/internal/model"
)

const (
	autoReplyDeniedMarkersEnv     = "AI_AUTO_REPLY_DENIED_MARKERS"
	autoReplyDeniedChannelsEnv    = "AI_AUTO_REPLY_DENIED_CHANNELS"
	autoReplyDefaultDeniedMarkers = "sagex"
	autoReplyReasonChannelPolicy  = "channel_policy_disabled"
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
	for key := range event.Extra {
		marker := strings.ToLower(strings.TrimSpace(key))
		if reason, denied := p.deniedMarkers[marker]; denied {
			return ChannelAutoReplyDecision{Allowed: false, Reason: reason, Source: "marker:" + marker}
		}
	}
	channel := strings.ToLower(strings.TrimSpace(event.Channel))
	if _, denied := p.deniedChannels[channel]; denied {
		return ChannelAutoReplyDecision{Allowed: false, Reason: autoReplyReasonChannelPolicy, Source: "channel:" + channel}
	}
	return ChannelAutoReplyDecision{Allowed: true, Source: "default"}
}

func ResolveChannelAutoReplyPolicy(event *model.MessageEvent) ChannelAutoReplyDecision {
	return channelAutoReplyPolicyHolder.Load().Decide(event)
}

func SetChannelAutoReplyPolicyForTest(deniedMarkers, deniedChannels string) func() {
	previous := channelAutoReplyPolicyHolder.Load()
	channelAutoReplyPolicyHolder.Store(newChannelAutoReplyPolicy(deniedMarkers, deniedChannels))
	return func() { channelAutoReplyPolicyHolder.Store(previous) }
}
