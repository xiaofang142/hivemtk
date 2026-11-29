package kbconnector

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"hivemtk-user/internal/pkg/urlguard"
)

// webhttpProvider 通用 HTTP 清单连接器：任何能提供一个 JSON 清单端点的
// 知识库系统都能接入（自建 wiki 导出、对象存储索引、n8n/dify 导出桥等）。
//
// 配置：{"manifest_url":"https://.../manifest.json","headers":{"Authorization":"Bearer x"}}
// 清单格式：{"docs":[{"title":"...","url":"https://.../a.pdf","key":"可选稳定键"}]}
// 也接受顶层数组。url 必须 http(s)，文件类型需在本地导入白名单内（pdf/docx/doc/txt/md）。
//
// 出站防线（F-S116-01）：manifest_url 与 docs[].url 都是租户配置里的不可信输入，
// 拉取与 knowledge_service_import.go 的 URL 导入同一套三层口径：
//  1. 请求前 urlguard.ValidatePublicHTTPURL：scheme 仅 http/https，DNS 解析后逐 IP
//     拒绝环回/私网/链路本地/CGNAT/云元数据地址；
//  2. 重定向只允许同 host（含端口）且最多 maxWebhttpRedirects 跳，逐跳复校；
//  3. 拨号期 GuardedTransport 的 Control 回调复校（防 DNS rebinding），且不设 Proxy；
//  4. 响应体有大小上限（超限报错），文档下载拒绝 HTML 页面与白名单外类型。
type webhttpProvider struct{}

const (
	maxWebhttpRedirects     = 3
	maxWebhttpManifestBytes = 8 << 20  // 清单体上限
	maxWebhttpDocBytes      = 64 << 20 // 单个文档上限（与导入管线一致）
)

// 测试接缝：httptest 监听 127.0.0.1，而 urlguard 按设计拒绝环回地址，单测必须能
// 替换校验器/传输。生产路径固定使用 urlguard 守卫，不读取任何环境变量。
var (
	webhttpValidateURL = urlguard.ValidatePublicHTTPURL
	webhttpTransport   = func() http.RoundTripper { return urlguard.GuardedTransport() }
)

// newWebhttpFetchClient 构造连接器专用客户端：守卫传输 + 同 host 重定向上限。
func newWebhttpFetchClient() *http.Client {
	return &http.Client{
		Timeout:   30 * time.Second,
		Transport: webhttpTransport(),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxWebhttpRedirects {
				return fmt.Errorf("重定向次数过多（上限 %d 次）", maxWebhttpRedirects)
			}
			// 跨 host（含端口）重定向终止；初始 host 已过公网校验，换 host 即换信任边界。
			if len(via) > 0 && !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
				return fmt.Errorf("重定向跨 host 已终止: %s -> %s", via[0].URL.Host, req.URL.Host)
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return fmt.Errorf("重定向到非 http(s) 协议: %s", req.URL.Scheme)
			}
			return nil
		},
	}
}

// readCappedBody 读取响应体并在超过上限时报错（不把截断后的半截内容当成成功）。
func readCappedBody(r io.Reader, limit int64, what string) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("%s超过大小上限 %d MB", what, limit>>20)
	}
	return body, nil
}

// checkWebhttpManifestContentType 清单响应的 Content-Type 白名单；空值放行
// （部分静态站不声明类型，正文仍有 JSON 解析与 HTML 识别兜底）。
func checkWebhttpManifestContentType(raw string) error {
	if raw == "" {
		return nil
	}
	mediaType, _, err := mime.ParseMediaType(raw)
	if err != nil {
		return fmt.Errorf("清单 Content-Type 非法: %q", raw)
	}
	if mediaType == "application/json" || mediaType == "application/x-json" ||
		mediaType == "application/octet-stream" || strings.HasPrefix(mediaType, "text/") ||
		strings.HasSuffix(mediaType, "+json") {
		return nil
	}
	return fmt.Errorf("清单 Content-Type 不支持: %s（期望 JSON 清单）", mediaType)
}

// checkWebhttpDocContentType 文档下载的 Content-Type 白名单：只允许本地导入白名单
// （pdf/docx/doc/txt/md）对应的类型；octet-stream 放行给 IngestLocalFile 的扩展名
// 校验兜底，HTML 一律拒绝——内网页面不能被当作文档灌进知识库。
func checkWebhttpDocContentType(raw string) error {
	if raw == "" {
		return nil
	}
	mediaType, _, err := mime.ParseMediaType(raw)
	if err != nil {
		return fmt.Errorf("文档 Content-Type 非法: %q", raw)
	}
	if mediaType == "text/html" || mediaType == "application/xhtml+xml" {
		return fmt.Errorf("文档 URL 返回 HTML 页面（Content-Type: %s），已拒绝入库", mediaType)
	}
	switch mediaType {
	case "application/pdf", "application/x-pdf",
		"application/msword", "application/vnd.ms-word",
		"application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		"application/octet-stream", "binary/octet-stream", "application/zip":
		return nil
	}
	if strings.HasPrefix(mediaType, "text/") {
		return nil
	}
	return fmt.Errorf("文档 Content-Type 不支持: %s", mediaType)
}

