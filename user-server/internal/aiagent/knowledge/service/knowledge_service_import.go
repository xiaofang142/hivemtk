// Package service 知识库子域 —— 导入实现
//
// 多种来源（上传文件/纯文本/URL）的导入实现 + meta 序列化辅助：
// 把外部来源（Upload/Text/URL/OpenAPI/Batch）转成 KnowledgeDocument 行。
package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hivemtk-user/internal/aiagent/knowledge/model"
	"hivemtk-user/internal/pkg/urlguard"
	"hivemtk-user/internal/storage"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

// —— URL 导入出站防线（F-S064-01）——
//
// `knowledge.add_doc` 的 source_ref 由模型/用户输入决定，是 LLM 可达的抓取面
// （OWASP LLM06 开放式扩展）。三层校验，缺一不可：
//  1. 请求前：urlguard.ValidatePublicHTTPURL（scheme 白名单 http/https + 解析期逐 IP
//     拒绝环回/私网/链路本地/CGNAT/云元数据）；
//  2. 重定向：只沿同一 host（含端口）跳转，最多 maxURLRedirects 跳；跨 host 一律终止
//     ——初始 host 已过公网校验，换 host 即换信任边界（与 kb_crawler §8.1 同口径）；
//  3. 拨号期：GuardedTransport 的 Control 回调对每一次建连复校，重定向/rebinding 的
//     终态仍会被拒；Transport 不设 Proxy，不接受环境变量代理跳板。
//
// 响应体按 MaxUploadFileSize 截断（LimitReader + 超限报错），Content-Type 仅接受
// 文本类（缺头时按前 512 字节嗅探），避免二进制/大对象灌进知识库。
const maxURLRedirects = 3

// 测试接缝：httptest 监听 127.0.0.1，而 urlguard 按设计拒绝环回地址，单测必须能替换
// 校验器/传输。生产路径固定使用 urlguard 守卫，不读取任何环境变量。
var (
	validateFetchURL  = validateURL
	urlFetchTransport = func() http.RoundTripper { return urlguard.GuardedTransport() }
)

