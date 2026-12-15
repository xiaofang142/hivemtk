package platform

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"hivemtk-user/internal/config"
	"hivemtk-user/internal/pkg/edition"
)

func TestReportHeartbeatUsesMerchantEdition(t *testing.T) {
	previous, confirmed := edition.Current(), edition.Confirmed()
	t.Cleanup(func() {
		if confirmed {
			edition.ResetForTest(previous)
		} else {
			edition.ResetUnconfirmedForTest()
		}
	})
	for _, test := range []struct {
		name, merchant, response, initial, want string
		refused                                 bool
	}{
		{"upgrade", "merchant", `{"code":0,"data":{"version_type":"custom"}}`, "opensource", "custom", false},
		{"downgrade", "merchant", `{"code":200,"data":{"version_type":"opensource"}}`, "custom", "opensource", false},
		{"anonymous", "", `{"code":0,"data":{"version_type":"custom"}}`, "opensource", "opensource", false},
		{"invalid", "merchant", `{"code":0,"data":{"version_type":"unknown"}}`, "custom", "custom", false},
		{"missing code", "merchant", `{"data":{"version_type":"custom"}}`, "opensource", "opensource", false},
		{"refused", "merchant", `{"code":500,"data":{"version_type":"custom"}}`, "opensource", "opensource", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			edition.ResetForTest(test.initial)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, test.response)
			}))
			defer server.Close()
			withPlatformConfig(t, &config.PlatformConfig{APIURL: server.URL})
			client := &Client{httpClient: server.Client(), merchantSecret: "test-only"}
			err := client.ReportHeartbeat(&ReportHeartbeatReq{InstallID: "test-install", MerchantKey: test.merchant})
			if (err != nil) != test.refused || edition.Current() != test.want {
				t.Fatalf("edition=%s, want %s, err=%v", edition.Current(), test.want, err)
			}
		})
	}
}
