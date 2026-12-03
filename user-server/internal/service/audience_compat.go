package service

import (
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service/audience"
)

type AudienceConfig = audience.AudienceConfig

type AudienceSelection = audience.AudienceSelection

type AudienceSelector = audience.AudienceSelector

const (
	DefaultAudienceLimit = audience.DefaultAudienceLimit
	MaxAudienceLimit     = audience.MaxAudienceLimit
)

func NewAudienceSelectorWithSources(
	rfm repository.CustomerRFMRepository,
	tags repository.CustomerTagAssignmentRepository,
	churn *repository.ChurnScoreRepository,
) *AudienceSelector {
	return audience.NewAudienceSelectorWithSources(rfm, tags, churn)
}

func SetAudienceDefaultLimitProvider(fn func() int) { audience.SetAudienceDefaultLimitProvider(fn) }

func SetAudienceMaxLimitProvider(fn func() int) { audience.SetAudienceMaxLimitProvider(fn) }

func EffectiveAudienceDefaultLimit() int { return audience.EffectiveAudienceDefaultLimit() }

func EffectiveAudienceMaxLimit() int { return audience.EffectiveAudienceMaxLimit() }
