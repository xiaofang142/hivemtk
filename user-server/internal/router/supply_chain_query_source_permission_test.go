package router

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
)

type supplyChainSourcePermissionStoreStub struct {
	message            *model.MessageHub
	customers          []*model.Customer
	unifiedCustomer    *model.Customer
	messageErr         error
	customersErr       error
	messageCalls       int
	unifiedCustomerReq string
}

func (stub *supplyChainSourcePermissionStoreStub) LoadSupplyChainQuerySourceMessage(_ context.Context, _ uint, _, _, _ string) (*model.MessageHub, error) {
	stub.messageCalls++
	return stub.message, stub.messageErr
}

func (stub *supplyChainSourcePermissionStoreStub) LoadSupplyChainQuerySourceCustomers(_ context.Context, _ uint, _, _, _, _ string) ([]*model.Customer, error) {
	return stub.customers, stub.customersErr
}

func (stub *supplyChainSourcePermissionStoreStub) LoadSupplyChainQueryCustomerByUnifiedID(_ context.Context, _ uint, unifiedID string) (*model.Customer, error) {
	stub.unifiedCustomerReq = unifiedID
	return stub.unifiedCustomer, nil
}

func supplyChainSourcePermissionFixture() (*model.MessageHub, model.Customer, repository.SupplyChainQuerySourceReference) {
	occurred := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	hub := &model.MessageHub{
		ID: 501, TenantID: 71, GroupCode: "qq", AccountID: "101", ConversationID: "conv-1",
		MsgID: "msg-1", Direction: "inbound", MsgType: "text", SenderID: "member-1",
		SenderName: "成员一", Content: "合成来源原话", SentAt: occurred,
	}
	customer := model.Customer{
		TenantID: 71, ID: "customer-1", UnifiedID: "qq:member-1", Name: "合成客户",
		SourceChannel: "qq", SourceAccountID: "101", SourceConversationID: "conv-1", SourceMessageID: "msg-1",
		Industry: "广告", QQOpenID: "member-1",
	}
	ref := repository.SupplyChainQuerySourceReference{
		AccountID: "101", SessionID: "conv-1", MessageID: strconv.FormatUint(uint64(hub.ID), 10), AuthorID: "member-1",
	}
	return hub, customer, ref
}

func supplyChainSourcePermissionScope(viewerUserID uint, accounts ...string) service.CustomerDataScope {
	rules := make([]service.CustomerAccountRule, 0, len(accounts))
	for _, account := range accounts {
		rules = append(rules, service.CustomerAccountRule{AccountID: account, SourceAccountIDs: []string{account}, Role: "viewer"})
	}
	return service.CustomerDataScope{
		UserID: viewerUserID, RestrictedAccounts: true,
		AccountIDs: append([]string(nil), accounts...), AccountRules: rules,
	}
}

func TestSupplyChainQuerySourcePermissionHonorsAccountRuleIndustryAndOwner(t *testing.T) {
	hub, customer, ref := supplyChainSourcePermissionFixture()
	ctx := tenant.WithTenantID(context.Background(), hub.TenantID)
	store := &supplyChainSourcePermissionStoreStub{message: hub, customers: []*model.Customer{&customer}}
	permission := &service.CustomerPermissionService{}
	resolver := service.NewSupplyChainQuerySourcePermissionResolver(permission, store)
	scope := supplyChainSourcePermissionScope(8, "101")
	scope.AccountRules[0].Industries = []string{"教育"}
	allowed, err := resolver.AuthorizeSupplyChainQuerySource(ctx, hub.TenantID, 8, scope, ref)
	if err != nil {
		t.Fatalf("industry mismatch resolution failed: %v", err)
	}
	if allowed {
		t.Fatal("industry pairing mismatch must deny source")
	}
	scope.AccountRules[0].Industries = []string{"广告"}
	scope.OnlyOwned = true
	allowed, err = resolver.AuthorizeSupplyChainQuerySource(ctx, hub.TenantID, 8, scope, ref)
	if err != nil {
		t.Fatalf("unowned customer resolution failed: %v", err)
	}
	if allowed {
		t.Fatal("OnlyOwned without owner must deny source")
	}
	owner := uint(8)
	customer.OwnerUserID = &owner
	allowed, err = resolver.AuthorizeSupplyChainQuerySource(ctx, hub.TenantID, 8, scope, ref)
	if err != nil {
		t.Fatalf("owned customer resolution failed: %v", err)
	}
	if !allowed {
		t.Fatal("matching industry and owner should allow source")
	}
	otherOwner := uint(9)
	customer.OwnerUserID = &otherOwner
	allowed, err = resolver.AuthorizeSupplyChainQuerySource(ctx, hub.TenantID, 8, scope, ref)
	if err != nil || allowed {
		t.Fatalf("foreign owner must deny source, allowed=%v err=%v", allowed, err)
	}
	scope.OnlyOwned = false
	scope.AccountRules = nil
	scope.AccountIDs = []string{"102"}
	allowed, err = resolver.AuthorizeSupplyChainQuerySource(ctx, hub.TenantID, 8, scope, ref)
	if err != nil || allowed {
		t.Fatalf("account mismatch must deny source, allowed=%v err=%v", allowed, err)
	}
}

