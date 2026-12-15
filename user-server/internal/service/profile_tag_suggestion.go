package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
	"strconv"
)

var (
	ErrProfileTagSuggestionForbidden = errors.New("无权管理此账号的画像标签建议")
	ErrProfileTagSuggestionInvalid   = errors.New("画像标签建议操作无效")
	ErrProfileTagSuggestionConflict  = repository.ErrProfileTagSuggestionConflict
	ErrProfileTagSuggestionNotFound  = repository.ErrProfileTagSuggestionNotFound
)

type ProfileTagSuggestionService struct {
	repository repository.ProfileTagEvidenceRepository
	permission interface {
		Resolve(context.Context, uint) (BusinessAccountScope, error)
	}
}

type ProfileTagSuggestionDecision struct {
	Action                    string
	Tag                       string
	Category                  string
	RequestID                 string
	ExpectedVocabularyVersion uint
}

func NewProfileTagSuggestionService() *ProfileTagSuggestionService {
	return &ProfileTagSuggestionService{
		repository: repository.NewProfileTagEvidenceRepository(),
		permission: NewBusinessScopeService(),
	}
}

func NewProfileTagSuggestionServiceWithDependencies(repo repository.ProfileTagEvidenceRepository, permission interface {
	Resolve(context.Context, uint) (BusinessAccountScope, error)
}) *ProfileTagSuggestionService {
	return &ProfileTagSuggestionService{repository: repo, permission: permission}
}

func (s *ProfileTagSuggestionService) List(ctx context.Context, operatorID, accountID uint, status string, limit int) ([]*model.ProfileTagSuggestion, int64, uint, []model.ProfileTagVocabulary, error) {
	if err := s.checkAccountManager(ctx, operatorID, accountID); err != nil {
		return nil, 0, 0, nil, err
	}
	if s.repository == nil {
		return nil, 0, 0, nil, errors.New("画像标签建议仓储未装配")
	}
	items, total, err := s.repository.ListSuggestions(ctx, accountID, strings.TrimSpace(status), limit)
	if err != nil {
		return nil, 0, 0, nil, err
	}
	version, err := s.repository.CurrentVocabularyVersion(ctx, accountID)
	if err != nil {
		return nil, 0, 0, nil, err
	}
	words, err := s.repository.ListVocabulary(ctx, accountID, version)
	return items, total, version, words, err
}

func (s *ProfileTagSuggestionService) Decide(ctx context.Context, operatorID, accountID, id uint, input ProfileTagSuggestionDecision) (*model.ProfileTagSuggestion, error) {
	if id == 0 || operatorID == 0 || accountID == 0 || strings.TrimSpace(input.RequestID) == "" {
		return nil, ErrProfileTagSuggestionInvalid
	}
	if s.repository == nil {
		return nil, errors.New("画像标签建议仓储未装配")
	}
	if err := s.checkAccountManager(ctx, operatorID, accountID); err != nil {
		return nil, err
	}
	suggestion, err := s.repository.GetSuggestion(ctx, id)
	if err != nil {
		return nil, err
	}
	if suggestion == nil {
		return nil, repository.ErrProfileTagSuggestionNotFound
	}
	if suggestion.AccountID != accountID {
		return nil, repository.ErrProfileTagSuggestionNotFound
	}
	decision := strings.ToLower(strings.TrimSpace(input.Action))
	canonicalTag := strings.TrimSpace(input.Tag)
	switch decision {
	case "reject":
		canonicalTag = ""
		input.Category = ""
	case "map":
		canonicalTag = cleanProfileTag(canonicalTag)
		if canonicalTag == "" {
			return nil, ErrProfileTagSuggestionInvalid
		}
		input.Category = ""
	case "create":
		canonicalTag = cleanProfileTag(canonicalTag)
		input.Category = strings.ToLower(strings.TrimSpace(input.Category))
		if canonicalTag == "" {
			return nil, ErrProfileTagSuggestionInvalid
		}
		if strings.TrimSpace(input.Category) == "" {
			input.Category = suggestion.Category
		}
		if !validProfileTagCategory(input.Category) {
			return nil, ErrProfileTagSuggestionInvalid
		}
	default:
		return nil, ErrProfileTagSuggestionInvalid
	}
	if suggestion.Status != "pending" {
		return s.repository.DecideSuggestion(ctx, id, operatorID, input.RequestID, decision, canonicalTag, input.Category, input.ExpectedVocabularyVersion, time.Now())
	}
	currentVersion, err := s.repository.CurrentVocabularyVersion(ctx, suggestion.AccountID)
	if err != nil {
		return nil, err
	}
	if input.ExpectedVocabularyVersion != currentVersion {
		return nil, repository.ErrProfileTagSuggestionConflict
	}
	return s.repository.DecideSuggestion(ctx, id, operatorID, input.RequestID, decision, canonicalTag, input.Category, input.ExpectedVocabularyVersion, time.Now())
}

func (s *ProfileTagSuggestionService) checkAccountManager(ctx context.Context, operatorID, accountID uint) error {
	if s == nil || s.permission == nil || operatorID == 0 || accountID == 0 || tenant.WriteTenantID(ctx) == 0 {
		return ErrProfileTagSuggestionForbidden
	}
	scope, err := s.permission.Resolve(ctx, operatorID)
	if err != nil {
		return err
	}
	if scope.Role == model.SystemUserRoleAdmin {
		return nil
	}
	for _, authorization := range scope.Authorizations {
		if strings.TrimSpace(authorization.AccountID) == strconvUint(accountID) && strings.EqualFold(strings.TrimSpace(authorization.Scope), "manage") {
			return nil
		}
	}
	return ErrProfileTagSuggestionForbidden
}

func validProfileTagCategory(category string) bool {
	switch strings.ToLower(strings.TrimSpace(category)) {
	case "interest", "demographic", "behavioral", "transactional", "psychographic":
		return true
	default:
		return false
	}
}

func strconvUint(value uint) string { return strconv.FormatUint(uint64(value), 10) }
