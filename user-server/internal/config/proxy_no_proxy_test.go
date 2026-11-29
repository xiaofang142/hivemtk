package config

import (
	"net/http"
	"testing"
)

// F-S001-02 回归：no_proxy 必须真正生效，否则启用代理后 localhost / 内网 /
// 平台与推理端点会被送进外部代理。
func TestConfiguredProxyFuncHonorsNoProxy(t *testing.T) {
	proxyFunc := newConfiguredProxyFunc(ProxyConfig{
		Enabled:    true,
		HTTPProxy:  "http://proxy.internal:7890",
		HTTPSProxy: "http://proxy.internal:7890",
		NoProxy:    "localhost,127.0.0.1,10.0.0.0/8,.internal.example",
	})

	cases := []struct {
		name      string
		url       string
		wantProxy bool
	}{
		{"loopback ipv4", "http://127.0.0.1:8204/healthz", false},
		{"localhost", "http://localhost:8205/api/health", false},
		{"private cidr", "http://10.2.3.4/metrics", false},
		{"domain suffix", "https://api.internal.example/v1", false},
		{"public https", "https://api.telegram.org/botX/sendMessage", true},
		{"public http", "http://example.com/", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, tc.url, nil)
			if err != nil {
				t.Fatalf("build request: %v", err)
			}
			got, err := proxyFunc(req)
			if err != nil {
				t.Fatalf("proxy func: %v", err)
			}
			if (got != nil) != tc.wantProxy {
				t.Fatalf("proxy for %s = %v (want proxy=%v)", tc.url, got, tc.wantProxy)
			}
		})
	}
}