func TestSupplyChainQuerySourcePermissionAllAccountsStillRequiresRealOrigin(t *testing.T) {
	hub, customer, ref := supplyChainSourcePermissionFixture()
	ctx := tenant.WithTenantID(context.Background(), hub.TenantID)
	scope := service.CustomerDataScope{UserID: 7, AllAccounts: true}
	permission := &service.CustomerPermissionService{}
	emptyStore := &supplyChainSourcePermissionStoreStub{message: hub}
	resolver := service.NewSupplyChainQuerySourcePermissionResolver(permission, emptyStore)
	allowed, err := resolver.AuthorizeSupplyChainQuerySource(ctx, hub.TenantID, 7, scope, ref)
	if err != nil || allowed {
		t.Fatalf("AllAccounts without customer origin must deny source, allowed=%v err=%v", allowed, err)
	}
	noSourceMessageStore := &supplyChainSourcePermissionStoreStub{customers: []*model.Customer{&customer}}
	resolver = service.NewSupplyChainQuerySourcePermissionResolver(permission, noSourceMessageStore)
	allowed, err = resolver.AuthorizeSupplyChainQuerySource(ctx, hub.TenantID, 7, scope, ref)
	if err != nil || allowed {
		t.Fatalf("AllAccounts without source message must deny source, allowed=%v err=%v", allowed, err)
	}
	store := &supplyChainSourcePermissionStoreStub{message: hub, customers: []*model.Customer{&customer}}
	resolver = service.NewSupplyChainQuerySourcePermissionResolver(permission, store)
	allowed, err = resolver.AuthorizeSupplyChainQuerySource(ctx, hub.TenantID, 7, scope, ref)
	if err != nil || !allowed {
		t.Fatalf("AllAccounts with verified origin should allow source, allowed=%v err=%v", allowed, err)
	}
}

func TestSupplyChainQuerySourcePermissionValidatesTenantViewerAndErrors(t *testing.T) {
	hub, customer, ref := supplyChainSourcePermissionFixture()
	ctx := tenant.WithTenantID(context.Background(), hub.TenantID)
	scope := service.CustomerDataScope{UserID: 7, AllAccounts: true}
	store := &supplyChainSourcePermissionStoreStub{message: hub, customers: []*model.Customer{&customer}}
	permission := &service.CustomerPermissionService{}
	resolver := service.NewSupplyChainQuerySourcePermissionResolver(permission, store)
	cases := []struct {
		name         string
		ctx          context.Context
		tenantID     uint
		viewerUserID uint
		scope        service.CustomerDataScope
		source       repository.SupplyChainQuerySourceReference
	}{
		{"tenant mismatch context", tenant.WithTenantID(context.Background(), 72), hub.TenantID, 7, scope, ref},
		{"system scope", tenant.WithSystemScope(ctx), hub.TenantID, 7, scope, ref},
		{"zero viewer", ctx, hub.TenantID, 0, scope, ref},
		{"scope viewer mismatch", ctx, hub.TenantID, 7, service.CustomerDataScope{UserID: 8, AllAccounts: true}, ref},
		{"unshaped scope", ctx, hub.TenantID, 7, service.CustomerDataScope{UserID: 7}, ref},
		{"empty author", ctx, hub.TenantID, 7, scope, repository.SupplyChainQuerySourceReference{AccountID: "101", SessionID: "conv-1", MessageID: ref.MessageID}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			store.messageCalls = 0
			allowed, err := resolver.AuthorizeSupplyChainQuerySource(testCase.ctx, testCase.tenantID, testCase.viewerUserID, testCase.scope, testCase.source)
			if err != nil || allowed {
				t.Fatalf("invalid request must fail closed, allowed=%v err=%v", allowed, err)
			}
			if store.messageCalls != 0 {
				t.Fatalf("invalid request must not load source message, calls=%d", store.messageCalls)
			}
		})
	}
	failingMessageStore := &supplyChainSourcePermissionStoreStub{messageErr: errors.New("message store unavailable")}
	resolver = service.NewSupplyChainQuerySourcePermissionResolver(permission, failingMessageStore)
	allowed, err := resolver.AuthorizeSupplyChainQuerySource(ctx, hub.TenantID, 7, scope, ref)
	if err == nil || allowed {
		t.Fatalf("message store failure must propagate and deny, allowed=%v err=%v", allowed, err)
	}
	failingCustomerStore := &supplyChainSourcePermissionStoreStub{message: hub, customersErr: errors.New("customer store unavailable")}
	resolver = service.NewSupplyChainQuerySourcePermissionResolver(permission, failingCustomerStore)
	allowed, err = resolver.AuthorizeSupplyChainQuerySource(ctx, hub.TenantID, 7, scope, ref)
	if err == nil || allowed {
		t.Fatalf("customer store failure must propagate and deny, allowed=%v err=%v", allowed, err)
	}
}

