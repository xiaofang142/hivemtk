package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	bizerr "hivemtk-user/internal/domain/errors"
	"hivemtk-user/internal/identity"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

type ArchiveClueInput struct {
	ClueID          string               `json:"clue_id"`
	CustomerID      string               `json:"customer_id,omitempty"`
	Identifiers     identity.Identifiers `json:"identifiers,omitempty"`
	Name            string               `json:"name,omitempty"`
	Industry        string               `json:"industry,omitempty"`
	SourceAccountID string               `json:"source_account_id,omitempty"`
	SourceChannel   string               `json:"source_channel,omitempty"`
	OwnerUserID     uint                 `json:"owner_user_id,omitempty"`
	Summary         string               `json:"summary,omitempty"`
	EvidenceJSON    string               `json:"evidence_json,omitempty"`
	Status          string               `json:"status,omitempty"`
	LeadRole        string               `json:"lead_role,omitempty"`
	IntentScore     int64                `json:"intent_score,omitempty"`
	MatchedKeywords []string             `json:"matched_keywords,omitempty"`
	SkipNotify      bool                 `json:"skip_notify,omitempty"`
	DemandID        string               `json:"demand_id,omitempty"`
	PolicyVersion   uint                 `json:"policy_version,omitempty"`
	Qualification   string               `json:"qualification,omitempty"`
}

type ArchiveClueResult struct {
	CustomerID string `json:"customer_id"`
	Linked     bool   `json:"linked"`
	Notified   bool   `json:"notified"`
}

type CustomerOwnerNotifier interface {
	NotifyOwner(ctx context.Context, in ArchiveClueInput, customerID string) error
}

type DurableCustomerOwnerNotifier interface {
	EnqueueOwner(ctx context.Context, in ArchiveClueInput, customerID string) error
}

type clueArchiveLink struct {
	input    ArchiveClueInput
	customer *model.Customer
	created  bool
	changed  bool
	repeated bool
}

type ClueArchiveService struct {
	withTransaction func(context.Context, func(context.Context) error) error
	customers       repository.CustomerRepository
	auditRepo       repository.OperationLogRepository
	notifier        CustomerOwnerNotifier
}

func NewClueArchiveService() *ClueArchiveService {
	customers := repository.NewCustomerRepository()
	return &ClueArchiveService{
		withTransaction: customers.WithTransaction,
		customers:       customers,
		auditRepo:       repository.NewOperationLogRepository(),
	}
}

func (s *ClueArchiveService) SetNotifier(n CustomerOwnerNotifier) {
	if n != nil {
		s.notifier = n
	}
}

func (s *ClueArchiveService) Notifier() CustomerOwnerNotifier {
	if s == nil {
		return nil
	}
	return s.notifier
}

func (s *ClueArchiveService) ArchiveClueAndLinkCustomer(ctx context.Context, scope CustomerDataScope, in ArchiveClueInput) (*ArchiveClueResult, error) {
	if scope.UserID == 0 {
		return nil, ErrCRMCustomerForbidden
	}
	ctx = WithOperator(ctx, Operator{UserID: scope.UserID, Username: scope.OperatorName})
	result, err := s.commitArchive(ctx, func(txCtx context.Context) (*clueArchiveLink, error) {
		return s.linkCustomer(txCtx, in, &scope)
	})
	if result != nil && result.Linked && errors.Is(err, errLeadNotifyNoRoute) {
		return result, nil
	}
	return result, err
}

