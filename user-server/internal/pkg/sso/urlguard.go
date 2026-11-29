package sso

import (
	"bytes"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"hivemtk-user/internal/pkg/urlguard"
)

// 本文件是 OIDC 出站请求的统一防线（审计 S003-01）。
//
// 两层：
//   - 配置/发现期 ValidateEndpoint：scheme 白名单（https，开发态显式放行回环 http）、
//     拒绝 userinfo、端口合法性、IP 字面量按内网/元数据清单拒绝；
//   - 拨号期 dialControl：对**解析后的 IP** 复校（DNS rebinding / 重定向之后仍生效），
//     与 urlguard 同一拒绝清单，并补 NAT64 内嵌 IPv4 的解包。
//
// 重定向一律不跟随（CheckRedirect ⇒ ErrUseLastResponse）：IdP 端点不需要 302，
// 而跟随会把一次受校验的请求变成一次未受校验的请求。

// EnvAllowInsecureHTTP 开发态开关：允许 http://回环 的 IdP 端点
// （本地 Keycloak / httptest）。生产必须保持未设置。
const EnvAllowInsecureHTTP = "SSO_ALLOW_INSECURE_HTTP"

// InsecureHTTPAllowed 读取开发态开关（每次读 env，便于测试注入）。
func InsecureHTTPAllowed() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(EnvAllowInsecureHTTP))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// ValidateEndpoint 校验一个 IdP 端点（issuer / discovery 里的各 endpoint / 显式端点）。
//
// allowInsecure=true 时只额外放行回环 http（本地联调），私网/链路本地/元数据地址
// 在任何档位下都拒绝。主机名（非 IP 字面量）的解析结果在拨号期由 dialControl 复校。
func ValidateEndpoint(raw string, allowInsecure bool) error {
	v := strings.TrimSpace(raw)
	if v == "" {
		return fmt.Errorf("sso: 端点地址为空")
	}
	u, err := url.Parse(v)
	if err != nil {
		return fmt.Errorf("sso: 端点 %q 解析失败: %w", v, err)
	}
	if u.User != nil {
		return fmt.Errorf("sso: 端点 %q 不允许携带 userinfo", v)
	}
	if u.Host == "" {
		return fmt.Errorf("sso: 端点 %q 缺 host", v)
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !allowInsecure || !isLoopbackHost(u.Hostname()) {
			return fmt.Errorf("sso: 端点 %q 必须是 https（仅开发态允许回环 http）", v)
		}
	default:
		return fmt.Errorf("sso: 端点 %q 必须是 https（实际 scheme=%q）", v, u.Scheme)
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("sso: 端点 %q 端口非法: %q", v, p)
		}
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("sso: 端点 %q 缺 host", v)
	}
	if ip := net.ParseIP(host); ip != nil {
		return checkIPAllowed(ip, allowInsecure)
	}
	if isLoopbackHost(host) && !allowInsecure {
		return fmt.Errorf("sso: 端点 %q 指向回环主机，已拒绝", v)
	}
	return nil
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	return h == "localhost" || h == "localhost." || strings.HasSuffix(h, ".localhost") ||
		h == "127.0.0.1" || h == "::1"
}

// checkIPAllowed 对单个 IP 执行拒绝清单（urlguard + NAT64 解包）。
func checkIPAllowed(ip net.IP, allowInsecure bool) error {
	if ip == nil {
		return fmt.Errorf("sso: 无效 IP")
	}
	if allowInsecure && ip.IsLoopback() {
		return nil
	}
	if err := urlguard.CheckIP(ip); err != nil {
		return fmt.Errorf("sso: %w", err)
	}
	if v4, ok := nat64EmbeddedIPv4(ip); ok {
		if err := urlguard.CheckIP(v4); err != nil {
			return fmt.Errorf("sso: NAT64 内嵌地址被拒: %w", err)
		}
	}
	return nil
}

var nat64Prefix = net.ParseIP("64:ff9b::")

func nat64EmbeddedIPv4(ip net.IP) (net.IP, bool) {
	p := ip.To16()
	if p == nil || p.To4() != nil {
		return nil, false
	}
	pre := nat64Prefix.To16()
	if !bytes.Equal(p[:12], pre[:12]) {
		return nil, false
	}
	return net.IPv4(p[12], p[13], p[14], p[15]), true
}

// dialControl 适配 net.Dialer.Control：对拨号目标（已解析 IP:port）复校。
func dialControl(allowInsecure bool) func(network, address string, c syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return fmt.Errorf("sso: 拨号地址非法 %q: %w", address, err)
		}
		ip := net.ParseIP(host)
		if ip == nil {
			return fmt.Errorf("sso: 拨号目标不是 IP: %q", host)
		}
		return checkIPAllowed(ip, allowInsecure)
	}
}

// newGuardedHTTPClient 构造只用于 IdP 通信的客户端：每阶段超时、拨号期 IP 复校、
// 不跟随重定向。刻意不读 HTTP(S)_PROXY：经代理跳板会让拨号期复校只看到代理地址。
func newGuardedHTTPClient(timeout time.Duration, allowInsecure bool) *http.Client {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	base, _ := http.DefaultTransport.(*http.Transport)
	var tr *http.Transport
	if base != nil {
		tr = base.Clone()
	} else {
		tr = &http.Transport{}
	}
	tr.Proxy = nil
	tr.DialContext = (&net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   dialControl(allowInsecure),
	}).DialContext
	tr.TLSHandshakeTimeout = 10 * time.Second
	tr.ResponseHeaderTimeout = timeout
	tr.ExpectContinueTimeout = time.Second
	tr.MaxIdleConns = 20
	tr.MaxIdleConnsPerHost = 4
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}
