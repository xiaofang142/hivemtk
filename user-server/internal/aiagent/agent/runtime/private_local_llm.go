package agent_runtime

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

var ErrPrivateLocalLLMDestination = errors.New("local inference requires a private destination")

var privateLocalLLMTransport = &http.Transport{
	DialContext:           dialPrivateLocalLLM,
	ResponseHeaderTimeout: 50 * time.Second,
	IdleConnTimeout:       30 * time.Second,
}

func NewPrivateLocalLLMClient(config LocalLLMConfig) (*LocalLLMClient, error) {
	endpoint, err := url.Parse(strings.TrimSpace(config.BaseURL))
	if err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" || !isPrivateLocalLLMHost(endpoint.Hostname()) {
		return nil, ErrPrivateLocalLLMDestination
	}
	config.BaseURL = endpoint.String()
	client := NewLocalLLMClient(config)
	client.httpCli.Transport = privateLocalLLMTransport
	client.httpCli.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client.maxResponseBytes = 256 << 10
	client.maxOutputTokens = 1536
	return client, nil
}

func isPrivateLocalLLMHost(host string) bool {
	switch strings.ToLower(host) {
	case "localhost", "mtk-llm":
		return true
	}
	address, err := netip.ParseAddr(host)
	return err == nil && isPrivateLocalLLMAddress(address)
}

func isPrivateLocalLLMAddress(address netip.Addr) bool {
	address = address.Unmap()
	return address.IsLoopback() || address.IsPrivate()
}

func dialPrivateLocalLLM(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || !isPrivateLocalLLMHost(host) {
		return nil, ErrPrivateLocalLLMDestination
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	dialer := net.Dialer{Timeout: 5 * time.Second}
	lastError := ErrPrivateLocalLLMDestination
	for _, resolvedAddress := range addresses {
		if !isPrivateLocalLLMAddress(resolvedAddress) {
			continue
		}
		connection, err := dialer.DialContext(ctx, network, net.JoinHostPort(resolvedAddress.String(), port))
		if err == nil {
			return connection, nil
		}
		lastError = err
	}
	return nil, lastError
}
