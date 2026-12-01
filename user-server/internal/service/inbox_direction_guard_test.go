package service

import (
	"testing"

	"hivemtk-user/internal/model"
)

func TestInboundDirectionUnverified(t *testing.T) {
	cases := []struct {
		name  string
		event *model.MessageEvent
		want  bool
	}{
		{name: "nil", event: nil, want: false},
		{name: "customer", event: &model.MessageEvent{SenderType: "customer"}, want: false},
		{name: "self", event: &model.MessageEvent{SenderType: "self"}, want: false},
		{name: "unknown sender type", event: &model.MessageEvent{SenderType: "unknown"}, want: true},
		{
			name:  "unknown observed direction",
			event: &model.MessageEvent{SenderType: "customer", Extra: model.JSONMap{"direction_observed": "unknown"}},
			want:  true,
		},
		{
			name:  "known observed direction",
			event: &model.MessageEvent{SenderType: "customer", Extra: model.JSONMap{"direction_observed": "customer"}},
			want:  false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := inboundDirectionUnverified(tc.event); got != tc.want {
				t.Fatalf("inboundDirectionUnverified=%v want %v", got, tc.want)
			}
		})
	}
}

func TestHubDirectionUnverified(t *testing.T) {
	cases := []struct {
		name string
		hub  *model.MessageHub
		want bool
	}{
		{name: "nil", hub: nil, want: false},
		{name: "no extra", hub: &model.MessageHub{}, want: false},
		{name: "unknown sender", hub: &model.MessageHub{Extra: model.JSONMap{"sender_type": "unknown"}}, want: true},
		{name: "unknown direction", hub: &model.MessageHub{Extra: model.JSONMap{"direction_observed": "unknown"}}, want: true},
		{name: "verified", hub: &model.MessageHub{Extra: model.JSONMap{"sender_type": "customer", "direction_observed": "customer"}}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hubDirectionUnverified(tc.hub); got != tc.want {
				t.Fatalf("hubDirectionUnverified=%v want %v", got, tc.want)
			}
		})
	}
}
