//go:build integration

package router

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/bridge"
	"hivemtk-user/internal/channelgw"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
)

type sagexAcceptanceAttempt struct {
	BatchID        string          `json:"batch_id"`
	InstallationID string          `json:"installation_id"`
	Messages       json.RawMessage `json:"messages"`
	ACKStatuses    []string        `json:"ack_statuses"`
	CommittedRows  int64           `json:"committed_rows"`
}

type sagexAcceptanceFaults struct {
	mu       sync.Mutex
	attempts []sagexAcceptanceAttempt
	errors   []string
}

func TestInboxPolicySageXUploaderAcceptance(t *testing.T) {
	if os.Getenv("SAGEX_UPLOADER_ACCEPTANCE") != "1" {
		t.Skip("SAGEX_UPLOADER_ACCEPTANCE=1 is required for the local Android uploader acceptance")
	}
	f := newRouterInboxAcceptance(t)
	f.login(t, 1)
	f.login(t, 2)
	repository, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	sagexRoot := filepath.Join(filepath.Dir(repository), "sagex")
	report := os.Getenv("OUTBOUND_ACCEPTANCE_REPORT_DIR")
	if report == "" {
		report = t.TempDir()
	}
	if err := os.MkdirAll(report, 0700); err != nil {
		t.Fatal(err)
	}
	for _, app := range []struct {
		name, packageName, platform string
	}{
		{"wechat-listener", "com.tiswu.wechatlistener", "personal_wx"},
		{"qq-listener", "com.tiswu.qqlistener", "qq"},
	} {
		t.Run(app.name, func(t *testing.T) {
			expectedGroup := channelgroup.LegacyChannelGroupCode(app.platform)
			var group model.ChannelGroup
			if err := f.database.Where("code = ? AND tenant_id = ?", expectedGroup, 0).First(&group).Error; err != nil {
				t.Fatalf("production migrations did not create the source channel group: %v", err)
			}
			f.channelID = group.ID
			accounts := make(map[uint]dto.ChannelAccountDetail)
			for tenantID := uint(1); tenantID <= 2; tenantID++ {
				response, _, _ := f.request(t, http.MethodPost, "/api/channel-accounts", tenantID, f.accountPayload("029-sagex-"+app.name), "", http.StatusOK, "0")
				created := decodeRouterAcceptance[dto.ChannelAccountDetail](t, response.Data)
				account := f.detail(t, tenantID, created.ID)
				if account.ID == 0 || account.IdentifyCode == "" || account.GroupReplyEnabled || account.GroupLeadEnabled || account.PrivateReplyEnabled || account.PrivateLeadEnabled {
					t.Fatal("source account or default-off policy is incomplete")
				}
				accounts[tenantID] = account
			}
			account := accounts[1]
			accountID := strconv.FormatUint(uint64(account.ID), 10)
			faults := &sagexAcceptanceFaults{}
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				faults.mu.Lock()
				defer faults.mu.Unlock()
				if r.Method != http.MethodPost || r.URL.Path != "/api/channelbus/gateway" || r.Header.Get("X-Channel-Identify-Code") != account.IdentifyCode {
					faults.errors = append(faults.errors, "request escaped the isolated source account or gateway")
					http.Error(w, "isolated gateway only", http.StatusForbidden)
					return
				}
				raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
				if err != nil {
					faults.errors = append(faults.errors, "request body read failed")
					http.Error(w, "read failed", http.StatusBadRequest)
					return
				}
				var attempt sagexAcceptanceAttempt
				if err := json.Unmarshal(raw, &attempt); err != nil {
					faults.errors = append(faults.errors, "request JSON decode failed")
					http.Error(w, "invalid JSON", http.StatusBadRequest)
					return
				}
				index := len(faults.attempts)
				if index != 0 {
					r.Body = io.NopCloser(bytes.NewReader(raw))
					recorder := httptest.NewRecorder()
					f.server.Config.Handler.ServeHTTP(recorder, r)
					var response bridge.UnifiedChannelGatewayResponse
					if recorder.Code != http.StatusOK || json.Unmarshal(recorder.Body.Bytes(), &response) != nil {
						faults.errors = append(faults.errors, fmt.Sprintf("production gateway did not return ACKs: HTTP %d", recorder.Code))
					}
					for _, ack := range response.Acks {
						if ack == nil {
							faults.errors = append(faults.errors, "production gateway returned a nil ACK")
							continue
						}
						attempt.ACKStatuses = append(attempt.ACKStatuses, ack.Status)
					}
					if err := f.database.Model(&model.MessageHub{}).Where("tenant_id = ? AND group_code = ? AND account_id = ? AND direction = ?", 1, expectedGroup, accountID, "inbound").Count(&attempt.CommittedRows).Error; err != nil {
						faults.errors = append(faults.errors, "committed message count failed")
					}
					faults.attempts = append(faults.attempts, attempt)
					if index >= 2 {
						for name, values := range recorder.Header() {
							for _, value := range values {
								w.Header().Add(name, value)
							}
						}
						w.WriteHeader(recorder.Code)
						_, _ = w.Write(recorder.Body.Bytes())
						return
					}
				} else {
					if err := f.database.Model(&model.MessageHub{}).Where("tenant_id = ? AND group_code = ? AND account_id = ?", 1, expectedGroup, accountID).Count(&attempt.CommittedRows).Error; err != nil {
						faults.errors = append(faults.errors, "pre-ingress message count failed")
					}
					faults.attempts = append(faults.attempts, attempt)
				}
				connection, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					faults.errors = append(faults.errors, "fault socket hijack failed")
					return
				}
				_ = connection.Close()
			}))
			defer server.Close()
			logPath := filepath.Join(report, app.name+".log")
			log, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
			if err != nil {
				t.Fatal(err)
			}
			defer log.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			command := exec.CommandContext(ctx, "./gradlew", "--no-daemon", "--max-workers=1", ":app:testDebugUnitTest", "--rerun", "--tests", app.packageName+".upload.UploadBackendAcceptanceTest")
			command.Dir = filepath.Join(sagexRoot, app.name)
			command.Env = append(os.Environ(), "SAGEX_ACCEPTANCE_ENDPOINT="+server.URL+"/api/channelbus/gateway", "SAGEX_ACCEPTANCE_IDENTIFY_CODE="+account.IdentifyCode, "SAGEX_ACCEPTANCE_CERTIFICATE="+base64.StdEncoding.EncodeToString(server.Certificate().Raw))
			command.Stdout, command.Stderr = log, log
			runErr := command.Run()
			faults.mu.Lock()
			attempts := append([]sagexAcceptanceAttempt(nil), faults.attempts...)
			problems := append([]string(nil), faults.errors...)
			faults.mu.Unlock()
			encoded, err := json.MarshalIndent(map[string]any{"attempts": attempts, "errors": problems}, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(report, app.name+"-http.json"), encoded, 0600); err != nil {
				t.Fatal(err)
			}
			if runErr != nil || len(problems) != 0 {
				t.Fatalf("actual uploader acceptance failed: gradle=%v gateway=%v log=%s", runErr, problems, logPath)
			}
			xmlPath := filepath.Join(command.Dir, "app/build/test-results/testDebugUnitTest", "TEST-"+app.packageName+".upload.UploadBackendAcceptanceTest.xml")
			xmlBytes, err := os.ReadFile(xmlPath)
			if err != nil {
				t.Fatal(err)
			}
			var suite struct {
				Tests    int `xml:"tests,attr"`
				Skipped  int `xml:"skipped,attr"`
				Failures int `xml:"failures,attr"`
				Errors   int `xml:"errors,attr"`
			}
			if err := xml.Unmarshal(xmlBytes, &suite); err != nil || suite.Tests != 1 || suite.Skipped != 0 || suite.Failures != 0 || suite.Errors != 0 {
				t.Fatalf("actual uploader test did not execute cleanly: %+v err=%v", suite, err)
			}
			if err := os.WriteFile(filepath.Join(report, app.name+".xml"), xmlBytes, 0600); err != nil {
				t.Fatal(err)
			}
			if len(attempts) != 3 || attempts[0].CommittedRows != 0 || attempts[1].CommittedRows != 3 || attempts[2].CommittedRows != 3 {
				t.Fatalf("physical POST count or transactional deduplication is wrong: %+v", attempts)
			}
			batchIDs := make(map[string]bool)
			for index, attempt := range attempts {
				if attempt.BatchID == "" || batchIDs[attempt.BatchID] || attempt.InstallationID == "" || attempt.InstallationID != attempts[0].InstallationID || !bytes.Equal(attempt.Messages, attempts[0].Messages) {
					t.Fatal("retry changed frozen events or reused a batch identity")
				}
				batchIDs[attempt.BatchID] = true
				if index == 0 {
					continue
				}
				want := "accepted"
				if index == 2 {
					want = "duplicate"
				}
				if len(attempt.ACKStatuses) != 3 {
					t.Fatal("production gateway omitted per-event ACKs")
				}
				for _, status := range attempt.ACKStatuses {
					if status != want {
						t.Fatalf("unexpected ACK after socket failure: got=%s want=%s", status, want)
					}
				}
			}
			var messages []*channelgw.IngestMessage
			if err := json.Unmarshal(attempts[0].Messages, &messages); err != nil || len(messages) != 3 {
				t.Fatalf("invalid frozen client messages: %v", err)
			}
			f.assertSageXInbox(t, app.platform, account.ID, messages)
			response, _, _ := f.request(t, http.MethodGet, "/api/inbox/conversations?account_id="+strconv.FormatUint(uint64(accounts[2].ID), 10), 2, nil, "", http.StatusOK, "0")
			otherTenant := decodeRouterAcceptance[routerAcceptancePage[model.InboxConversation]](t, response.Data)
			if otherTenant.Total != 0 || len(otherTenant.List) != 0 {
				t.Fatal("source upload leaked into the other tenant's account")
			}
			t.Logf("%s: 3 physical TLS POSTs; 0/3/3 committed rows; accepted ACK lost, duplicate ACK persisted; 2-member group and private thread visible", app.name)
		})
	}
}

