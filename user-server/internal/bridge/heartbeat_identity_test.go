package bridge

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestHeartbeatReturnsVerifiedCanonicalIdentity(t *testing.T) {
	database := setupBridgeTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{}, &model.MessageHub{})
	handler := NewBridgeIngestHandlerWithMock(nil, nil)
	fixture := seedCanonicalBridgeFixture(t, database, 7, "personal_wx", "heartbeat-identity")
	useRecordingRepo(t)
	w := runHeartbeatRequest(t, handler, fixture.Code, "wx_personal", "")
	if w.Code != http.StatusOK {
		t.Fatalf("已验证心跳应成功，实际状态 %d", w.Code)
	}
	var result struct {
		Online   bool              `json:"online"`
		Identity map[string]string `json:"identity"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Online || result.Identity["tenant_id"] != strconv.FormatUint(uint64(fixture.TenantID), 10) || result.Identity["channel"] != NormalizeBridgeChannel(model.ChannelPersonalWX) || result.Identity["account_id"] != fixture.AccountID {
		t.Fatalf("心跳应返回已验证的规范身份，实际 online=%v identity=%v", result.Online, result.Identity)
	}
}

func TestHeartbeatIdentitySurvivesIdentifyCodeRotation(t *testing.T) {
	database, handler, fixture := newCanonicalAckHandler(t, "personal_wx", "heartbeat-rotation")
	useRecordingRepo(t)
	before := runHeartbeatRequest(t, handler, fixture.Code, "personal_wx", "")
	if before.Code != http.StatusOK {
		t.Fatalf("轮换前心跳应成功，实际状态 %d", before.Code)
	}
	rotatedCode := fixture.Code + "-rotated"
	if err := database.WithContext(tenant.WithTenantID(t.Context(), fixture.TenantID)).Model(&model.ChannelAccount{}).Where("id = ?", fixture.AccountID).Update("identify_code", rotatedCode).Error; err != nil {
		t.Fatal(err)
	}
	after := runHeartbeatRequest(t, handler, rotatedCode, "personal_wx", fixture.AccountID)
	if after.Code != http.StatusOK {
		t.Fatalf("轮换后心跳应成功，实际状态 %d", after.Code)
	}
	var previous, current map[string]json.RawMessage
	if err := json.Unmarshal(before.Body.Bytes(), &previous); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(after.Body.Bytes(), &current); err != nil {
		t.Fatal(err)
	}
	if len(previous["identity"]) == 0 || string(previous["identity"]) != string(current["identity"]) {
		t.Fatalf("识别码轮换前后可信身份应一致，实际 before=%s after=%s", previous["identity"], current["identity"])
	}
}

func TestHeartbeatDoesNotExposeIdentityOnRejectedOrProbeRequests(t *testing.T) {
	_, handler, fixture := newCanonicalAckHandler(t, "personal_wx", "heartbeat-rejected")
	useRecordingRepo(t)
	for _, tc := range []struct {
		name    string
		code    string
		channel string
		account string
		status  int
	}{
		{name: "probe", status: http.StatusOK},
		{name: "unverified", channel: "personal_wx", account: fixture.AccountID, status: http.StatusNotFound},
		{name: "conflicting-account", code: fixture.Code, channel: "personal_wx", account: "9999999", status: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := runHeartbeatRequest(t, handler, tc.code, tc.channel, tc.account)
			var result map[string]json.RawMessage
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if w.Code != tc.status || len(result["identity"]) != 0 {
				t.Fatalf("未验证请求不应返回可信身份，实际状态 %d identity=%s", w.Code, result["identity"])
			}
		})
	}
}
