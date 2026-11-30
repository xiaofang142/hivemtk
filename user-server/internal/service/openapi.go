// 独立部署版本：单租户，无 merchant_id
package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	knowledgemodel "hivemtk-user/internal/aiagent/knowledge/model"
	knowledgerepo "hivemtk-user/internal/aiagent/knowledge/repository"
	knowledgesvc "hivemtk-user/internal/aiagent/knowledge/service"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/urlguard"
	"hivemtk-user/internal/secrets"
	"io"
	"net/http"
	"strings"
	"text/template"
	"time"

	"gorm.io/gorm"
)

// openAPISourceRepo OpenAPI 数据源仓储的最小读写入口。
// 收口成接口仅为可注入 fake 做归属判据测试；生产装配仍由 NewOpenAPIService
// 使用 knowledgerepo.KnowledgeOpenAPIRepository 具体实现，方法集合保持一一对应。
type openAPISourceRepo interface {
	Create(ctx context.Context, src *model.KnowledgeOpenAPISource) error
	List(ctx context.Context, productID string) ([]model.KnowledgeOpenAPISource, error)
	ListEnabled(ctx context.Context) ([]model.KnowledgeOpenAPISource, error)
	GetByID(ctx context.Context, id uint64) (*model.KnowledgeOpenAPISource, error)
	GetByProductAndID(ctx context.Context, productID string, id int64) (*model.KnowledgeOpenAPISource, error)
	Update(ctx context.Context, src *model.KnowledgeOpenAPISource) error
	Delete(ctx context.Context, id uint64) error
	UpdateSyncStatus(ctx context.Context, id uint64, status, errMsg string, totalSynced int64) error
}

// OpenAPIService 知识库 OpenAPI 数据源同步服务
type OpenAPIService struct {
	srcRepo   openAPISourceRepo
	docRepo   *knowledgerepo.KnowledgeDocumentRepository
	kbService *knowledgesvc.KnowledgeService
	client    *http.Client
}

// maxOpenAPIResponseBytes 上游响应体读取上限（5MB）。
// 防止数据源返回超大响应把进程内存打满——与 body_size 截断口径一致。
const maxOpenAPIResponseBytes int64 = 5 << 20

