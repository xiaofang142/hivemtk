package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"hivemtk-user/internal/geo/dto"
	"hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/geo/repository"
	"hivemtk-user/internal/pkg/crypto"
	"hivemtk-user/internal/pkg/utils/logger"

	"gorm.io/gorm"
)

// 发布状态常量
const (
	PublishStatusPending = "pending"
	PublishStatusRunning = "running"
	PublishStatusCopied  = "copied"
	PublishStatusFailed  = "failed"
)

const geoPublishResultWriteTimeout = 5 * time.Second

type platformDef struct {
	Name        string
	DisplayName string
	URL         string
	Path        string
	Branch      string
	AuthType    string
	Enabled     bool

	Capability string
}

func defaultPlatforms() []platformDef {
	return []platformDef{
		{Name: "github_readme", DisplayName: "GitHub README", URL: "https://github.com", Path: "README.md", Branch: "master", AuthType: "token", Enabled: true, Capability: "real_api"},
		{Name: "github_blog", DisplayName: "GitHub Blog", URL: "https://github.com", Path: "blog/", Branch: "master", AuthType: "token", Enabled: true, Capability: "real_api"},
		{Name: "wordpress", DisplayName: "WordPress", URL: "https://wordpress.org", AuthType: "xmlrpc", Enabled: true, Capability: "real_api"},
		{Name: "webhook", DisplayName: "通用 Webhook", AuthType: "webhook", Enabled: true, Capability: "real_api"},
		// Medium 没有开放写接口（Integration Token 只能读），只能人工复制发布：
		// 之前标 real_api 是口径造假，这里如实改为 manual。
		{Name: "medium", DisplayName: "Medium（手动）", URL: "https://medium.com", AuthType: "manual", Enabled: true, Capability: "manual"},
	}
}

func findPlatform(name string) *platformDef {
	defs := defaultPlatforms()
	for i := range defs {
		if defs[i].Name == name {
			return &defs[i]
		}
	}
	return nil
}

// PlatformService GEO 平台同步发布服务
type PlatformService struct {
	accountRepo repository.GeoPlatformAccountRepository
	recordRepo  repository.GeoPublishRecordRepository
	articleRepo repository.GeoArticleRepository
	httpClient  *http.Client
}

// NewPlatformService 创建平台同步发布服务
func NewPlatformService(
	ar repository.GeoPlatformAccountRepository,
	rr repository.GeoPublishRecordRepository,
	gr repository.GeoArticleRepository,
) *PlatformService {
	return &PlatformService{
		accountRepo: ar,
		recordRepo:  rr,
		articleRepo: gr,
		httpClient:  newSafePublishHTTPClient(30 * time.Second),
	}
}

// ListPlatforms 获取支持的平台列表 + 真实能力标记 + DB 账号状态
func (s *PlatformService) ListPlatforms(ctx context.Context) []dto.PlatformInfo {
	defs := defaultPlatforms()

	activeAccounts, _, err := s.accountRepo.GetList(ctx, "", 1, 100)
	hasAccount := make(map[string]bool)
	if err == nil {
		for _, a := range activeAccounts {
			if a.Status == "active" {
				hasAccount[a.Platform] = true
			}
		}
	}

	result := make([]dto.PlatformInfo, 0, len(defs))
	for _, p := range defs {

		enabled := p.Enabled
		if p.Capability == "cookie_gray" {
			enabled = hasAccount[p.Name]
		}
		result = append(result, dto.PlatformInfo{
			Name:        p.Name,
			DisplayName: p.DisplayName,
			URL:         p.URL,
			AuthType:    p.AuthType,
			Enabled:     enabled,
			Capability:  p.Capability,
			HasAccount:  hasAccount[p.Name],
		})
	}
	return result
}

