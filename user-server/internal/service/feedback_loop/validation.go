package feedbackloop

import (
	"hivemtk-user/internal/dto"
)

func ValidateCollectRequest(req *dto.CollectRequest) error {
	if req == nil {
		return dto.ErrFeedbackRequestNil
	}
	if req.SessionID == "" {
		return dto.ErrFeedbackSessionEmpty
	}
	if req.CustomerID == "" {
		return dto.ErrFeedbackCustomerEmpty
	}
	if req.EventType == "" {
		return dto.ErrFeedbackEventTypeEmpty
	}
	if req.SignalKey == "" {
		return dto.ErrFeedbackSignalKeyEmpty
	}
	return nil
}
