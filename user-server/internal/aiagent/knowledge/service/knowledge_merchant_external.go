package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"time"

	"hivemtk-user/internal/aiagent/knowledge/model"
	"hivemtk-user/internal/aiagent/knowledge/repository"
	bizerr "hivemtk-user/internal/domain/errors"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ExternalImportRequest 外部导入请求
type ExternalImportRequest struct {
	Source       string            `json:"source"`
	ProductID    string            `json:"product_id"`
	Token        string            `json:"-"`
	Items        []BatchImportItem `json:"items"`
	FeishuDocID  string            `json:"feishu_doc_id,omitempty"`
	NotionPageID string            `json:"notion_page_id,omitempty"`
	Operator     string            `json:"operator"`
	Sync         bool              `json:"sync"`
	RequestID    string            `json:"request_id,omitempty"`
}

// ExternalImportResponse 外部导入响应
type ExternalImportResponse struct {
	JobNo       string   `json:"job_no"`
	Status      string   `json:"status"`
	Total       int      `json:"total"`
	Accepted    int      `json:"accepted"`
	Rejected    int      `json:"rejected"`
	FailedItems int      `json:"failed_items"`
	DocumentIDs []uint64 `json:"document_ids,omitempty"`
	Errors      []string `json:"errors,omitempty"`
	Async       bool     `json:"async"`
	RequestID   string   `json:"request_id,omitempty"`
}

func fingerprintExternalImport(req ExternalImportRequest, items []BatchImportItem) string {
	businessRequest := struct {
		Source       string            `json:"source"`
		ProductID    string            `json:"product_id"`
		FeishuDocID  string            `json:"feishu_doc_id,omitempty"`
		NotionPageID string            `json:"notion_page_id,omitempty"`
		Items        []BatchImportItem `json:"items"`
		Sync         bool              `json:"sync"`
	}{req.Source, req.ProductID, req.FeishuDocID, req.NotionPageID, items, req.Sync}
	payload, _ := json.Marshal(businessRequest)
	digest := sha256.Sum256(payload)
	return fmt.Sprintf("%x", digest[:])
}

func externalImportStatus(accepted, failed int, interrupted bool) string {
	if interrupted {
		return "interrupted"
	}
	if failed == 0 {
		return "completed"
	}
	if accepted > 0 {
		return "partial"
	}
	return "failed"
}

func externalImportFinishContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(tenant.BackgroundWithTenant(ctx), ExternalImportFinishTimeout())
}