// newGuardedOpenAPIClient 构造出站客户端（F-S066-01）：
//   - Transport 走 urlguard.GuardedTransport：拨号期 Control 复校 IP，DNS rebinding
//     与重定向之后的地址同样被拒；
//   - 不设 Proxy：出站目标必须是被校验过的 endpoint 本身；
//   - CheckRedirect=ErrUseLastResponse：重定向不跟随（避免 302 到内网绕过校验），
//     由调用方把 3xx 当失败处理。
func newGuardedOpenAPIClient() *http.Client {
	return &http.Client{
		Timeout:   60 * time.Second,
		Transport: urlguard.GuardedTransport(),
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// NewOpenAPIService 创建 OpenAPI 服务
func NewOpenAPIService() *OpenAPIService {
	return &OpenAPIService{
		srcRepo:   knowledgerepo.NewKnowledgeOpenAPIRepositoryDefault(),
		docRepo:   knowledgerepo.NewKnowledgeDocumentRepositoryDefault(),
		kbService: knowledgesvc.NewKnowledgeService(),
		client:    newGuardedOpenAPIClient(),
	}
}

// validateSourceEndpoint 配置期/请求前校验：scheme 限 http/https + 解析期公网校验。
func validateSourceEndpoint(endpoint string) error {
	if !strings.HasPrefix(endpoint, "http://") && !strings.HasPrefix(endpoint, "https://") {
		return errors.New("数据源端点必须以 http:// 或 https:// 开头")
	}
	return urlguard.ValidatePublicHTTPURL(endpoint)
}

// readCappedBody 读取响应体并截断到 maxOpenAPIResponseBytes；第二个返回值表示是否截断。
func readCappedBody(body io.Reader) ([]byte, bool, error) {
	b, err := io.ReadAll(io.LimitReader(body, maxOpenAPIResponseBytes+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(b)) > maxOpenAPIResponseBytes {
		return b[:maxOpenAPIResponseBytes], true, nil
	}
	return b, false, nil
}

// CreateSource 创建 OpenAPI 数据源
func (s *OpenAPIService) CreateSource(ctx context.Context, src *model.KnowledgeOpenAPISource) error {
	if src.Name == "" {
		return errors.New("数据源名称不能为空")
	}
	if src.Endpoint == "" {
		return errors.New("数据源端点不能为空")
	}
	if err := validateSourceEndpoint(src.Endpoint); err != nil {
		return err
	}
	if src.ProductID == "" {
		return errors.New("product_id 不能为空")
	}
	// F-S066-03：认证材料 AES-GCM 加密落库；响应侧由 MaskAuthConfig 收口。
	if err := s.encryptAuthConfig(ctx, src); err != nil {
		return fmt.Errorf("加密认证配置失败: %w", err)
	}
	return s.srcRepo.Create(ctx, src)
}

// ListSources 列出数据源
func (s *OpenAPIService) ListSources(ctx context.Context, productID string) ([]model.KnowledgeOpenAPISource, error) {
	return s.srcRepo.List(ctx, productID)
}

// GetSource 获取数据源
func (s *OpenAPIService) GetSource(ctx context.Context, productID string, id int64) (*model.KnowledgeOpenAPISource, error) {
	return s.srcRepo.GetByProductAndID(ctx, productID, id)
}

// OpenAPISourcePatch 数据源部分更新补丁。
//
// 指针字段的三态语义：nil=请求未携带（保留库中值）；非 nil（含空串）=显式赋值
// （空串即清空）。这是从「非零值合并」升级来的——上一版用 non-empty 判定，
// 虽然治好了「未携带字段被清零」的数据丢失，却让"把 schedule/request_template
// 清空"变成静默无效（用户点保存、界面回显还是旧值）。2026-11-02 二次审核实测。

// UpdateSource 更新数据源（部分更新：只有补丁里出现的字段才会被写）。
func (s *OpenAPIService) UpdateSource(ctx context.Context, id uint64, patch model.OpenAPISourcePatch) (*model.KnowledgeOpenAPISource, error) {
	if id == 0 {
		return nil, errors.New("数据源 ID 不能为空")
	}
	// 先确认存在，避免 repo.Save 对不存在的 id 变成 INSERT（upsert 语义错误）
	existing, err := s.srcRepo.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("数据源不存在: id=%d", id)
		}
		return nil, err
	}
	// F-S093-01：显式声明产品时，必须先确认这条数据源确实属于该产品再写。
	// 此前只按 id 取行、patch 又不含产品归属，同租户任意用户可把别的产品的数据源
	// 端点/凭据改向自己控制的地址（写口已收 admin 档，仍缺服务端产品绑定）。
	// nil=请求未携带（兼容存量调用方），非 nil=必须严格相等，绝不靠空串放行。
	if patch.ProductID != nil && *patch.ProductID != existing.ProductID {
		return nil, fmt.Errorf("数据源不属于指定产品，拒绝更新")
	}
	// 以库中行为底版，只覆盖补丁里出现的字段（patch 见 model.OpenAPISourcePatch）。
	// 为什么必须：repo.Update 走 GORM 的 Save —— Save 写**全部字段含零值**，
	// 而 controller 拿到的是请求体绑定的零值 model；直接 Save 会把未传字段清零
	// （2026-10-31 实测：只传 name 的 PUT 把 product_id/type/endpoint/method/
	// auth_type 全抹掉，enabled 被禁）。tenant_id 同样必须保留：SaaS 下
	// fail-closed 拒改租户，独立部署则被静默改写（本仓这一族缺陷的通用形状）。
	src := *existing
	if patch.Name != nil {
		src.Name = *patch.Name
	}
	if patch.Endpoint != nil {
		// 端点是否可用在真正发请求时（TestConnection/SyncSource）再校验：
		// 更新接口只保存配置，历史数据源可能指向暂时不可解析的域名。
		src.Endpoint = *patch.Endpoint
	}
	if patch.Method != nil {
		src.Method = *patch.Method
	}
	if patch.AuthType != nil {
		src.AuthType = *patch.AuthType
	}
	if patch.AuthConfig != nil {
		src.AuthConfig = mergeMaskedAuthConfig(existing.AuthConfig, *patch.AuthConfig)
	}
	if patch.RequestTemplate != nil {
		src.RequestTemplate = *patch.RequestTemplate
	}
	if patch.ResponsePath != nil {
		src.ResponsePath = *patch.ResponsePath
	}
	if patch.FieldMapping != nil {
		src.FieldMapping = *patch.FieldMapping
	}
	if patch.Schedule != nil {
		src.Schedule = *patch.Schedule
	}
	if patch.Enabled != nil {
		src.Enabled = *patch.Enabled
	}
	// 运行时字段恒以库中值为准（补丁不提供，也不许被客户端改写）：
	// last_sync_at / last_status / last_error / total_synced 已随 existing 带入。
	if err := s.encryptAuthConfig(ctx, &src); err != nil {
		return nil, fmt.Errorf("加密认证配置失败: %w", err)
	}
	if err := s.srcRepo.Update(ctx, &src); err != nil {
		return nil, err
	}
	return &src, nil
}

// DeleteSource 删除数据源
//
// D-28：先按 (productID, id) 确认归属再删——此前直接按 id 删除，
// 既丢掉了产品隔离（能删掉同租户其它产品的数据源），
// 又让「不存在/已删」落到 EnsureAffected 的 gorm.ErrRecordNotFound，
// 被控制器统一兜底成 500「操作失败，请稍后重试」，调用方无法判断是删掉了还是本来就没有。
func (s *OpenAPIService) DeleteSource(ctx context.Context, productID string, id int64) error {
	if _, err := s.srcRepo.GetByProductAndID(ctx, productID, id); err != nil {
		return err
	}
	return s.srcRepo.Delete(ctx, uint64(id))
}

// ToggleEnabled 启用/禁用
func (s *OpenAPIService) ToggleEnabled(ctx context.Context, productID string, id int64, enabled bool) error {
	src, err := s.srcRepo.GetByProductAndID(ctx, productID, id)
	if err != nil {
		return err
	}
	if enabled {
		src.Enabled = 1
	} else {
		src.Enabled = 0
	}
	// 历史明文行顺路升级为密文。
	if err := s.encryptAuthConfig(ctx, src); err != nil {
		return err
	}
	return s.srcRepo.Update(ctx, src)
}

// SyncResult 同步结果
type SyncResult struct {
	SourceID    uint64 `json:"source_id"`
	TotalItems  int    `json:"total_items"`
	ImportedNum int    `json:"imported_num"`
	SkippedNum  int    `json:"skipped_num"`
	FailedNum   int    `json:"failed_num"`
	DurationMs  int64  `json:"duration_ms"`
	Status      string `json:"status"`
	ErrorMsg    string `json:"error_msg"`
}

// SyncSource 同步指定数据源(全量或增量)
func (s *OpenAPIService) SyncSource(ctx context.Context, productID string, sourceID int64) (*SyncResult, error) {
	start := time.Now()
	src, err := s.srcRepo.GetByProductAndID(ctx, productID, sourceID)
	if err != nil {
		return nil, fmt.Errorf("数据源不存在: %w", err)
	}

	result := &SyncResult{
		SourceID: uint64(sourceID),
	}

	// 运行期复校：库里的 endpoint 可能来自旧版本未校验的写入。
	if err := validateSourceEndpoint(src.Endpoint); err != nil {
		s.recordSyncError(ctx, src, fmt.Sprintf("请求失败: 端点校验未通过: %v", err), result, start)
		return result, fmt.Errorf("请求失败: 端点校验未通过: %w", err)
	}

	body, headers, err := s.buildRequest(ctx, src)
	if err != nil {
		s.recordSyncError(ctx, src, err.Error(), result, start)
		return result, err
	}

	req, err := http.NewRequestWithContext(ctx, src.Method, src.Endpoint, bytes.NewReader(body))
	if err != nil {
		s.recordSyncError(ctx, src, fmt.Sprintf("构建请求失败: %v", err), result, start)
		return result, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if src.Method == "POST" || src.Method == "PUT" {
		if req.Header.Get("Content-Type") == "" {
			req.Header.Set("Content-Type", "application/json")
		}
	}

	resp, err := s.client.Do(req)
	if err != nil {
		s.recordSyncError(ctx, src, fmt.Sprintf("请求失败: %v", err), result, start)
		return result, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 {
		// 上游错误正文不落库、不回显：只记状态码，避免把内部响应内容带出边界。
		s.recordSyncError(ctx, src, fmt.Sprintf("HTTP %d", resp.StatusCode), result, start)
		return result, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" && !strings.Contains(strings.ToLower(ct), "json") {
		err = fmt.Errorf("响应 Content-Type 非 JSON: %s", ct)
		s.recordSyncError(ctx, src, err.Error(), result, start)
		return result, err
	}

	rawBody, truncated, err := readCappedBody(resp.Body)
	if err != nil {
		s.recordSyncError(ctx, src, fmt.Sprintf("读取响应失败: %v", err), result, start)
		return result, err
	}
	if truncated {
		err = fmt.Errorf("响应超过大小上限 %d 字节", maxOpenAPIResponseBytes)
		s.recordSyncError(ctx, src, err.Error(), result, start)
		return result, err
	}
	items, err := s.extractItems(ctx, rawBody, src.ResponsePath)
	if err != nil {
		s.recordSyncError(ctx, src, fmt.Sprintf("解析响应失败: %v", err), result, start)
		return result, err
	}
	result.TotalItems = len(items)

	mapping := parseFieldMapping(src.FieldMapping)
	for _, item := range items {
		title, content, ref := mapFields(item, mapping)
		if strings.TrimSpace(content) == "" {
			result.SkippedNum++
			continue
		}
		importReq := &knowledgesvc.ImportRequest{

			ProductID:  productID,
			SourceType: model.SourceTypeOpenAPI,
			Title:      title,
			Content:    content,
			SourceRef:  ref,
			Operator:   "system:openapi",
		}
		_, err := s.kbService.Import(ctx, importReq)
		if err != nil {
			result.FailedNum++
			continue
		}
		result.ImportedNum++
	}

	result.Status = "success"
	result.DurationMs = time.Since(start).Milliseconds()
	_ = s.srcRepo.UpdateSyncStatus(ctx, uint64(sourceID), "success", "", int64(result.ImportedNum))
	return result, nil
}

// SyncAllEnabled 同步所有启用的数据源(调度器调用)
func (s *OpenAPIService) SyncAllEnabled(ctx context.Context) ([]SyncResult, error) {
	sources, err := s.srcRepo.ListEnabled(ctx)
	if err != nil {
		return nil, err
	}
	results := make([]SyncResult, 0, len(sources))
	for _, src := range sources {
		_, err := s.SyncSource(ctx, src.ProductID, int64(src.ID))
		result := SyncResult{SourceID: src.ID}
		if err != nil {
			result.Status = "failed"
			result.ErrorMsg = err.Error()
		}
		results = append(results, result)
	}
	return results, nil
}

// TestConnection 测试数据源连接
//
// F-S066-01：任何调用方都不能借这个接口让服务端抓取任意 URL 并回读响应。
// 端点先过 urlguard（scheme + 解析期公网校验），请求走 GuardedTransport（拨号期
// 复校 + 不跟随重定向），响应体只回大小/状态码/延迟，绝不回显正文；失败原因也
// 只给可执行的方向，不回传上游错误原文。
func (s *OpenAPIService) TestConnection(ctx context.Context, src *model.KnowledgeOpenAPISource) (map[string]any, error) {
	if err := validateSourceEndpoint(src.Endpoint); err != nil {
		return map[string]any{"success": false, "error": "端点不合法或指向内网/保留地址"}, nil
	}
	body, headers, err := s.buildRequest(ctx, src)
	if err != nil {
		return map[string]any{"success": false, "error": "请求构建失败，请检查认证配置与请求模板"}, nil
	}
	req, err := http.NewRequestWithContext(ctx, src.Method, src.Endpoint, bytes.NewReader(body))
	if err != nil {
		return map[string]any{"success": false, "error": "请求构建失败，请检查端点与请求方法"}, nil
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	start := time.Now()
	resp, err := s.client.Do(req)
	if err != nil {
		return map[string]any{
			"success":    false,
			"error":      "连接失败，请检查端点是否可达",
			"latency_ms": time.Since(start).Milliseconds(),
		}, nil
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, truncated, readErr := readCappedBody(resp.Body)
	result := map[string]any{
		"success":      resp.StatusCode >= 200 && resp.StatusCode < 300 && !truncated && readErr == nil,
		"status_code":  resp.StatusCode,
		"latency_ms":   time.Since(start).Milliseconds(),
		"body_size":    len(respBody),
		"content_type": resp.Header.Get("Content-Type"),
	}
	if truncated {
		result["truncated"] = true
	}
	return result, nil
}

func (s *OpenAPIService) buildRequest(ctx context.Context, src *model.KnowledgeOpenAPISource) ([]byte, map[string]string, error) {
	headers := make(map[string]string)

	authConfig := parseJSONField(decryptAuthConfig(src.AuthConfig))
	switch src.AuthType {
	case "bearer":
		if token, ok := authConfig["token"].(string); ok && token != "" {
			headers["Authorization"] = "Bearer " + token
		}
	case "api_key":
		if key, ok := authConfig["key"].(string); ok && key != "" {
			headerName, _ := authConfig["header"].(string)
			if headerName == "" {
				headerName = "X-API-Key"
			}
			headers[headerName] = key
		}
	case "hmac":
		if secret, ok := authConfig["secret"].(string); ok && secret != "" {
			timestamp := fmt.Sprintf("%d", time.Now().Unix())
			mac := hmac.New(sha256.New, []byte(secret))
			mac.Write([]byte(timestamp))
			sig := hex.EncodeToString(mac.Sum(nil))
			headers["X-Timestamp"] = timestamp
			headers["X-Signature"] = sig
		}
	case "basic":
		if username, ok := authConfig["username"].(string); ok {
			if password, ok2 := authConfig["password"].(string); ok2 {
				headers["Authorization"] = "Basic " + basicAuth(username, password)
			}
		}
	}

	var body []byte
	if src.RequestTemplate != "" {
		tmpl, err := template.New("req").Parse(src.RequestTemplate)
		if err != nil {
			return nil, nil, fmt.Errorf("请求模板解析失败: %w", err)
		}
		var buf bytes.Buffer
		ctx := map[string]any{
			"now":          time.Now().Unix(),
			"timestamp":    time.Now().Format(time.RFC3339),
			"date":         time.Now().Format("2006-01-02"),
			"last_sync_at": formatLastSync(src.LastSyncAt),
		}
		if err := tmpl.Execute(&buf, ctx); err != nil {
			return nil, nil, fmt.Errorf("请求模板渲染失败: %w", err)
		}
		body = buf.Bytes()
	}
	return body, headers, nil
}

func (s *OpenAPIService) extractItems(ctx context.Context, rawBody []byte, responsePath string) ([]map[string]any, error) {
	var root any
	if err := json.Unmarshal(rawBody, &root); err != nil {
		return nil, fmt.Errorf("JSON 解析失败: %w", err)
	}

	if responsePath != "" {
		node, err := navigateJSONPath(root, responsePath)
		if err != nil {
			return nil, err
		}
		root = node
	}

	arr, ok := root.([]any)
	if !ok {
		if obj, ok2 := root.(map[string]any); ok2 {
			return []map[string]any{obj}, nil
		}
		return nil, errors.New("响应数据格式不正确,期望数组或对象")
	}

	items := make([]map[string]any, 0, len(arr))
	for _, v := range arr {
		if obj, ok := v.(map[string]any); ok {
			items = append(items, obj)
		}
	}
	return items, nil
}

func mapFields(item map[string]any, mapping map[string]string) (title, content, ref string) {
	get := func(field string) string {
		if mp, ok := mapping[field]; ok && mp != "" {
			return getNestedString(item, mp)
		}
		switch field {
		case "title":
			return getNestedString(item, "title", "name", "subject")
		case "content":
			return getNestedString(item, "content", "body", "text", "description")
		case "ref":
			return getNestedString(item, "id", "url", "ref")
		}
		return ""
	}
	return get("title"), get("content"), get("ref")
}

func (s *OpenAPIService) recordSyncError(ctx context.Context, src *model.KnowledgeOpenAPISource, errMsg string, result *SyncResult, start time.Time) {
	result.Status = "failed"
	result.ErrorMsg = errMsg
	result.DurationMs = time.Since(start).Milliseconds()
	_ = s.srcRepo.UpdateSyncStatus(ctx, src.ID, "failed", errMsg, 0)
}

// encryptAuthConfig 把 auth_config 中的敏感字段（token/key/secret/password）加密为
// `enc:v1:...`，已是密文或掩码的值跳过（F-S066-03）。
//
// MASTER_KEY 缺失时 secrets.Ready() 为 false：与导入凭证同口径降级为明文（启动期
// 已有 WARN），不阻断保存；生产装配层已按 config 决定是否 fail-fast。
func (s *OpenAPIService) encryptAuthConfig(_ context.Context, src *model.KnowledgeOpenAPISource) error {
	if src.AuthConfig == "" || !secrets.Ready() {
		return nil
	}
	cfg := parseJSONField(src.AuthConfig)
	changed := false
	for _, k := range knowledgemodel.SensitiveAuthConfigKeys() {
		v, ok := cfg[k].(string)
		if !ok || v == "" || secrets.IsCiphertextFormat(v) || knowledgemodel.IsMaskedSecret(v) {
			continue
		}
		enc, err := secrets.EncryptString(v)
		if err != nil {
			return err
		}
		cfg[k] = enc
		changed = true
	}
	if !changed {
		return nil
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	src.AuthConfig = string(raw)
	return nil
}

// decryptAuthConfig 返回解密后的 auth_config（仅用于内部发起请求，绝不回给客户端）。
// 解密失败的字段保留原值，交由认证失败路径统一收敛。
func decryptAuthConfig(raw string) string {
	if raw == "" || !secrets.Ready() {
		return raw
	}
	cfg := parseJSONField(raw)
	changed := false
	for _, k := range knowledgemodel.SensitiveAuthConfigKeys() {
		v, ok := cfg[k].(string)
		if !ok || !secrets.IsCiphertextFormat(v) {
			continue
		}
		plain, err := secrets.DecryptString(v)
		if err != nil {
			continue
		}
		cfg[k] = plain
		changed = true
	}
	if !changed {
		return raw
	}
	out, err := json.Marshal(cfg)
	if err != nil {
		return raw
	}
	return string(out)
}

// mergeMaskedAuthConfig 处理「前端把 GET 到的掩码串原样 PUT 回来」：
// 敏感字段是 "****xxxx" 时保留库中密文，其余字段按请求覆盖。
func mergeMaskedAuthConfig(existingRaw, incomingRaw string) string {
	if !strings.Contains(incomingRaw, "****") {
		return incomingRaw
	}
	existing := parseJSONField(existingRaw)
	incoming := parseJSONField(incomingRaw)
	if len(incoming) == 0 {
		return incomingRaw
	}
	for _, k := range knowledgemodel.SensitiveAuthConfigKeys() {
		v, ok := incoming[k].(string)
		if !ok || !knowledgemodel.IsMaskedSecret(v) {
			continue
		}
		if old, ok2 := existing[k].(string); ok2 {
			incoming[k] = old
		}
	}
	out, err := json.Marshal(incoming)
	if err != nil {
		return incomingRaw
	}
	return string(out)
}

func parseJSONField(s string) map[string]any {
	if s == "" {
		return map[string]any{}
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		return map[string]any{}
	}
	return m
}

func parseFieldMapping(s string) map[string]string {
	if s == "" {
		return map[string]string{}
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		return map[string]string{}
	}
	return m
}

func getNestedString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && s != "" {
				return s
			}
			return fmt.Sprintf("%v", v)
		}
	}
	return ""
}

func navigateJSONPath(node any, path string) (any, error) {
	parts := strings.Split(path, ".")
	current := node
	for _, part := range parts {
		m, ok := current.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("响应路径 %q 在分段 %q 处无法继续导航（当前节点非对象）", path, part)
		}
		v, exists := m[part]
		if !exists {
			return nil, fmt.Errorf("响应路径 %q 的字段 %q 不存在", path, part)
		}
		current = v
	}
	return current, nil
}

func formatLastSync(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format(time.RFC3339)
}

func basicAuth(username, password string) string {
	auth := username + ":" + password
	return base64Encode(auth)
}

func base64Encode(s string) string {
	return base64.StdEncoding.EncodeToString([]byte(s))
}

func truncateString(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "..."
}