func (s *PlatformService) validateAccount(req *dto.SavePlatformAccountRequest) error {
	switch req.Platform {
	case "github_readme", "github_blog":
		if (req.Credentials == nil || (req.Credentials["token"] == "" && req.Credentials["access_token"] == "")) &&
			os.Getenv("GEO_GITHUB_TOKEN") == "" {
			return fmt.Errorf("GitHub 平台需要提供 access_token 或配置 GEO_GITHUB_TOKEN")
		}
	case "wordpress":
		creds := req.Credentials
		if creds == nil || (creds["endpoint"] == "" && creds["url"] == "") {
			return fmt.Errorf("WordPress 需要 endpoint（额外配置填 {\"endpoint\":\"https://站点/xmlrpc.php\"}）")
		}
		if creds["username"] == "" && creds["user"] == "" {
			return fmt.Errorf("WordPress 需要用户名")
		}
		if creds["password"] == "" && creds["api_key"] == "" {
			return fmt.Errorf("WordPress 需要应用密码")
		}
	case "webhook":
		if req.Credentials == nil || (req.Credentials["url"] == "" && req.Credentials["endpoint"] == "") {
			return fmt.Errorf("webhook 需要 url（额外配置填 {\"url\":\"https://...\"}）")
		}
	}
	return nil
}

// normalizePlatformCredentials 把前端三段式表单（app_key/secret/extra）
// 归一成平台语义的 Credentials；显式 credentials 优先，不被兼容字段覆盖。
func normalizePlatformCredentials(req *dto.SavePlatformAccountRequest) error {
	creds := map[string]string{}
	for k, v := range req.Credentials {
		if strings.TrimSpace(v) != "" {
			creds[k] = strings.TrimSpace(v)
		}
	}
	if extra := strings.TrimSpace(req.Extra); extra != "" && extra != "{}" {
		var obj map[string]any
		if err := json.Unmarshal([]byte(extra), &obj); err != nil {
			return fmt.Errorf("额外配置必须是 JSON 对象")
		}
		for k, v := range obj {
			s, ok := v.(string)
			if !ok {
				continue
			}
			if _, exists := creds[k]; !exists && strings.TrimSpace(s) != "" {
				creds[k] = strings.TrimSpace(s)
			}
		}
	}
	setIfEmpty := func(key, value string) {
		if value != "" && creds[key] == "" {
			creds[key] = value
		}
	}
	appKey, secret := strings.TrimSpace(req.AppKey), strings.TrimSpace(req.Secret)
	switch {
	case strings.HasPrefix(req.Platform, "github"):
		setIfEmpty("user", appKey)
		setIfEmpty("access_token", secret)
	case req.Platform == "wordpress":
		setIfEmpty("username", appKey)
		setIfEmpty("password", secret)
	case req.Platform == "webhook":
		setIfEmpty("secret", secret)
	default:
		setIfEmpty("api_key", appKey)
		setIfEmpty("access_token", secret)
	}
	req.Credentials = creds
	return nil
}

// SaveAccount 新增/更新平台账号（同平台同名账号覆盖更新）
func (s *PlatformService) SaveAccount(ctx context.Context, req *dto.SavePlatformAccountRequest) (*dto.PlatformAccountResponse, error) {
	// 前端配置弹窗只采平台 + AppKey/Secret/额外配置，没有账号展示名。
	// 同平台只保留一个默认账号，留空用平台标识即可，避免 400 把配置入口堵死。
	if strings.TrimSpace(req.AccountName) == "" {
		req.AccountName = req.Platform
	}
	if err := normalizePlatformCredentials(req); err != nil {
		return nil, err
	}
	if err := s.validateAccount(req); err != nil {
		return nil, err
	}

	status := req.Status
	if status == "" {
		status = "active"
	}

	configJSON := ""
	if len(req.Credentials) > 0 {
		b, err := json.Marshal(req.Credentials)
		if err != nil {
			return nil, fmt.Errorf("序列化凭证失败: %w", err)
		}

		configJSON, err = encryptCredentials(string(b))
		if err != nil {
			return nil, err
		}
	}

	existing, err := s.accountRepo.GetByPlatformAndName(ctx, req.Platform, req.AccountName)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if err == nil {
		existing.Status = status
		if configJSON != "" {
			existing.Config = configJSON
		}
		if req.AccountID != "" {
			existing.AccountID = req.AccountID
		}
		if err := s.accountRepo.Update(ctx, existing); err != nil {
			return nil, err
		}
		return toAccountResponse(existing), nil
	}

	account := &model.GeoPlatformAccount{
		Platform:    req.Platform,
		AccountID:   req.AccountID,
		AccountName: req.AccountName,
		Status:      status,
		Config:      configJSON,
	}
	if err := s.accountRepo.Create(ctx, account); err != nil {
		return nil, err
	}
	return toAccountResponse(account), nil
}

