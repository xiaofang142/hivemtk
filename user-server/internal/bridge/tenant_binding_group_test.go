package bridge

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func seedBridgeGroupOnlyFixture(t *testing.T) *model.ChannelAccount {
	t.Helper()
	database := setupBridgeTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{}, &model.MessageHub{}, &model.BridgeAccount{})
	systemCtx := tenant.WithSystemScope(context.Background())
	group := model.ChannelGroup{TenantID: 0, Code: "sagex", Name: "SageX", Direction: "both", OutboundPath: "bridge_outbox", MineMode: "bridge", Enabled: true}
	if err := database.WithContext(systemCtx).Create(&group).Error; err != nil {
		t.Fatalf("seed channel group: %v", err)
	}
	account := &model.ChannelAccount{
		TenantID: 1, ChannelID: 0, GroupCode: "sagex", Name: "sagex-source",
		IdentifyCode: "account-fixture-sagex-group", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := database.WithContext(systemCtx).Create(account).Error; err != nil {
		t.Fatalf("seed group-only account: %v", err)
	}
	return account
}

func TestIsBridgeOutboundChannelSupportsGroupCodesAndLegacyBrands(t *testing.T) {
	if !IsBridgeOutboundChannel("sagex") || !IsBridgeOutboundChannel("douyin") {
		t.Fatal("backend bridge outbox group and legacy brand must be accepted")
	}
	if IsBridgeOutboundChannel("telegram") || IsBridgeOutboundChannel("unknown") {
		t.Fatal("non bridge outbox groups and unknown channels must be rejected")
	}
}

func TestBridgeRequestIdentitySupportsGroupOnlySagexAccount(t *testing.T) {
	account := seedBridgeGroupOnlyFixture(t)
	accountID := strconv.FormatUint(uint64(account.ID), 10)
	for _, channel := range []string{"sagex", "douyin", "xiaohongshu"} {
		request := httptest.NewRequest(http.MethodGet, "/api/channelbus/outbox?channel="+channel+"&account_id="+accountID, nil)
		request.Header.Set("X-Channel-Identify-Code", account.IdentifyCode)
		_, bound, err := BridgeRequestIdentity(request, channel, accountID)
		if err != nil || bound == nil {
			t.Fatalf("channel=%s identity err=%v bound=%+v", channel, err, bound)
		}
		if bound.TenantID != 1 || bound.Channel != "sagex" || bound.GroupCode != "sagex" || bound.AccountID != accountID {
			t.Fatalf("channel=%s unexpected bound=%+v", channel, bound)
		}
	}
	request := httptest.NewRequest(http.MethodGet, "/api/channelbus/outbox?channel=telegram&account_id="+accountID, nil)
	request.Header.Set("X-Channel-Identify-Code", account.IdentifyCode)
	if _, _, err := BridgeRequestIdentity(request, "telegram", accountID); !errors.Is(err, ErrBridgeIdentityMismatch) {
		t.Fatalf("mismatched channel error=%v", err)
	}
}

func TestBindBridgeRequestIdentityCarriesGroupCode(t *testing.T) {
	account := seedBridgeGroupOnlyFixture(t)
	ctx := bindingCtxWithIdentifyCode(t, "channel=sagex&account_id="+strconv.FormatUint(uint64(account.ID), 10), account.IdentifyCode)
	channel, accountID, err := BindBridgeRequestIdentity(ctx, "sagex", strconv.FormatUint(uint64(account.ID), 10))
	if err != nil || channel != "sagex" || accountID != strconv.FormatUint(uint64(account.ID), 10) {
		t.Fatalf("bind channel=%q account=%q err=%v", channel, accountID, err)
	}
	identity, ok := BridgeIdentityFromContext(ctx)
	if !ok || identity == nil || identity.GroupCode != "sagex" || identity.Channel != "sagex" || identity.TenantID != 1 {
		t.Fatalf("context identity=%+v", identity)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/channelbus/outbox?channel=douyin&account_id="+strconv.FormatUint(uint64(account.ID), 10), nil)
	request.Header.Set("X-Channel-Identify-Code", account.IdentifyCode)
	_, bound, err := BridgeTenantForRequest(request, "douyin", strconv.FormatUint(uint64(account.ID), 10))
	if err != nil || bound == nil || bound.GroupCode != "sagex" || bound.Channel != "sagex" {
		t.Fatalf("tenant request bound=%+v err=%v", bound, err)
	}
}

func TestBridgeRequestIdentityKeepsLegacyChannelGroupCode(t *testing.T) {
	database := setupBridgeTestDB(t, &model.Channel{}, &model.ChannelAccount{})
	systemCtx := tenant.WithSystemScope(context.Background())
	channel := model.Channel{TenantID: 1, Name: "Douyin", Code: "douyin", Type: "dm", Enabled: true}
	if err := database.WithContext(systemCtx).Create(&channel).Error; err != nil {
		t.Fatalf("seed legacy channel: %v", err)
	}
	account := &model.ChannelAccount{
		TenantID: 1, ChannelID: channel.ID, Name: "legacy-douyin", IdentifyCode: "account-fixture-legacy-douyin-group",
		Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := database.WithContext(systemCtx).Create(account).Error; err != nil {
		t.Fatalf("seed legacy account: %v", err)
	}
	accountID := strconv.FormatUint(uint64(account.ID), 10)
	request := httptest.NewRequest(http.MethodGet, "/api/channelbus/outbox?channel=douyin&account_id="+accountID, nil)
	request.Header.Set("X-Channel-Identify-Code", account.IdentifyCode)
	_, bound, err := BridgeRequestIdentity(request, "douyin", accountID)
	if err != nil || bound == nil || bound.Channel != "douyin" || bound.GroupCode != "sagex" || bound.TenantID != 1 {
		t.Fatalf("legacy bound=%+v err=%v", bound, err)
	}
	if !strings.EqualFold(bound.AccountID, accountID) {
		t.Fatalf("legacy account id=%q want %q", bound.AccountID, accountID)
	}
}