func (s *ClueArchiveService) commitArchive(
	ctx context.Context,
	persist func(context.Context) (*clueArchiveLink, error),
) (*ArchiveClueResult, error) {
	if s == nil || s.customers == nil {
		return nil, errors.New("归档客户服务未装配")
	}
	var link *clueArchiveLink
	write := func(txCtx context.Context) error {
		var err error
		link, err = persist(txCtx)
		if err != nil || link.repeated {
			return err
		}
		return s.writeAudit(txCtx, link.input)
	}
	if s.withTransaction != nil {
		if _, ok := tenant.FromContext(ctx); !ok || tenant.IsSystemScope(ctx) {
			return nil, repository.ErrLeadTenantRequired
		}
		if err := s.withTransaction(ctx, write); err != nil {
			return nil, err
		}
	} else if err := write(ctx); err != nil {
		return nil, err
	}
	if link.created {
		NotifyCustomerCreated(ctx, link.customer)
	}
	result := &ArchiveClueResult{CustomerID: link.customer.ID, Linked: true}
	if link.input.SkipNotify || s.notifier == nil {
		return result, nil
	}
	if notifier, ok := s.notifier.(DurableCustomerOwnerNotifier); ok {
		if err := notifier.EnqueueOwner(ctx, link.input, result.CustomerID); err != nil {
			return result, fmt.Errorf("负责人通知入队失败: %w", err)
		}
		result.Notified = true
		return result, nil
	}
	if link.repeated {
		return result, nil
	}
	if err := s.notifier.NotifyOwner(ctx, link.input, result.CustomerID); err != nil {
		logger.Ctx(ctx).Warn().Err(err).Str("clue_id", link.input.ClueID).
			Msg("[clue-archive] 负责人推送失败（归档已完成）")
	} else {
		result.Notified = true
	}
	return result, nil
}

func (s *ClueArchiveService) linkCustomer(ctx context.Context, in ArchiveClueInput, scope *CustomerDataScope) (*clueArchiveLink, error) {
	in.CustomerID = strings.TrimSpace(in.CustomerID)
	in.SourceChannel = sourcechannel.Normalize(in.SourceChannel)
	in.Identifiers = NormalizeIdentifiers(in.Identifiers)
	customer, created, err := s.resolveArchiveCustomer(ctx, in)
	if err != nil {
		return nil, err
	}

	permission := &CustomerPermissionService{}
	if scope != nil && !created {
		visible, err := permission.visibleCustomerOrigin(ctx, *scope, customer)
		if err != nil {
			return nil, err
		}
		if visible.CRMProjected || !permission.AllowsWrite(*scope, customer.SourceAccountID, customer.Industry, custOwnerID(0, customer)) {
			return nil, ErrCRMCustomerForbidden
		}
	}
	changed := false
	if customer.Name == "" && in.Name != "" {
		customer.Name = in.Name
		changed = true
	}
	if customer.Industry == "" && in.Industry != "" {
		customer.Industry = in.Industry
		changed = true
	}
	if customer.SourceAccountID == "" && in.SourceAccountID != "" {
		customer.SourceAccountID = in.SourceAccountID
		changed = true
	}
	if customer.SourceChannel == "" && in.SourceChannel != "" {
		customer.SourceChannel = in.SourceChannel
		changed = true
	}
	if customer.OwnerUserID == nil && in.OwnerUserID > 0 {
		customer.OwnerUserID = &in.OwnerUserID
		changed = true
	}
	if scope != nil {
		if !permission.AllowsWrite(*scope, customer.SourceAccountID, customer.Industry, custOwnerID(0, customer)) ||
			(in.SourceAccountID != "" && in.SourceAccountID != customer.SourceAccountID) {
			return nil, ErrCRMCustomerForbidden
		}
		in.OwnerUserID = custOwnerID(0, customer)
		in.SourceAccountID, in.SourceChannel = customer.SourceAccountID, customer.SourceChannel
	}
	if created {
		if err := s.customers.Create(ctx, customer); err != nil {
			if repository.IsDuplicateKeyErr(err) {
				return nil, bizerr.Wrap(bizerr.CodeConflict, "客户身份已被关联，请刷新后重试", err)
			}
			return nil, fmt.Errorf("创建归档客户失败: %w", err)
		}
	} else if changed {
		if err := s.customers.Update(ctx, customer); err != nil {
			return nil, fmt.Errorf("补齐归档客户字段失败: %w", err)
		}
	}
	in.CustomerID = customer.ID
	return &clueArchiveLink{input: in, customer: customer, created: created, changed: changed || created}, nil
}