// ExternalImport 外部系统导入（统一入口）
func (s *KnowledgeMerchantService) ExternalImport(ctx context.Context, req *ExternalImportRequest) (*ExternalImportResponse, error) {
	// 公开入口（仅凭 X-Knowledge-Token 认证），必须**先鉴权再校验业务字段**：
	// 否则未携带/伪造 token 的调用方会先看到「source 不能为空」这类 400，
	// 既误导客户端（以为是参数问题），也把字段规则暴露在认证之前。
	tok, err := s.ValidateToken(ctx, req.Token)
	if err != nil {
		return nil, err
	}
	// token 行自带租户归属：公开入口解析出 token 后，后续全部读写（产品、文档、
	// 导入任务）都必须钉在该租户内；SystemScope 只用于上面那一次 token 反查。
	ctx = tenant.OnlyTenant(ctx, tok.TenantID)
	if !tokenHasScope(tok.Scopes, "write") {
		return nil, fmt.Errorf("%w: token 缺少 write 权限", utils.ErrForbidden)
	}

	if req.Source == "" {
		return nil, errors.New("source 不能为空")
	}
	if req.ProductID == "" {
		return nil, errors.New("product_id 不能为空")
	}

	if tok.ProductID != "" && tok.ProductID != "*" && tok.ProductID != req.ProductID {
		return nil, fmt.Errorf("%w: token 无权操作产品 %s（授权范围: %s）", utils.ErrForbidden, req.ProductID, tok.ProductID)
	}

	if _, err := s.prodRepo.GetRagProductByID(ctx, req.ProductID); err != nil {
		return nil, err
	}

	items := req.Items
	if len(items) == 0 {
		switch req.Source {
		case "feishu":
			if req.FeishuDocID == "" {
				return nil, errors.New("飞书模式需要 feishu_doc_id")
			}
			fetched, ferr := s.fetchFeishu(ctx, req.FeishuDocID)
			if ferr != nil {
				return nil, externalImportCause(ferr)
			}
			items = fetched
		case "notion":
			if req.NotionPageID == "" {
				return nil, errors.New("notion 模式需要 notion_page_id")
			}
			fetched, ferr := s.fetchNotion(ctx, req.NotionPageID, tok)
			if ferr != nil {
				return nil, externalImportCause(ferr)
			}
			items = fetched
		case "dingtalk":
			// 钉钉侧没有与飞书/Notion 对等的「按 docID 拉正文」公开接口（需应用凭证 +
			// 文档权限审批），本服务未接入。以前它会掉进下面的 default，回一句
			// 「source 不支持自动抓取」—— 页面明明有「钉钉 DocID」输入框，用户会以为
			// 是自己 ID 填错了。
			return nil, errors.New("钉钉文档自动抓取尚未接入，请在「通用 JSON」里粘贴内容，或由钉钉机器人调用 OpenAPI 推送 items")
		default:
			return nil, errors.New("未提供 items，且 source 不支持自动抓取")
		}
	}

	s.ensureReposFromDB()
	requestID := strings.TrimSpace(req.RequestID)
	if requestID == "" {
		requestID = uuid.NewString()
	}
	if len(requestID) > 128 {
		return nil, errors.New("request_id 长度不能超过 128")
	}
	requestHash := fingerprintExternalImport(*req, items)
	if existing, findErr := s.externalRepo.FindByRequestID(ctx, requestID); findErr == nil {
		if existing.RequestHash != requestHash {
			return nil, bizerr.New(bizerr.CodeConflict, "request_id 已被其他导入请求使用")
		}
		return externalImportResponseFromJob(existing)
	} else if !errors.Is(findErr, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("读取外部导入收据失败: %w", findErr)
	}

	jobNo := "EXT-" + time.Now().Format("20060102150405") + "-" + uuid.New().String()[:8]
	payload, _ := json.Marshal(req)
	job := &model.ExternalImportJob{
		JobNo:         jobNo,
		RequestID:     requestID,
		RequestHash:   requestHash,
		ProductID:     req.ProductID,
		Source:        req.Source,
		TotalItems:    len(items),
		Status:        "pending",
		Async:         !req.Sync,
		Operator:      req.Operator,
		Payload:       string(payload),
		ResultPayload: "{}",
	}
	if err := s.externalRepo.Create(ctx, job); err != nil {
		if existing, findErr := s.externalRepo.FindByRequestID(ctx, requestID); findErr == nil {
			if existing.RequestHash != requestHash {
				return nil, bizerr.New(bizerr.CodeConflict, "request_id 已被其他导入请求使用")
			}
			return externalImportResponseFromJob(existing)
		}
		return nil, fmt.Errorf("创建外部导入任务失败: %w", err)
	}
	if !req.Sync {
		bgParent := tenant.BackgroundWithTenant(ctx)
		go func(productID string, items []BatchImportItem, op string) {
			defer func() {
				if r := recover(); r != nil {
					logger.Errorf("[ExternalImport] panic recovered job_no=%s panic=%v\n%s", jobNo, r, debug.Stack())
					failed := &ExternalImportResponse{JobNo: jobNo, RequestID: requestID, Async: true, Status: "failed", Total: len(items), Errors: []string{"外部导入执行异常"}}
					if err := s.persistExternalImportResult(bgParent, jobNo, failed, "外部导入执行异常"); err != nil {
						logger.Errorf("[ExternalImport] persist panic result failed job_no=%s err=%v", jobNo, err)
					}
				}
			}()
			workCtx, bgCancel := context.WithTimeout(bgParent, ExternalImportTimeout())
			defer bgCancel()
			now := time.Now()
			if err := s.externalRepo.UpdateStatusByJobNo(workCtx, jobNo, map[string]any{
				"status":     "running",
				"started_at": &now,
			}); err != nil {
				logger.Errorf("[ExternalImport] persist running status failed job_no=%s err=%v", jobNo, err)
			}
			resp, runErr := s.runExternalImport(workCtx, productID, items, op, jobNo)
			if resp == nil {
				resp = &ExternalImportResponse{JobNo: jobNo, RequestID: requestID, Async: true, Total: len(items), Status: "failed"}
			}
			resp.RequestID = requestID
			resp.Async = true
			if runErr != nil && resp.Status != "interrupted" {
				resp.Status = "failed"
			}
			errorDetail := ""
			if resp.Status == "interrupted" {
				errorDetail = "外部导入执行被中断"
			} else if runErr != nil {
				errorDetail = "外部导入执行失败"
			}
			if err := s.persistExternalImportResult(bgParent, jobNo, resp, errorDetail); err != nil {
				logger.Errorf("[ExternalImport] persist terminal result failed job_no=%s err=%v", jobNo, err)
			}
		}(req.ProductID, items, req.Operator)
		return &ExternalImportResponse{
			JobNo:     jobNo,
			RequestID: requestID,
			Status:    "pending",
			Total:     len(items),
			Async:     true,
		}, nil
	}

	resp, runErr := s.runExternalImport(ctx, req.ProductID, items, req.Operator, jobNo)
	if resp == nil {
		resp = &ExternalImportResponse{JobNo: jobNo, RequestID: requestID, Status: "failed", Total: len(items)}
	}
	resp.RequestID = requestID
	resp.Async = false
	if runErr != nil && resp.Status != "interrupted" {
		resp.Status = "failed"
	}
	errorDetail := ""
	if resp.Status == "interrupted" {
		errorDetail = "外部导入执行被中断"
	} else if runErr != nil {
		errorDetail = "外部导入执行失败"
	}
	if err := s.persistExternalImportResult(ctx, jobNo, resp, errorDetail); err != nil {
		logger.Errorf("[ExternalImport] persist terminal result failed job_no=%s err_type=%T", jobNo, err)
		return nil, errors.New("保存外部导入结果失败")
	}
	return resp, nil
}

