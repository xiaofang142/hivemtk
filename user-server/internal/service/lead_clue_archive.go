package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	bizerr "hivemtk-user/internal/domain/errors"
	"hivemtk-user/internal/identity"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type LeadClueArchiveInput struct {
	ClueID           string
	MessageID        string
	JudgementID      string
	ChannelAccountID uint
	SourceChannel    string
	SourceAccountID  string
	CustomerID       string
	Identifiers      identity.Identifiers
	Name             string
	Industry         string
	OwnerUserID      uint
	UserInfo         model.JSONPayload
	SourceHitIDs     model.JSONStrings
	Role             string
	Summary          string
	EvidenceJSON     string
}

type LeadClueArchiveService struct {
	clues   repository.ClueRepository
	archive *ClueArchiveService
}

func NewLeadClueArchiveService() *LeadClueArchiveService {
	return &LeadClueArchiveService{
		clues:   repository.NewClueRepositoryDefault(),
		archive: NewClueArchiveService(),
	}
}

func NewLeadClueArchiveServiceWith(clues repository.ClueRepository, archive *ClueArchiveService) *LeadClueArchiveService {
	return &LeadClueArchiveService{clues: clues, archive: archive}
}

func (s *LeadClueArchiveService) Archive(ctx context.Context, in LeadClueArchiveInput) (*ArchiveClueResult, error) {
	if s == nil || s.archive == nil || s.clues == nil {
		return nil, errors.New("归档服务未装配")
	}
	in.ClueID = strings.TrimSpace(in.ClueID)
	if in.ClueID == "" {
		return nil, errors.New("clue_id 不能为空")
	}
	return s.archive.commitArchive(ctx, func(txCtx context.Context) (*clueArchiveLink, error) {
		return s.persistArchive(txCtx, in)
	})
}

type archiveClueLocker interface {
	GetByIDForUpdate(ctx context.Context, id string) (*model.Clue, error)
}

func (s *LeadClueArchiveService) persistArchive(ctx context.Context, in LeadClueArchiveInput) (*clueArchiveLink, error) {
	readClue := s.clues.GetByID
	if locker, ok := s.clues.(archiveClueLocker); ok {
		readClue = locker.GetByIDForUpdate
	}
	clue, err := readClue(ctx, in.ClueID)
	if err != nil {
		return nil, fmt.Errorf("读取待归档线索失败: %w", err)
	}
	if clue == nil {
		return nil, bizerr.New(bizerr.CodeNotFound, "待归档线索不存在，请刷新后重试")
	}
	tenantID := tenant.WriteTenantID(ctx)
	if clue.TenantID != tenantID && (clue.TenantID != 0 || s.archive.withTransaction != nil) {
		return nil, bizerr.New(bizerr.CodeNotFound, "待归档线索不存在，请刷新后重试")
	}

	link, err := s.archive.linkCustomer(ctx, ArchiveClueInput{
		ClueID:          in.ClueID,
		CustomerID:      in.CustomerID,
		Identifiers:     in.Identifiers,
		Name:            strings.TrimSpace(in.Name),
		Industry:        strings.TrimSpace(in.Industry),
		SourceAccountID: firstNonEmptyTrimmed(in.SourceAccountID, clue.SourceAccountID),
		SourceChannel:   firstNonEmptyTrimmed(in.SourceChannel, clue.SourceChannel),
		OwnerUserID:     in.OwnerUserID,
		Summary:         firstNonEmptyTrimmed(in.Summary, clue.Summary),
		EvidenceJSON:    firstNonEmptyTrimmed(in.EvidenceJSON, clue.EvidenceJSON),
		Status:          "archived",
		LeadRole:        clue.LeadRole,
		IntentScore:     clue.IntentScore,
	}, nil)
	if err != nil {
		return nil, err
	}

	updates := map[string]any{}
	if clue.CustomerID != link.customer.ID {
		updates["customer_id"] = link.customer.ID
	}
	if clue.OneID != link.customer.UnifiedID {
		updates["one_id"] = link.customer.UnifiedID
	}
	if len(in.UserInfo) > 0 {
		profile, err := mergeLeadArchiveProfile(clue.UserInfo, in.UserInfo)
		if err != nil {
			return nil, fmt.Errorf("合并归档资料失败: %w", err)
		}
		if profile != clue.UserInfo {
			updates["user_info"] = profile
		}
	}
	if hits := dedupeJSONStrings(in.SourceHitIDs); len(hits) > 0 && !slices.Equal(hits, clue.SourceHitIDs) {
		updates["source_hit_ids"] = hits
	}
	if role := normalizeLeadRole(in.Role); role != "unknown" && role != clue.LeadRole {
		updates["lead_role"] = role
		link.input.LeadRole = role
	}
	if messageID := strings.TrimSpace(in.MessageID); messageID != "" && messageID != clue.MessageID {
		updates["message_id"] = messageID
	}
	if strings.TrimSpace(in.Summary) != "" && link.input.Summary != clue.Summary {
		updates["summary"] = link.input.Summary
	}
	if strings.TrimSpace(in.SourceChannel) != "" && link.input.SourceChannel != clue.SourceChannel {
		updates["source_channel"] = link.input.SourceChannel
	}
	if strings.TrimSpace(in.SourceAccountID) != "" && link.input.SourceAccountID != clue.SourceAccountID {
		updates["source_account_id"] = link.input.SourceAccountID
	}
	link.repeated = clue.Status == "archived" && clue.ArchivedAt != nil && len(updates) == 0 && !link.changed
	if !link.repeated {
		updates["status"] = link.input.Status
		updates["archived_at"] = time.Now().Unix()
	}
	if len(updates) > 0 {
		if err := s.clues.UpdateByID(ctx, in.ClueID, updates); err != nil {
			return nil, fmt.Errorf("写入线索归档字段失败: %w", err)
		}
	}
	return link, nil
}

func mergeLeadArchiveProfile(stored string, submitted model.JSONPayload) (string, error) {
	profile := model.JSONPayload{}
	if raw := strings.TrimSpace(stored); raw != "" && raw != "null" {
		decoder := json.NewDecoder(strings.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&profile); err != nil {
			return "", err
		}
	}
	before, err := json.Marshal(profile)
	if err != nil {
		return "", err
	}
	maps.Copy(profile, submitted)
	after, err := json.Marshal(profile)
	if err != nil {
		return "", err
	}
	if string(before) == string(after) {
		return stored, nil
	}
	return string(after), nil
}

func (s *LeadClueArchiveService) SetNotifier(n CustomerOwnerNotifier) {
	if s != nil && s.archive != nil && n != nil {
		s.archive.SetNotifier(n)
	}
}