// platformCredentialEncrypt 是加密实现的注入点，便于测试 fail-closed 分支。
var platformCredentialEncrypt = crypto.Encrypt

// encryptCredentials 加密平台凭据；失败必须 fail-closed。
//
// 历史实现加密失败时"降级为明文存储"：FIELD_ENCRYPTION_KEY 缺失/轮换后，
// 平台账号密码会以明文落库，且日志只留一行错误。凭据落库是安全边界，
// 与 SMTP 路径（email/service 加密失败即拒绝）保持同一口径。
func encryptCredentials(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	enc, err := platformCredentialEncrypt(plain)
	if err != nil {
		return "", fmt.Errorf("平台凭据加密失败（检查 FIELD_ENCRYPTION_KEY，需≥32字节），拒绝明文落库: %w", err)
	}
	return enc, nil
}

func decryptCredentials(stored string) string {
	if stored == "" {
		return ""
	}
	if strings.HasPrefix(strings.TrimSpace(stored), "{") {
		return stored
	}
	plain, err := crypto.Decrypt(stored)
	if err != nil {
		logger.Errorf("平台凭据解密失败（检查 FIELD_ENCRYPTION_KEY 是否与加密时一致），按未配置凭据处理: %v", err)
		return ""
	}
	return plain
}

func (s *PlatformService) latestAccountCredentials(ctx context.Context, platforms ...string) map[string]string {
	for _, p := range platforms {
		acc, err := s.accountRepo.GetLatestByPlatform(ctx, p)
		if err != nil || acc == nil || acc.Config == "" {
			continue
		}
		var creds map[string]string
		if err := json.Unmarshal([]byte(decryptCredentials(acc.Config)), &creds); err != nil {
			continue
		}
		if len(creds) > 0 {
			return creds
		}
	}
	return nil
}

func toAccountResponse(acc *model.GeoPlatformAccount) *dto.PlatformAccountResponse {
	return &dto.PlatformAccountResponse{
		ID:             acc.ID,
		Platform:       acc.Platform,
		AccountID:      acc.AccountID,
		AccountName:    acc.AccountName,
		Status:         acc.Status,
		HasCredentials: acc.Config != "",
		CreatedAt:      acc.CreatedAt,
		UpdatedAt:      acc.UpdatedAt,
	}
}

// ListAccounts 平台账号列表（分页，返回脱敏 DTO）
func (s *PlatformService) ListAccounts(ctx context.Context, platform string, page, limit int) ([]*dto.PlatformAccountResponse, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	accounts, total, err := s.accountRepo.GetList(ctx, platform, page, limit)
	if err != nil {
		return nil, 0, err
	}
	list := make([]*dto.PlatformAccountResponse, 0, len(accounts))
	for _, acc := range accounts {
		list = append(list, toAccountResponse(acc))
	}
	return list, total, nil
}

// DeleteAccount 删除平台账号
func (s *PlatformService) DeleteAccount(ctx context.Context, id string) error {
	return s.accountRepo.Delete(ctx, id)
}