func (s *KnowledgeMerchantService) runExternalImport(ctx context.Context, productID string, items []BatchImportItem, operator, jobNo string) (*ExternalImportResponse, error) {
	resp := &ExternalImportResponse{
		JobNo:       jobNo,
		Status:      "running",
		Total:       len(items),
		DocumentIDs: make([]uint64, 0),
		Errors:      make([]string, 0),
	}
	for idx, it := range items {
		if err := ctx.Err(); err != nil {
			resp.Status = externalImportStatus(resp.Accepted, resp.FailedItems, true)
			resp.Errors = append(resp.Errors, "外部导入执行被中断")
			return resp, err
		}
		if strings.TrimSpace(it.Content) == "" {
			resp.Rejected++
			resp.FailedItems++
			resp.Errors = append(resp.Errors, fmt.Sprintf("第 %d 项: 内容为空", idx+1))
			continue
		}
		title := it.Title
		if title == "" {
			title = fmt.Sprintf("外部导入_%s_%d", jobNo, idx+1)
		}
		imp, err := s.kbService.Import(ctx, &ImportRequest{
			ProductID:  productID,
			SourceType: model.SourceTypeBatch,
			Title:      title,
			Content:    it.Content,
			Category:   it.Category,
			Tags:       it.Tags,
			Operator:   operator,
			BatchNo:    jobNo,
		})
		if err != nil {
			if ctx.Err() != nil {
				resp.Status = "interrupted"
				resp.Errors = append(resp.Errors, "外部导入执行被中断")
				return resp, ctx.Err()
			}
			resp.Rejected++
			resp.FailedItems++
			resp.Errors = append(resp.Errors, fmt.Sprintf("第 %d 项: %s", idx+1, err.Error()))
			continue
		}
		resp.Accepted++
		resp.DocumentIDs = append(resp.DocumentIDs, imp.DocumentID)
	}
	resp.Status = externalImportStatus(resp.Accepted, resp.FailedItems, false)
	return resp, nil
}

