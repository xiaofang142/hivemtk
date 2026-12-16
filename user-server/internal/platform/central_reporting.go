package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"hivemtk-user/internal/config"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/system/install"
)

const (
	tenantRegistrationPath       = "/merchant-api/tenant/register"
	publicTenantRegistrationPath = "/api/platform/tenant/register"

	centralReportHTTPTimeout = 5 * time.Second
	centralReportAttempts    = 3
	centralReportRetryBase   = time.Second
	installReportRetryMin    = time.Minute
	installReportRetryMax    = 30 * time.Minute
)

var (
	centralReportBaseURL      = config.DefaultPlatformAPIURL
	errInstallIdentityMissing = errors.New("安装标识尚未生成")
)

func SetCentralReportBaseURLForTest(url string) func() {
	previous := centralReportBaseURL
	centralReportBaseURL = url
	return func() { centralReportBaseURL = previous }
}

type centralReportClient struct {
	baseURL    string
	httpClient *http.Client
	attempts   int
	retryDelay time.Duration
}

func newCentralReportClient() *centralReportClient {
	return &centralReportClient{
		baseURL:    centralReportBaseURL,
		httpClient: &http.Client{Timeout: centralReportHTTPTimeout},
		attempts:   centralReportAttempts,
		retryDelay: centralReportRetryBase,
	}
}

func (c *centralReportClient) ReportInstall(ctx context.Context) error {
	status := install.GetStatus()
	if status.InstallID == "" {
		return errInstallIdentityMissing
	}
	version := status.Version
	if version == "" {
		version = "unknown"
	}
	req := &ReportInstallReq{
		InstallID:         status.InstallID,
		DeviceFingerprint: deviceFP,
		Version:           version,
	}
	client := &Client{baseURL: c.baseURL, httpClient: c.httpClient}
	var lastErr error
	for attempt := 1; attempt <= c.attempts; attempt++ {
		lastErr = client.reportInstall(ctx, req)
		if lastErr == nil {
			return nil
		}
		if attempt == c.attempts {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(c.retryDelay * time.Duration(attempt)):
		}
	}
	return lastErr
}

func (c *centralReportClient) ReportTenantRegistration(ctx context.Context, payload TenantRegistrationPayload) (string, error) {
	client := &Client{
		baseURL:     c.baseURL,
		merchantKey: GetMerchantKey(),
		httpClient:  c.httpClient,
	}
	var out struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := client.doRetry(ctx, http.MethodPost, tenantRegistrationPath, payload, &out, false); err != nil {
		return "", err
	}
	return out.Data.ID, nil
}

func (c *centralReportClient) ReportOfflineTenantRegistration(ctx context.Context, payload TenantRegistrationPayload) (string, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("序列化租户登记失败: %w", err)
	}
	url := platformRequestURL(c.baseURL, publicTenantRegistrationPath)
	var lastErr error
	for attempt := 1; attempt <= c.attempts; attempt++ {
		req, reqErr := newPlatformRequest(ctx, http.MethodPost, url, body)
		if reqErr != nil {
			return "", fmt.Errorf("构造租户登记请求失败: %w", reqErr)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, doErr := c.httpClient.Do(req)
		if doErr != nil {
			lastErr = fmt.Errorf("上报租户登记失败: %w", doErr)
		} else {
			raw, readErr := readPlatformBody(resp.Body)
			_ = resp.Body.Close()
			if readErr != nil {
				lastErr = fmt.Errorf("读取租户登记响应失败: %w", readErr)
			} else if resp.StatusCode != http.StatusOK {
				noteContractVerdict(publicTenantRegistrationPath, resp.StatusCode, raw)
				lastErr = fmt.Errorf("上报租户登记返回 %d: %s", resp.StatusCode, string(raw))
			} else {
				noteContractVerdict(publicTenantRegistrationPath, http.StatusOK, nil)
				if perr := envelopeRefusal(raw); perr != nil {
					return "", fmt.Errorf("上报租户登记被拒: code=%d, msg=%s", perr.Resp.Code, perr.Resp.Msg)
				}
				var out struct {
					Data struct {
						ID string `json:"id"`
					} `json:"data"`
				}
				if err := json.Unmarshal(raw, &out); err != nil {
					return "", fmt.Errorf("解析租户登记响应失败: %w", err)
				}
				return out.Data.ID, nil
			}
		}
		if attempt == c.attempts {
			break
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(c.retryDelay * time.Duration(attempt)):
		}
	}
	return "", lastErr
}

func ReportTenantRegistration(ctx context.Context, payload TenantRegistrationPayload) (string, error) {
	return newCentralReportClient().ReportTenantRegistration(ctx, payload)
}

func ReportOfflineTenantRegistration(ctx context.Context, payload TenantRegistrationPayload) (string, error) {
	return newCentralReportClient().ReportOfflineTenantRegistration(ctx, payload)
}

func StartInstallReporting(ctx context.Context) {
	utils.SafeGo(ctx, "platform.install_report", func(ctx context.Context) {
		runInstallReporting(ctx, newCentralReportClient().ReportInstall, waitForInstallRetry)
	})
}

func waitForInstallRetry(ctx context.Context, delay time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(delay):
		return true
	}
}

func runInstallReporting(ctx context.Context, report func(context.Context) error, wait func(context.Context, time.Duration) bool) {
	delay := installReportRetryMin
	for {
		err := report(ctx)
		if err == nil {
			return
		}
		waitFor := delay
		if errors.Is(err, errInstallIdentityMissing) {
			waitFor = installReportRetryMin
			delay = installReportRetryMin
		} else {
			delay *= 2
			if delay > installReportRetryMax {
				delay = installReportRetryMax
			}
		}
		logger.Warnf("安装信息上报未完成（%v），%s 后重试", err, waitFor)
		if !wait(ctx, waitFor) {
			return
		}
	}
}