type webhttpDoc struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	Key   string `json:"key"`
}

func (webhttpProvider) List(ctx context.Context, cfg map[string]any) ([]ExternalDoc, error) {
	manifestURL := cfgString(cfg, "manifest_url", "url")
	if manifestURL == "" {
		return nil, invalidInput("webhttp 配置缺少 manifest_url")
	}
	if err := webhttpValidateURL(manifestURL); err != nil {
		return nil, invalidInput("manifest_url 未通过出站校验: %v", err)
	}
	client := newWebhttpFetchClient()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return nil, invalidInput("manifest_url 不是合法 URL: %v", err)
	}
	if headers, ok := cfg["headers"].(map[string]any); ok {
		for k, v := range headers {
			if sv, ok := v.(string); ok {
				req.Header.Set(k, sv)
			}
		}
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		// 非 200 只报状态码，不回显上游响应体：body 是远端内容（可能是登录页/
		// CDN 拦截页/任意 HTML），原样拼进错误文案会把它泄漏给 API 调用方；
		// HTML 页的可操作提示由 512 字节前缀识别给出。
		head, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		trimmedStatus := strings.TrimLeft(string(head), " \r\n\t")
		if strings.Contains(strings.ToLower(res.Header.Get("Content-Type")), "text/html") || strings.HasPrefix(trimmedStatus, "<") {
			return nil, invalidInput("清单 HTTP %d（请确认 URL 指向可访问的 JSON 清单，当前返回的是 HTML 页面，检查是否需要登录 Cookie）", res.StatusCode)
		}
		return nil, invalidInput("清单 HTTP %d（请确认 URL 指向可访问的 JSON 清单）", res.StatusCode)
	}
	if res.ContentLength > maxWebhttpManifestBytes {
		return nil, invalidInput("清单响应超过大小上限 %d MB", maxWebhttpManifestBytes>>20)
	}
	raw, readErr := readCappedBody(res.Body, maxWebhttpManifestBytes, "清单响应")
	if readErr != nil {
		return nil, fmt.Errorf("读取清单响应失败: %w", readErr)
	}
	if err := checkWebhttpManifestContentType(res.Header.Get("Content-Type")); err != nil {
		return nil, invalidInput("%v", err)
	}
	// 有些静态站会给 UTF-8 文件加 BOM；json.Unmarshal 不认 BOM，会报
	// "invalid character 'ï'"，同样属于可修复的配置问题，这里先剥掉。
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	// 很多「清单 URL」实际指向普通网页/登录页：HTTP 200 但返回 HTML。
	// 直接 JSON 解析会得到 "invalid character '<'"，对用户毫无指向性；
	// 这里先按 Content-Type/首个非空白字节识别，给出可操作的提示。
	ct := strings.ToLower(res.Header.Get("Content-Type"))
	trimmed := strings.TrimLeft(string(raw), " \r\n\t")
	if strings.Contains(ct, "text/html") || strings.HasPrefix(trimmed, "<") {
		return nil, invalidInput("清单 URL 返回的是 HTML 网页而不是 JSON 清单（请填写 .json 清单地址，或检查是否需要登录 Cookie）")
	}

	var docs []webhttpDoc
	if err := json.Unmarshal(raw, &struct {
		Docs *[]webhttpDoc `json:"docs"`
	}{Docs: &docs}); err != nil {
		if err2 := json.Unmarshal(raw, &docs); err2 != nil {
			return nil, invalidInput("清单不是 {docs:[...]} 或 [...] 格式: %v", err)
		}
	}

	out := []ExternalDoc{}
	for _, d := range docs {
		if strings.TrimSpace(d.URL) == "" {
			continue
		}
		docURL, title := d.URL, d.Title
		key := d.Key
		if key == "" {
			key = docURL
		}
		if title == "" {
			title = docURL
		}
		out = append(out, ExternalDoc{
			DocKey: key,
			Title:  title,
			Fetch: func(ctx context.Context) ([]byte, error) {
				// 文档 URL 同样来自租户清单，按需（真正下载时）再过一遍出站校验；
				// 单个坏文档只让该条 failed，不阻塞整次同步。
				if err := webhttpValidateURL(docURL); err != nil {
					return nil, fmt.Errorf("文档 URL 未通过出站校验: %w", err)
				}
				dl, err := http.NewRequestWithContext(ctx, http.MethodGet, docURL, nil)
				if err != nil {
					return nil, err
				}
				dr, err := client.Do(dl)
				if err != nil {
					return nil, err
				}
				defer func() { _ = dr.Body.Close() }()
				if dr.StatusCode != http.StatusOK {
					return nil, fmt.Errorf("下载 HTTP %d", dr.StatusCode)
				}
				if err := checkWebhttpDocContentType(dr.Header.Get("Content-Type")); err != nil {
					return nil, err
				}
				if dr.ContentLength > maxWebhttpDocBytes {
					return nil, fmt.Errorf("文档超过大小上限 %d MB", maxWebhttpDocBytes>>20)
				}
				return readCappedBody(dr.Body, maxWebhttpDocBytes, "文档")
			},
		})
	}
	return out, nil
}

func init() { RegisterProvider("webhttp", webhttpProvider{}) }