func (s *KnowledgeMerchantService) persistExternalImportResult(ctx context.Context, jobNo string, resp *ExternalImportResponse, errorDetail string) error {
	resultPayload, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	finished := time.Now()
	updates := map[string]any{
		"status":         resp.Status,
		"finished_at":    &finished,
		"done_items":     resp.Accepted,
		"failed_items":   resp.FailedItems,
		"result_payload": string(resultPayload),
		"error_detail":   errorDetail,
	}
	if errorDetail == "" && len(resp.Errors) > 0 {
		ed, _ := json.Marshal(resp.Errors)
		updates["error_detail"] = string(ed)
	}
	finishCtx, cancelFinish := externalImportFinishContext(ctx)
	defer cancelFinish()
	return s.externalRepo.UpdateStatusByJobNo(finishCtx, jobNo, updates)
}

func externalImportResponseFromJob(job *model.ExternalImportJob) (*ExternalImportResponse, error) {
	if job.ResultPayload != "" && job.ResultPayload != "{}" {
		var resp ExternalImportResponse
		if err := json.Unmarshal([]byte(job.ResultPayload), &resp); err != nil {
			return nil, fmt.Errorf("解析外部导入收据失败: %w", err)
		}
		resp.JobNo = job.JobNo
		resp.RequestID = job.RequestID
		resp.Async = job.Async
		if resp.Status == "" {
			resp.Status = job.Status
		}
		return &resp, nil
	}
	return &ExternalImportResponse{
		JobNo:       job.JobNo,
		RequestID:   job.RequestID,
		Status:      job.Status,
		Total:       job.TotalItems,
		Accepted:    job.DoneItems,
		Rejected:    job.FailedItems,
		FailedItems: job.FailedItems,
		Async:       job.Async,
	}, nil
}