func (s *ClueArchiveService) resolveArchiveCustomer(ctx context.Context, in ArchiveClueInput) (*model.Customer, bool, error) {
	selectedID := in.CustomerID
	identifiers := in.Identifiers
	tenantID := tenant.WriteTenantID(ctx)
	var wechat personalWechatIdentity
	if identifiers.PersonalWXOpenID != "" {
		var err error
		wechat, err = newPersonalWechatIdentity(ctx, tenantID, in.SourceChannel, in.SourceAccountID, identifiers.PersonalWXOpenID)
		if err != nil {
			return nil, false, bizerr.Wrap(bizerr.CodeParamInvalid, "请核对微信来源账号和发送者", err)
		}
	} else if isPersonalWechatPlatform(in.SourceChannel) {
		if err := validatePersonalWechatSource(ctx, tenantID, in.SourceChannel, in.SourceAccountID); err != nil {
			return nil, false, bizerr.Wrap(bizerr.CodeParamInvalid, "请核对微信来源账号", err)
		}
	}
	if HasAnyIdentifier(identifiers) {
		matches, err := s.customers.FindByIdentityAll(
			ctx,
			identifiers.Phone,
			identifiers.Email,
			identifiers.WechatOpenID,
			identifiers.DouyinOpenID,
			identifiers.XiaohongshuID,
		)
		if err != nil {
			return nil, false, fmt.Errorf("查询归档客户身份失败: %w", err)
		}
		if identifiers.QQOpenID != "" {
			customer, err := s.customers.GetByUnifiedID(ctx, model.GenerateCustomerUnifiedID(&model.Customer{QQOpenID: identifiers.QQOpenID}))
			if err != nil {
				return nil, false, fmt.Errorf("查询归档客户统一身份失败: %w", err)
			}
			if customer != nil {
				matches = append(matches, customer)
			}
		}
		if identifiers.PersonalWXOpenID != "" {
			customer, err := wechat.find(ctx, s.customers)
			if err != nil {
				return nil, false, fmt.Errorf("查询归档微信客户失败: %w", err)
			}
			if customer != nil {
				matches = append(matches, customer)
			}
		}
		for _, customer := range matches {
			if selectedID != "" && customer.ID != selectedID {
				return nil, false, bizerr.New(bizerr.CodeConflict, "客户与身份标识冲突，请核对后再归档")
			}
			selectedID = customer.ID
		}
		if selectedID == "" {
			customer := &model.Customer{
				TenantID: tenantID, Phone: identifiers.Phone, Email: identifiers.Email,
				WechatOpenID: identifiers.WechatOpenID, DouyinOpenID: identifiers.DouyinOpenID,
				XiaohongshuID: identifiers.XiaohongshuID, QQOpenID: identifiers.QQOpenID,
				Tags: "[]", ChurnRisk: "low",
			}
			if identifiers.PersonalWXOpenID != "" {
				wechat.bind(customer)
			}
			return customer, true, nil
		}
	}
	if selectedID == "" {
		return nil, false, bizerr.New(bizerr.CodeParamInvalid, "归档线索缺少 customer_id 或可用身份标识")
	}
	var customer *model.Customer
	var err error
	if s.withTransaction != nil {
		customer, _, err = s.customers.LockMergeCustomers(ctx, selectedID, selectedID)
	} else {
		customer, err = s.customers.GetByID(ctx, selectedID)
	}
	if err != nil {
		return nil, false, fmt.Errorf("读取归档客户失败: %w", err)
	}
	if customer == nil {
		return nil, false, bizerr.New(bizerr.CodeNotFound, "关联客户不存在，请重新选择客户")
	}
	if isPersonalWechatPlatform(in.SourceChannel) {
		if customer.TenantID != tenantID || !isPersonalWechatPlatform(customer.SourceChannel) ||
			strings.TrimSpace(customer.SourceAccountID) != strings.TrimSpace(in.SourceAccountID) ||
			(identifiers.PersonalWXOpenID != "" && !wechat.matches(customer)) {
			return nil, false, bizerr.New(bizerr.CodeConflict, "客户与微信来源身份不一致，请核对后再归档")
		}
	}
	return customer, false, nil
}

func (s *ClueArchiveService) writeAudit(ctx context.Context, in ArchiveClueInput) error {
	if s.auditRepo == nil {
		return nil
	}
	actor := OperatorFromContext(ctx)
	detail, err := json.Marshal(map[string]any{
		"clue_id": in.ClueID, "customer_id": in.CustomerID,
		"owner_user_id": in.OwnerUserID, "summary": "clue_linked", "success": true,
	})
	if err != nil {
		return err
	}
	return s.auditRepo.Create(ctx, &model.OperationLog{
		TenantID: tenant.WriteTenantID(ctx),
		UserID:   actor.UserID, Username: actor.Username, Action: "clue_archive_link_customer",
		Module: "crm", Resource: "customer", ResourceID: in.CustomerID,
		Detail: string(detail),
	})
}