func (f *routerInboxAcceptance) assertSageXInbox(t *testing.T, platform string, accountID uint, messages []*channelgw.IngestMessage) {
	t.Helper()
	account := strconv.FormatUint(uint64(accountID), 10)
	expectedGroup := channelgroup.LegacyChannelGroupCode(platform)
	expected := make(map[string]*channelgw.IngestMessage)
	for _, message := range messages {
		expected[message.EventID] = message
	}
	response, _, _ := f.request(t, http.MethodGet, "/api/inbox/conversations?platform="+expectedGroup+"&account_id="+account+"&page_size=200", 1, nil, "", http.StatusOK, "0")
	conversations := decodeRouterAcceptance[routerAcceptancePage[model.InboxConversation]](t, response.Data)
	if conversations.Total != 2 || len(conversations.List) != 2 {
		t.Fatalf("actual uploader did not create exactly one group and one private conversation: total=%d", conversations.Total)
	}
	visible := make(map[string]bool)
	groups := 0
	for _, conversation := range conversations.List {
		if conversation.TenantID != 1 || conversation.GroupCode != expectedGroup || conversation.AccountID != account {
			t.Fatal("source inbox escaped tenant, channel or account scope")
		}
		if conversation.IsGroup {
			groups++
			query := url.Values{"platform": {expectedGroup}, "account_id": {account}, "group_key": {conversation.GroupKey}, "page_size": {"200"}}
			response, _, _ := f.request(t, http.MethodGet, "/api/inbox/group-thread?"+query.Encode(), 1, nil, "", http.StatusOK, "0")
			group := decodeRouterAcceptance[struct {
				Total   int64 `json:"total"`
				Members []struct {
					SenderID string `json:"sender_id"`
				} `json:"members"`
			}](t, response.Data)
			if group.Total != 2 || len(group.Members) != 2 || group.Members[0].SenderID == group.Members[1].SenderID {
				t.Fatal("actual uploader group lost a message or a member")
			}
		}
		path := fmt.Sprintf("/api/inbox/conversations/%d/messages?page_size=200", conversation.ID)
		response, _, _ := f.request(t, http.MethodGet, path, 1, nil, "", http.StatusOK, "0")
		page := decodeRouterAcceptance[routerAcceptancePage[struct {
			MsgID       string `json:"msg_id"`
			AccountID   string `json:"account_id"`
			Content     string `json:"content"`
			SourceState string `json:"source_state"`
			IsGroup     bool   `json:"is_group"`
		}]](t, response.Data)
		if page.Total != int64(conversation.TotalCount) || page.Total != int64(len(page.List)) {
			t.Fatal("source inbox counter includes duplicates or omits acknowledged events")
		}
		for _, row := range page.List {
			message := expected[row.MsgID]
			if message == nil || visible[row.MsgID] || row.AccountID != account || row.Content != message.Content || row.SourceState != "complete" || row.IsGroup != conversation.IsGroup || !strings.Contains(row.Content, "🙂") {
				t.Fatal("acknowledged uploader event is missing, changed, duplicated or misrouted")
			}
			visible[row.MsgID] = true
		}
		f.request(t, http.MethodGet, path, 2, nil, "", http.StatusNotFound, "")
	}
	if groups != 1 || len(visible) != len(expected) || len(expected) != 3 {
		t.Fatal("actual uploader events are not complete in the production inbox")
	}
}