// newURLFetchClient 构造 URL 导入专用客户端：守卫传输 + 同 host 重定向策略。
func newURLFetchClient() *http.Client {
	return &http.Client{
		Timeout:   30 * time.Second,
		Transport: urlFetchTransport(),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxURLRedirects {
				return fmt.Errorf("重定向次数过多（上限 %d 次）", maxURLRedirects)
			}
			// 跨 host（含端口）重定向终止；同 host 的下一跳仍由拨号期 Control 复校。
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

// checkURLContentType 文本类 Content-Type 白名单；空串表示由调用方按正文嗅探。
func checkURLContentType(raw string) error {
	if raw == "" {
		return nil
	}
	mediaType, _, err := mime.ParseMediaType(raw)
	if err != nil {
		return fmt.Errorf("URL Content-Type 非法: %q", raw)
	}
	if strings.HasPrefix(mediaType, "text/") {
		return nil
	}
	switch mediaType {
	case "application/json", "application/xml", "application/xhtml+xml",
		"application/rss+xml", "application/atom+xml":
		return nil
	}
	if strings.HasSuffix(mediaType, "+json") || strings.HasSuffix(mediaType, "+xml") {
		return nil
	}
	return fmt.Errorf("URL 内容类型不支持: %s（仅接受文本类）", mediaType)
}

// fetchURLText 抓取 URL 正文（守卫客户端 + 大小上限 + 内容类型校验）。
func fetchURLText(ctx context.Context, rawURL string) (string, error) {
	if err := validateFetchURL(rawURL); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", fmt.Errorf("URL 非法: %w", err)
	}
	resp, err := newURLFetchClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("抓取 URL 失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("URL 返回错误状态: %d", resp.StatusCode)
	}
	limit := MaxUploadFileSize()
	if resp.ContentLength > limit {
		return "", fmt.Errorf("响应体超过大小上限 %d MB", limit>>20)
	}
	headerCT := resp.Header.Get("Content-Type")
	if err := checkURLContentType(headerCT); err != nil {
		return "", err
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return "", fmt.Errorf("读取响应失败: %w", err)
	}
	if int64(len(body)) > limit {
		return "", fmt.Errorf("响应体超过大小上限 %d MB", limit>>20)
	}
	if headerCT == "" {
		// 服务端未声明类型时不放行任意字节：按嗅探结果再校验一次。
		if err := checkURLContentType(http.DetectContentType(body)); err != nil {
			return "", err
		}
	}
	return string(body), nil
}

func metaToJSON(m map[string]any) string {
	if len(m) == 0 {
		return "{}"
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func (s *KnowledgeService) importUploadedFile(ctx context.Context, req *ImportRequest, product *model.RagProduct, productNumericID string) (*model.KnowledgeDocument, error) {
	if req.File == nil || req.FileHeader == nil {
		return nil, errors.New("文件不能为空")
	}
	if req.FileHeader.Size > MaxUploadFileSize() {
		return nil, fmt.Errorf("文件过大: %d 字节, 上限 %d MB", req.FileHeader.Size, MaxUploadFileSize()>>20)
	}
	ext := strings.ToLower(filepath.Ext(req.FileHeader.Filename))
	allowed := map[string]bool{".pdf": true, ".docx": true, ".doc": true, ".txt": true, ".md": true, ".html": true, ".json": true, ".csv": true}
	if !allowed[ext] {
		return nil, fmt.Errorf("不支持的文件类型: %s", ext)
	}

	uploadBase, _, _ := storage.LocalSource()
	// 租户分域：与 LocalDriver 同一个前缀函数；off 模式为空串（路径不变）
	uploadDir := filepath.Join(uploadBase, storage.TenantPathPrefix(ctx), "knowledge", req.ProductID, time.Now().Format("20060102"))
	if err := os.MkdirAll(uploadDir, 0755); err != nil {
		return nil, fmt.Errorf("创建上传目录失败: %w", err)
	}
	filename := uuid.New().String() + ext
	filePath := filepath.Join(uploadDir, filename)
	dst, err := os.Create(filePath)
	if err != nil {
		return nil, fmt.Errorf("创建文件失败: %w", err)
	}
	defer func() { _ = dst.Close() }()

	size, err := io.Copy(dst, io.LimitReader(req.File, MaxUploadFileSize()+1))
	if err != nil {
		_ = os.Remove(filePath)
		return nil, fmt.Errorf("写入文件失败: %w", err)
	}
	if size > MaxUploadFileSize() {
		_ = os.Remove(filePath)
		return nil, fmt.Errorf("文件超过大小上限 %d MB", MaxUploadFileSize()>>20)
	}
	if err := dst.Close(); err != nil {
		_ = os.Remove(filePath)
		return nil, fmt.Errorf("写入文件失败: %w", err)
	}

	title := req.Title
	if title == "" {
		title = strings.TrimSuffix(req.FileHeader.Filename, ext)
	}

	tagsJSON, _ := json.Marshal(req.Tags)
	doc := &model.KnowledgeDocument{

		ProductID:   productNumericID,
		SourceType:  req.SourceType,
		SourceRef:   req.SourceRef,
		Title:       title,
		FileName:    req.FileHeader.Filename,
		FilePath:    filePath,
		FileType:    ext,
		FileSize:    size,
		MimeType:    getMimeType(ext),
		EmbedStatus: model.EmbedStatusPending,
		Category:    req.Category,
		Tags:        string(tagsJSON),
		Metadata:    metaToJSON(req.Metadata),
		Status:      1,
	}
	if err := s.docRepo.Create(ctx, doc); err != nil {
		_ = os.Remove(filePath)
		return nil, fmt.Errorf("保存文档记录失败: %w", err)
	}
	return doc, nil
}

func (s *KnowledgeService) importText(ctx context.Context, req *ImportRequest, product *model.RagProduct, productNumericID string) (*model.KnowledgeDocument, error) {
	if strings.TrimSpace(req.Content) == "" {
		return nil, errors.New("内容不能为空")
	}
	if req.Title == "" {
		req.Title = "未命名文档_" + time.Now().Format("20060102150405")
	}
	tagsJSON, _ := json.Marshal(req.Tags)
	textBase, _, _ := storage.LocalSource()
	// 租户分域：与 LocalDriver 同一个前缀函数；off 模式为空串（路径不变）
	tmpDir := filepath.Join(textBase, storage.TenantPathPrefix(ctx), "knowledge-text", req.ProductID, time.Now().Format("20060102"))
	if err := os.MkdirAll(tmpDir, 0755); err != nil {
		return nil, fmt.Errorf("创建目录失败: %w", err)
	}
	textFile := filepath.Join(tmpDir, uuid.New().String()+".txt")
	if err := os.WriteFile(textFile, []byte(req.Content), 0644); err != nil {
		return nil, fmt.Errorf("写入文本失败: %w", err)
	}
	doc := &model.KnowledgeDocument{

		ProductID:   productNumericID,
		SourceType:  req.SourceType,
		SourceRef:   req.SourceRef,
		Title:       req.Title,
		FileName:    req.Title + ".txt",
		FilePath:    textFile,
		FileType:    ".txt",
		FileSize:    int64(len(req.Content)),
		MimeType:    "text/plain",
		EmbedStatus: model.EmbedStatusPending,
		Category:    req.Category,
		Tags:        string(tagsJSON),
		Metadata:    metaToJSON(req.Metadata),
		Status:      1,
	}
	if err := s.docRepo.Create(ctx, doc); err != nil {
		_ = os.Remove(textFile)
		return nil, fmt.Errorf("保存文档记录失败: %w", err)
	}
	return doc, nil
}

func (s *KnowledgeService) importFromURL(ctx context.Context, req *ImportRequest, product *model.RagProduct, productNumericID string) (*model.KnowledgeDocument, error) {
	if req.SourceRef == "" {
		return nil, errors.New("URL 不能为空")
	}
	// F-S064-01：抓取走守卫客户端（校验期 + 重定向 + 拨号期三层），并限制体积/类型。
	content, err := fetchURLText(ctx, req.SourceRef)
	if err != nil {
		return nil, err
	}
	content = stripHTML(content)

	title := req.Title
	if title == "" {
		title = filepath.Base(req.SourceRef)
		if idx := strings.Index(title, "?"); idx > 0 {
			title = title[:idx]
		}
	}
	tagsJSON, _ := json.Marshal(req.Tags)
	urlBase, _, _ := storage.LocalSource()
	// 租户分域：与 LocalDriver 同一个前缀函数；off 模式为空串（路径不变）
	tmpDir := filepath.Join(urlBase, storage.TenantPathPrefix(ctx), "knowledge-url", req.ProductID, time.Now().Format("20060102"))
	if err := os.MkdirAll(tmpDir, 0755); err != nil {
		return nil, fmt.Errorf("创建目录失败: %w", err)
	}
	textFile := filepath.Join(tmpDir, uuid.New().String()+".html")
	if err := os.WriteFile(textFile, []byte(content), 0644); err != nil {
		return nil, fmt.Errorf("写入URL内容失败: %w", err)
	}
	doc := &model.KnowledgeDocument{

		ProductID:   productNumericID,
		SourceType:  model.SourceTypeURL,
		SourceRef:   req.SourceRef,
		Title:       title,
		FileName:    title + ".html",
		FilePath:    textFile,
		FileType:    ".html",
		FileSize:    int64(len(content)),
		MimeType:    "text/html",
		EmbedStatus: model.EmbedStatusPending,
		Category:    req.Category,
		Tags:        string(tagsJSON),
		Metadata:    metaToJSON(req.Metadata),
		Status:      1,
	}
	if err := s.docRepo.Create(ctx, doc); err != nil {
		_ = os.Remove(textFile)
		return nil, fmt.Errorf("保存文档记录失败: %w", err)
	}
	return doc, nil
}
