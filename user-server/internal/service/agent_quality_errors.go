package service

import "errors"

var (
	ErrAgentQualityInvalid   = errors.New("策略参数或状态不允许")
	ErrAgentQualityForbidden = errors.New("无权访问该账号的策略")
)
