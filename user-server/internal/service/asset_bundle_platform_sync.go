package service

import (
	"errors"
	"fmt"
)

var ErrPlatformProjectionStale = errors.New("平台状态本地投影未同步")

type PlatformProjectionStaleError struct {
	PlatformAssetID    int64
	PlatformStatus     string
	PlatformReviewNote string
	LocalStatus        string
	Cause              error
}

func (e *PlatformProjectionStaleError) Error() string {
	return fmt.Sprintf("平台实态=%s（资产 %d），本地投影=%s，本地同步失败：%v",
		e.PlatformStatus, e.PlatformAssetID, e.LocalStatus, e.Cause)
}

func (e *PlatformProjectionStaleError) Unwrap() error { return e.Cause }

func (e *PlatformProjectionStaleError) Is(target error) bool {
	return target == ErrPlatformProjectionStale
}