type ExternalJobHistoryResponse struct {
	ID          uint64     `json:"id"`
	TenantID    uint       `json:"tenant_id"`
	JobNo       string     `json:"job_no"`
	RequestID   string     `json:"request_id,omitempty"`
	ProductID   string     `json:"product_id"`
	Source      string     `json:"source"`
	TotalItems  int        `json:"total_items"`
	DoneItems   int        `json:"done_items"`
	FailedItems int        `json:"failed_items"`
	Status      string     `json:"status"`
	Async       bool       `json:"async"`
	Operator    string     `json:"operator"`
	StartedAt   *time.Time `json:"started_at"`
	FinishedAt  *time.Time `json:"finished_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

func (s *KnowledgeMerchantService) ListExternalJobs(ctx context.Context, productID, requestID string, page, pageSize int) ([]ExternalJobHistoryResponse, int64, error) {
	s.ensureReposFromDB()
	jobs, total, err := s.externalRepo.List(ctx, repository.ExternalJobListFilter{
		ProductID: productID,
		RequestID: strings.TrimSpace(requestID),
		Page:      page,
		PageSize:  pageSize,
	})
	if err != nil {
		return nil, 0, err
	}
	history := make([]ExternalJobHistoryResponse, 0, len(jobs))
	for _, job := range jobs {
		history = append(history, ExternalJobHistoryResponse{
			ID: job.ID, TenantID: job.TenantID, JobNo: job.JobNo, RequestID: job.RequestID,
			ProductID: job.ProductID, Source: job.Source, Operator: job.Operator,
			TotalItems: job.TotalItems, DoneItems: job.DoneItems, FailedItems: job.FailedItems,
			Status: job.Status, Async: job.Async, StartedAt: job.StartedAt, FinishedAt: job.FinishedAt,
			CreatedAt: job.CreatedAt, UpdatedAt: job.UpdatedAt,
		})
	}
	return history, total, nil
}

// externalImportCause 把「抓取上游文档」的失败翻译成业务错误，让 controller 的
// response.ErrorFromDB 返回 400/502 + 可读原因。
//
// 为什么必须翻译：未配置凭证（FEISHU_APP_ID / NOTION_API_KEY 缺失）、上游 401、
// 文档 ID 打错都属于「用户自己能改」的问题，直接 return 原始 error 会落到
// ErrorFromDB 最后的兜底分支 —— 500「外部系统导入失败」，提示既没原因也没方向，
// 用户只能反复重试。配置类问题用 4xxx（400），上游可达但回错用 5001（502）。
func externalImportCause(err error) error {
	if err == nil {
		return nil
	}
	var be *bizerr.BizError
	if errors.As(err, &be) {
		return err
	}
	msg := err.Error()
	if strings.Contains(msg, "未配置凭证") || strings.Contains(msg, "不能为空") {
		return bizerr.New(bizerr.CodeParamInvalid, msg)
	}
	return bizerr.Wrap(bizerr.CodePlatformUnavail, msg, nil)
}

func (s *KnowledgeMerchantService) fetchFeishu(ctx context.Context, docID string) ([]BatchImportItem, error) {
	if docID == "" {
		return nil, errors.New("飞书 docID 不能为空")
	}

	// SaaS 配置面改造（B4，2026-11-17）：凭证改读租户级 KV（knowledge.import_credentials），
	// FEISHU_APP_ID/FEISHU_APP_SECRET 环境变量退役——全局 env 在多租户下会串租户凭证。
	creds, err := LoadKnowledgeImportCredentials(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取知识导入凭证失败: %w", err)
	}
	appID, appSecret := creds.FeishuAppID, creds.FeishuAppSecret
	if appID == "" || appSecret == "" {
		return nil, errors.New("飞书抓取未配置凭证，请先在「知识库 → 外部导入凭证」配置飞书 AppID/AppSecret（或通过 items 字段直接传入结构化数据）")
	}

	client := &http.Client{Timeout: 15 * time.Second}

	form := url.Values{}
	form.Set("app_id", appID)
	form.Set("app_secret", appSecret)
	tokenReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://open.feishu.cn/open-apis/auth/v3/tenant_access_token/internal",
		strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("构建飞书 token 请求失败: %w", err)
	}
	tokenReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokenResp, err := client.Do(tokenReq)
	if err != nil {
		return nil, fmt.Errorf("飞书 token 请求失败: %w", err)
	}
	defer func() { _ = tokenResp.Body.Close() }()
	var tokenBody struct {
		Code              int    `json:"code"`
		Msg               string `json:"msg"`
		TenantAccessToken string `json:"tenant_access_token"`
		Expire            int    `json:"expire"`
	}
	if err := json.NewDecoder(tokenResp.Body).Decode(&tokenBody); err != nil {
		return nil, fmt.Errorf("解析飞书 token 响应失败: %w", err)
	}
	if tokenBody.Code != 0 || tokenBody.TenantAccessToken == "" {
		return nil, fmt.Errorf("飞书鉴权失败: code=%d msg=%s", tokenBody.Code, tokenBody.Msg)
	}

	docURL := fmt.Sprintf("https://open.feishu.cn/open-apis/docx/v1/documents/%s/raw_content", docID)
	docReq, err := http.NewRequestWithContext(ctx, http.MethodGet, docURL, nil)
	if err != nil {
		return nil, fmt.Errorf("构建飞书文档请求失败: %w", err)
	}
	docReq.Header.Set("Authorization", "Bearer "+tokenBody.TenantAccessToken)
	docResp, err := client.Do(docReq)
	if err != nil {
		return nil, fmt.Errorf("飞书文档请求失败: %w", err)
	}
	defer func() { _ = docResp.Body.Close() }()
	if docResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(docResp.Body)
		return nil, fmt.Errorf("飞书文档拉取失败: status=%d body=%s", docResp.StatusCode, string(body))
	}
	var docBody struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Content string `json:"content"`
		} `json:"data"`
	}
	if err := json.NewDecoder(docResp.Body).Decode(&docBody); err != nil {
		return nil, fmt.Errorf("解析飞书文档响应失败: %w", err)
	}
	if docBody.Code != 0 {
		return nil, fmt.Errorf("飞书文档错误: code=%d msg=%s", docBody.Code, docBody.Msg)
	}
	markdown := docBody.Data.Content
	if strings.TrimSpace(markdown) == "" {
		return nil, errors.New("飞书文档内容为空")
	}

	items := splitMarkdownToItems(markdown, docID, "feishu")
	return items, nil
}

func (s *KnowledgeMerchantService) fetchNotion(ctx context.Context, pageID string, tok *model.KnowledgeAPIToken) ([]BatchImportItem, error) {
	if pageID == "" {
		return nil, errors.New("notion pageID 不能为空")
	}
	_ = tok

	// SaaS 配置面改造（B4，2026-11-17）：NOTION_API_KEY 环境变量退役，改读租户级 KV。
	creds, err := LoadKnowledgeImportCredentials(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取知识导入凭证失败: %w", err)
	}
	apiKey := creds.NotionAPIKey
	if apiKey == "" {
		return nil, errors.New("notion 抓取未配置凭证，请先在「知识库 → 外部导入凭证」配置 Notion API Key（或通过 items 字段直接传入结构化数据）")
	}

	client := &http.Client{Timeout: 15 * time.Second}
	items, err := s.fetchNotionBlocksRecursive(ctx, client, apiKey, pageID, 0, 8)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, errors.New("notion 页面内容为空或全为非文本块")
	}
	return items, nil
}

func (s *KnowledgeMerchantService) fetchNotionBlocksRecursive(ctx context.Context, client *http.Client, apiKey, blockID string, depth, maxDepth int) ([]BatchImportItem, error) {
	if depth > maxDepth {
		return nil, nil
	}
	u := fmt.Sprintf("https://api.notion.com/v1/blocks/%s/children?page_size=100", blockID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("构建 Notion 请求失败: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Notion-Version", "2022-06-28")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("notion 拉取失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("notion 拉取失败: status=%d body=%s", resp.StatusCode, string(body))
	}
	var nb struct {
		Results []struct {
			ID          string `json:"id"`
			Type        string `json:"type"`
			HasChildren bool   `json:"has_children"`
			Heading1    *struct {
				RichText []struct {
					PlainText string `json:"plain_text"`
				} `json:"rich_text"`
			} `json:"heading_1"`
			Heading2 *struct {
				RichText []struct {
					PlainText string `json:"plain_text"`
				} `json:"rich_text"`
			} `json:"heading_2"`
			Heading3 *struct {
				RichText []struct {
					PlainText string `json:"plain_text"`
				} `json:"rich_text"`
			} `json:"heading_3"`
			Paragraph *struct {
				RichText []struct {
					PlainText string `json:"plain_text"`
				} `json:"rich_text"`
			} `json:"paragraph"`
			BulletedListItem *struct {
				RichText []struct {
					PlainText string `json:"plain_text"`
				} `json:"rich_text"`
			} `json:"bulleted_list_item"`
		} `json:"results"`
		HasMore    bool   `json:"has_more"`
		NextCursor string `json:"next_cursor"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&nb); err != nil {
		return nil, fmt.Errorf("解析 Notion 响应失败: %w", err)
	}

	var items []BatchImportItem
	var currentTitle string
	var currentBuf strings.Builder

	flush := func() {
		body := strings.TrimSpace(currentBuf.String())
		if body != "" {
			items = append(items, BatchImportItem{
				Title:   currentTitle,
				Content: body,
				Source:  "notion:" + blockID,
			})
		}
		currentBuf.Reset()
	}

	extractText := func(rt []struct {
		PlainText string `json:"plain_text"`
	}) string {
		parts := make([]string, 0, len(rt))
		for _, r := range rt {
			parts = append(parts, r.PlainText)
		}
		return strings.Join(parts, "")
	}

	for _, b := range nb.Results {
		var text string
		var isSectionBoundary bool
		switch b.Type {
		case "heading_1":
			if b.Heading1 != nil {
				text = extractText(b.Heading1.RichText)
				isSectionBoundary = true
			}
		case "heading_2":
			if b.Heading2 != nil {
				text = extractText(b.Heading2.RichText)
				isSectionBoundary = true
			}
		case "heading_3":
			if b.Heading3 != nil {
				text = extractText(b.Heading3.RichText)
				currentBuf.WriteString("### ")
				currentBuf.WriteString(text)
				currentBuf.WriteString("\n")
			}
		case "paragraph":
			if b.Paragraph != nil {
				text = extractText(b.Paragraph.RichText)
				currentBuf.WriteString(text)
				currentBuf.WriteString("\n\n")
			}
		case "bulleted_list_item":
			if b.BulletedListItem != nil {
				text = extractText(b.BulletedListItem.RichText)
				currentBuf.WriteString("- ")
				currentBuf.WriteString(text)
				currentBuf.WriteString("\n")
			}
		}
		_ = text

		if isSectionBoundary {
			flush()
			currentTitle = strings.TrimSpace(text)
			if currentTitle == "" {
				currentTitle = "Untitled"
			}
		}

		if b.HasChildren {
			childItems, err := s.fetchNotionBlocksRecursive(ctx, client, apiKey, b.ID, depth+1, maxDepth)
			if err != nil {
				return nil, err
			}
			for _, ci := range childItems {
				currentBuf.WriteString(ci.Content)
				currentBuf.WriteString("\n")
			}
		}
	}
	flush()
	return items, nil
}