func TestSupplyChainQuerySourcePermissionUsesMergedOriginAndPersonalWechatIdentity(t *testing.T) {
	hub, customer, ref := supplyChainSourcePermissionFixture()
	ctx := tenant.WithTenantID(context.Background(), hub.TenantID)
	permission := &service.CustomerPermissionService{}
	secondary := customer
	secondary.ID, secondary.SourceAccountID, secondary.UnifiedID = "origin-secondary", "102", "qq:member-2"
	secondary.SourceConversationID, secondary.SourceMessageID = "conv-2", "msg-2"
	encoded, err := json.Marshal([]model.Customer{customer, secondary})
	if err != nil {
		t.Fatalf("encode origins failed: %v", err)
	}
	merged := customer
	merged.ID = "customer-merged"
	merged.CRMOrigins = string(encoded)
	store := &supplyChainSourcePermissionStoreStub{message: hub, customers: []*model.Customer{&merged}}
	resolver := service.NewSupplyChainQuerySourcePermissionResolver(permission, store)
	allowed, err := resolver.AuthorizeSupplyChainQuerySource(ctx, hub.TenantID, 8, supplyChainSourcePermissionScope(8, "102"), ref)
	if err != nil || allowed {
		t.Fatalf("primary origin requires primary account permission, allowed=%v err=%v", allowed, err)
	}
	allowed, err = resolver.AuthorizeSupplyChainQuerySource(ctx, hub.TenantID, 8, supplyChainSourcePermissionScope(8, "101"), ref)
	if err != nil || !allowed {
		t.Fatalf("primary origin with primary account should allow, allowed=%v err=%v", allowed, err)
	}

	personalHub := &model.MessageHub{
		ID: 601, TenantID: 71, GroupCode: "personal_wx", AccountID: "wx-account", ConversationID: "wx-conv",
		MsgID: "wx-msg", Direction: "inbound", MsgType: "text", SenderID: "wxid-1",
		SenderName: "微信客户", Content: "个人微信原话", SentAt: hub.SentAt,
	}
	encodedIdentity := fmt.Sprintf("%d:%d:%s%s", 71, len("wx-account"), "wx-account", "wxid-1")
	digest := sha256.Sum256([]byte(encodedIdentity))
	unifiedID := "personal_wx_v2:" + base64.RawURLEncoding.EncodeToString(digest[:])
	legacyID := model.GenerateCustomerUnifiedID(&model.Customer{PersonalWXOpenID: "wxid-1"})
	personalCustomer := model.Customer{
		TenantID: 71, ID: "wx-customer", UnifiedID: unifiedID, Name: "微信客户",
		SourceChannel: "personal_wx", SourceAccountID: "wx-account", SourceConversationID: "wx-conv",
		SourceMessageID: "wx-msg", PersonalWXOpenID: "wxid-1", Industry: "广告",
	}
	personalRef := repository.SupplyChainQuerySourceReference{
		AccountID: "wx-account", SessionID: "wx-conv", MessageID: strconv.FormatUint(uint64(personalHub.ID), 10), AuthorID: "wxid-1",
	}
	personalStore := &supplyChainSourcePermissionStoreStub{message: personalHub, customers: []*model.Customer{&personalCustomer}}
	resolver = service.NewSupplyChainQuerySourcePermissionResolver(permission, personalStore)
	allowed, err = resolver.AuthorizeSupplyChainQuerySource(ctx, 71, 7, service.CustomerDataScope{UserID: 7, AllAccounts: true}, personalRef)
	if err != nil || !allowed {
		t.Fatalf("matching personal wechat identity should allow, allowed=%v err=%v", allowed, err)
	}
	legacyCustomer := personalCustomer
	legacyCustomer.UnifiedID = legacyID
	personalStore = &supplyChainSourcePermissionStoreStub{message: personalHub, customers: []*model.Customer{&legacyCustomer}}
	resolver = service.NewSupplyChainQuerySourcePermissionResolver(permission, personalStore)
	allowed, err = resolver.AuthorizeSupplyChainQuerySource(ctx, 71, 7, service.CustomerDataScope{UserID: 7, AllAccounts: true}, personalRef)
	if err != nil || !allowed {
		t.Fatalf("legacy personal wechat without current identity should allow, allowed=%v err=%v", allowed, err)
	}
	current := legacyCustomer
	personalStore.unifiedCustomer = &current
	allowed, err = resolver.AuthorizeSupplyChainQuerySource(ctx, 71, 7, service.CustomerDataScope{UserID: 7, AllAccounts: true}, personalRef)
	if err != nil || allowed {
		t.Fatalf("legacy personal wechat with current identity must deny, allowed=%v err=%v", allowed, err)
	}
	if personalStore.unifiedCustomerReq != unifiedID {
		t.Fatalf("personal wechat current identity lookup mismatch: %q", personalStore.unifiedCustomerReq)
	}
}