// Publish 发布文章到平台
func (s *PlatformService) Publish(ctx context.Context, req *dto.PublishRequest) (*dto.PublishResponse, error) {

	article, err := s.articleRepo.GetByID(ctx, req.ArticleID)
	if err != nil {
		return nil, fmt.Errorf("文章不存在: %w", err)
	}

	def := findPlatform(req.Platform)

	path := req.Path
	if path == "" && def != nil {
		path = def.Path
	}
	if path == "" {
		path = req.Filename
	}
	if path == "" {
		path = "README.md"
	}
	branch := req.Branch
	if branch == "" && def != nil {
		branch = def.Branch
	}
	if branch == "" {
		branch = "main"
	}
	commitMsg := req.CommitMsg
	if commitMsg == "" {
		commitMsg = "update " + path
	}

	switch req.Platform {
	case "github_readme", "github_blog", "github":
		return s.publishGitHub(ctx, article, req, path, branch, commitMsg)
	case "wordpress":
		return s.publishWordPress(ctx, article, req)
	case "webhook":
		return s.publishWebhook(ctx, article, req)
	}

	publishID := fmt.Sprintf("%s_%d", req.Platform, time.Now().UnixMilli())
	record := &model.GeoPublishRecord{
		ArticleID: article.ID,
		Platform:  req.Platform,
		Status:    PublishStatusPending,
	}
	if err := s.recordRepo.Create(ctx, record); err != nil {
		return nil, err
	}
	url := ""
	if def != nil {
		url = def.URL
	}
	return &dto.PublishResponse{
		ID:           record.ID,
		Status:       PublishStatusPending,
		PublishedURL: url,
		Message:      publishID + ": 请手动粘贴内容到目标平台",
	}, nil
}

func (s *PlatformService) publishGitHub(
	ctx context.Context,
	article *model.GeoArticle,
	req *dto.PublishRequest,
	path, branch, commitMsg string,
) (*dto.PublishResponse, error) {

	credPlatforms := []string{req.Platform}
	if req.Platform == "github" {
		credPlatforms = []string{"github_readme", "github_blog"}
	}
	token, user, savedRepo := "", "", ""
	if creds := s.latestAccountCredentials(ctx, credPlatforms...); creds != nil {
		token = creds["access_token"]
		if token == "" {
			token = creds["api_key"]
		}
		// 账号里 AppKey 即 owner（normalizePlatformCredentials 存成 user），
		// 前端就是按这个口径引导用户填写（PlatformPublish.vue「AppKey 填 owner」）。
		// 已保存的 owner 必须优先于环境变量，否则按 UI 保存的账号永远发布失败。
		user = strings.TrimSpace(creds["user"])
		savedRepo = strings.TrimSpace(creds["repo"])
	}
	if token == "" {
		token = os.Getenv("GEO_GITHUB_TOKEN")
	}
	if token == "" {
		token = req.AuthToken
	}
	if user == "" {
		user = strings.TrimSpace(os.Getenv("GEO_GITHUB_USER"))
	}
	repo := req.Repo
	if repo == "" {
		// 前端发布弹窗不传 options（repo 恒为空）；允许在账号“额外配置”里预存
		// repo，与 owner/token 同属已保存凭证的一部分。
		repo = savedRepo
	}
	if token == "" || user == "" {
		return nil, fmt.Errorf("未配置 GitHub 凭证：请先保存平台账号（含 owner 与 access_token/api_key），或配置 GEO_GITHUB_TOKEN/GEO_GITHUB_USER 环境变量")
	}
	if repo == "" {
		return nil, fmt.Errorf("缺少 repo 参数")
	}

	var safeRepoRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	if !safeRepoRe.MatchString(repo) || strings.Contains(repo, "..") {
		return nil, fmt.Errorf("repo 参数非法: %q", repo)
	}
	for _, seg := range strings.Split(path, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return nil, fmt.Errorf("path 参数非法: %q", path)
		}
		if !safeRepoRe.MatchString(seg) {
			return nil, fmt.Errorf("path 段非法: %q", seg)
		}
	}
	apiBase := fmt.Sprintf("https://api.github.com/repos/%s/%s/contents/%s",
		url.PathEscape(user), url.PathEscape(repo), url.PathEscape(path))

	var sha string
	if getReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, apiBase, nil); getReq != nil {
		getReq.Header.Set("Authorization", "Bearer "+token)
		getReq.Header.Set("Accept", "application/vnd.github+json")
		resp, err := s.httpClient.Do(getReq)
		if err != nil {

			logger.Errorf("查询 GitHub 文件元数据失败 path=%s（按新文件继续发布）: %v", path, err)
		} else {
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var meta struct {
					SHA string `json:"sha"`
				}
				if json.Unmarshal(body, &meta) == nil {
					sha = meta.SHA
				}
			}
		}
	}

	payload := map[string]any{
		"message": commitMsg,
		"content": base64.StdEncoding.EncodeToString([]byte(article.Content)),
		"branch":  branch,
	}
	if sha != "" {
		payload["sha"] = sha
	}
	body, _ := json.Marshal(payload)
	putReq, err := http.NewRequestWithContext(ctx, http.MethodPut, apiBase, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("构造 GitHub 请求失败: %w", err)
	}
	putReq.Header.Set("Authorization", "Bearer "+token)
	putReq.Header.Set("Accept", "application/vnd.github+json")
	putReq.Header.Set("Content-Type", "application/json")

	record, err := s.beginPublishRecord(ctx, article.ID, req.Platform)
	if err != nil {
		return nil, err
	}
	resp, err := s.httpClient.Do(putReq)
	if err != nil {
		s.markPublishFailed(ctx, record, err.Error())
		return nil, fmt.Errorf("GitHub 请求失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		msg := strings.TrimSpace(string(respBody))
		s.markPublishFailed(ctx, record, msg)
		return nil, fmt.Errorf("GitHub API %d: %s", resp.StatusCode, msg)
	}

	var r struct {
		Content struct {
			HTMLURL string `json:"html_url"`
		} `json:"content"`
	}
	if err := json.Unmarshal(respBody, &r); err != nil {
		logger.Warnf("GEO GitHub 发布成功但响应解析失败 record=%s: %v", record.ID, err)
	}
	return s.markPublished(ctx, record, r.Content.HTMLURL), nil
}