func splitMarkdownToItems(markdown, sourceID, source string) []BatchImportItem {
	lines := strings.Split(markdown, "\n")
	var items []BatchImportItem
	var currentTitle = "Main"
	var currentBuf strings.Builder

	flush := func() {
		body := strings.TrimSpace(currentBuf.String())
		if body == "" {
			return
		}

		maxLen := MerchantKnowledgeMaxLen()
		if len([]rune(body)) > maxLen {
			chunks := softSplitParagraphs(body, maxLen)
			for i, c := range chunks {
				items = append(items, BatchImportItem{
					Title:   fmt.Sprintf("%s (part %d)", currentTitle, i+1),
					Content: c,
					Source:  fmt.Sprintf("%s:%s", source, sourceID),
				})
			}
		} else {
			items = append(items, BatchImportItem{
				Title:   currentTitle,
				Content: body,
				Source:  fmt.Sprintf("%s:%s", source, sourceID),
			})
		}
		currentBuf.Reset()
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			flush()
			currentTitle = strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))
			continue
		}
		currentBuf.WriteString(line)
		currentBuf.WriteString("\n")
	}
	flush()
	return items
}

func softSplitParagraphs(body string, maxLen int) []string {
	paragraphs := strings.Split(body, "\n\n")
	var chunks []string
	var buf strings.Builder
	for _, p := range paragraphs {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if len([]rune(p)) > maxLen {
			if buf.Len() > 0 {
				chunks = append(chunks, strings.TrimSpace(buf.String()))
				buf.Reset()
			}
			runes := []rune(p)
			for i := 0; i < len(runes); i += maxLen {
				end := i + maxLen
				if end > len(runes) {
					end = len(runes)
				}
				chunks = append(chunks, string(runes[i:end]))
			}
			continue
		}
		if buf.Len()+len(p)+2 > maxLen {
			chunks = append(chunks, strings.TrimSpace(buf.String()))
			buf.Reset()
		}
		buf.WriteString(p)
		buf.WriteString("\n\n")
	}
	if buf.Len() > 0 {
		chunks = append(chunks, strings.TrimSpace(buf.String()))
	}
	return chunks
}

// DefaultMerchantKnowledgeMaxLen 是参数中心 knowledge.merchant_knowledge_max_len 的兜底值（字符数）。
const DefaultMerchantKnowledgeMaxLen = 2000

// merchantKnowledgeMaxLenProvider 由 internal/app 的参数装配层注入。
// 传 nil 表示不注入（装配顺序错时不该把兜底值顶掉）。
var merchantKnowledgeMaxLenProvider = func() int { return DefaultMerchantKnowledgeMaxLen }

// SetMerchantKnowledgeMaxLenProvider 注入外部知识库单条内容上限读取器，仅装配层调用。
func SetMerchantKnowledgeMaxLenProvider(fn func() int) {
	if fn != nil {
		merchantKnowledgeMaxLenProvider = fn
	}
}

// MerchantKnowledgeMaxLen 返回生效的外部知识库单条内容字符上限。
// 超限内容不会被丢弃，而是按段落软切成多条导入项。
func MerchantKnowledgeMaxLen() int {
	n := merchantKnowledgeMaxLenProvider()
	if n <= 0 {
		return DefaultMerchantKnowledgeMaxLen
	}
	return n
}
