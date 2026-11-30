package controller

import (
	"context"

	"hivemtk-user/internal/middleware"
)

// stubAccountResolver 是识别码解析器的测试替身。
type stubAccountResolver struct {
	acc *middleware.ChannelAccountView
	err error
}

func (s *stubAccountResolver) ResolveChannelAccountByIdentifyCode(_ context.Context, _ string) (*middleware.ChannelAccountView, error) {
	return s.acc, s.err
}