func (s *PlatformService) beginPublishRecord(ctx context.Context, articleID, platform string) (*model.GeoPublishRecord, error) {
	record := &model.GeoPublishRecord{
		ArticleID: articleID,
		Platform:  platform,
		Status:    PublishStatusRunning,
	}
	if err := s.recordRepo.Create(ctx, record); err != nil {
		return nil, fmt.Errorf("写发布记录失败（未发起远端发布）: %w", err)
	}
	return record, nil
}

func (s *PlatformService) markPublished(ctx context.Context, record *model.GeoPublishRecord, publishedURL string) *dto.PublishResponse {
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), geoPublishResultWriteTimeout)
	defer cancel()
	record.Status = PublishStatusCopied
	record.PublishedURL = publishedURL
	record.PublishedAt = time.Now()
	if err := s.recordRepo.UpdateResult(writeCtx, record); err != nil {
		logger.Errorf("GEO 发布已成功但回填发布记录失败 record=%s platform=%s url=%s: %v", record.ID, record.Platform, publishedURL, err)
	}
	return &dto.PublishResponse{
		ID:           record.ID,
		Status:       PublishStatusCopied,
		PublishedURL: publishedURL,
	}
}

func (s *PlatformService) markPublishFailed(ctx context.Context, record *model.GeoPublishRecord, errMsg string) {
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), geoPublishResultWriteTimeout)
	defer cancel()
	record.Status = PublishStatusFailed
	record.Error = errMsg
	if err := s.recordRepo.UpdateResult(writeCtx, record); err != nil {
		logger.Errorf("GEO 回填发布失败记录失败 record=%s platform=%s: %v", record.ID, record.Platform, err)
	}
}

// ListPublishRecords 发布记录列表（分页）
func (s *PlatformService) ListPublishRecords(ctx context.Context, articleID, platform string, page, limit int) ([]*model.GeoPublishRecord, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	return s.recordRepo.GetList(ctx, articleID, platform, page, limit)
}
