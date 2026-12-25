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
	"hivemtk-user/internal/pkg/sourcechannel"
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
	in.SourceChannel = sourcechannel.Normalize(in.SourceChannel)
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
	if isPersonalWechatClue(clue) || isPersonalWechatPlatform(in.SourceChannel) {
		if validatePersonalWechatSource(ctx, clue.TenantID, clue.SourceChannel, clue.SourceAccountID) != nil ||
			(strings.TrimSpace(in.SourceChannel) != "" && !isPersonalWechatPlatform(in.SourceChannel)) ||
			(strings.TrimSpace(in.SourceAccountID) != "" && strings.TrimSpace(in.SourceAccountID) != strings.TrimSpace(clue.SourceAccountID)) {
			return nil, bizerr.New(bizerr.CodeConflict, "请核对线索原始微信账号和来源渠道")
		}
		storedSender, err := personalWechatClueSender(clue)
		submittedSender := strings.TrimSpace(in.Identifiers.PersonalWXOpenID)
		if err != nil || (storedSender != "" && submittedSender != "" && storedSender != submittedSender) {
			return nil, bizerr.New(bizerr.CodeConflict, "请核对线索原始微信发送者")
		}
		senderID := firstNonEmptyTrimmed(storedSender, submittedSender)
		if senderID == "" {
			return nil, bizerr.New(bizerr.CodeParamInvalid, "请提供线索的微信发送者标识")
		}
		for key, value := range in.UserInfo {
			if strings.EqualFold(key, "sender_id") && value != senderID {
				return nil, bizerr.New(bizerr.CodeConflict, "归档资料与微信发送者不一致")
			}
		}
		if storedSender == "" {
			profile := model.JSONPayload{"sender_id": senderID}
			maps.Copy(profile, in.UserInfo)
			in.UserInfo = profile
		}
		in.Identifiers.PersonalWXOpenID = senderID
		in.SourceChannel, in.SourceAccountID = sourcechannel.Normalize(clue.SourceChannel), clue.SourceAccountID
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
	if strings.TrimSpace(in.SourceChannel) != "" && link.input.SourceChannel != sourcechannel.Normalize(clue.SourceChannel) {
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
