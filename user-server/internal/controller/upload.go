package controller

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/urlguard"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
	"hivemtk-user/internal/storage"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// 文件上传配置
const (
	MaxUploadSize = 10 * 1024 * 1024
)

var allowedExtensions = map[string][]string{
	"image": {".jpg", ".jpeg", ".png", ".gif", ".webp"},
	"doc":   {".pdf", ".doc", ".docx"},
}

var dangerousExtensions = map[string]bool{
	".exe": true, ".bat": true, ".cmd": true, ".sh": true,
	".php": true, ".jsp": true, ".asp": true, ".aspx": true,
	".cgi": true, ".pl": true, ".py": true, ".rb": true,
	".jar": true, ".war": true, ".com": true, ".pif": true,
	".msi": true, ".scr": true, ".vbs": true, ".wsf": true,
	".hta": true, ".cpl": true, ".reg": true, ".dll": true,
	".drv": true, ".sys": true, ".lnk": true, ".inf": true,
}

// fileMagicNumbers 把 magic 映射到**该 magic 的规范扩展名**：一个字节前缀只能命中一个键。
// 曾把同一段 ZIP magic 同时挂在 .zip/.docx/.xlsx/.pptx 四个键上（另加 .jpg/.jpeg），
// 而 map 遍历顺序随机 ⇒ 上传 .xlsx 时可能检成 ".docx"，两边都不等、isZipBasedFormat 也救不了，
// 同一个文件随机 400（实测）。zip 家族统一检成 ".zip"，
// 由 isZipBasedFormat 放行 Office 扩展名；jpg/jpeg 的等价交给 extensionsMatch。
var fileMagicNumbers = map[string][][]byte{
	".jpg":  {{0xFF, 0xD8, 0xFF}},
	".png":  {{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}},
	".gif":  {{0x47, 0x49, 0x46, 0x38, 0x37, 0x61}, {0x47, 0x49, 0x46, 0x38, 0x39, 0x61}},
	".webp": {{0x52, 0x49, 0x46, 0x46}},
	".pdf":  {{0x25, 0x50, 0x44, 0x46}},
	".zip":  {{0x50, 0x4B, 0x03, 0x04}, {0x50, 0x4B, 0x05, 0x06}, {0x50, 0x4B, 0x07, 0x08}},
	".rar":  {{0x52, 0x61, 0x72, 0x21, 0x1A, 0x07, 0x00}, {0x52, 0x61, 0x72, 0x21, 0x1A, 0x07, 0x01, 0x00}},
	".mp4":  {{0x00, 0x00, 0x00, 0x18, 0x66, 0x74, 0x79, 0x70}, {0x00, 0x00, 0x00, 0x1C, 0x66, 0x74, 0x79, 0x70}},
	".mov":  {{0x00, 0x00, 0x00, 0x14, 0x66, 0x74, 0x79, 0x70}},
}

// UploadConfig 上传配置
type UploadConfig struct {
	MaxSize          int64
	AllowedTypes     string
	EnableVirusScan  bool
	VirusScanURL     string
	CheckMagicNumber bool
}

var DefaultUploadConfig = UploadConfig{
	MaxSize:          MaxUploadSize,
	AllowedTypes:     "image/jpeg,image/jpg,image/png,image/gif,image/webp,application/pdf,application/msword,application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	EnableVirusScan:  false,
	VirusScanURL:     "",
	CheckMagicNumber: true,
}

// resolveMaxUploadBytes 是"从 system_config 兼容列取上传上限"的取值口，做成包级变量是为了能打桩。
// 优先级链里有两个变量值（参数中心与兼容列），真去造 DB 记录会把用例绑死在 fixture 上；
// 而且这条链恰恰是最容易改错顺序的地方，必须能单独测。
var resolveMaxUploadBytes = func(ctx context.Context) int64 {
	return service.NewSystemConfigService().ResolveUploadMaxBytes(ctx)
}

// mbToBytes 把 MB 换算成字节。非正数原样返回 0 —— 「0 = 未配置 / 不覆盖」是本链
// 上下游共用的哨兵值，混进换算会让 0 变成 0 字节（把所有上传打死）。
func mbToBytes(mb int) int64 {
	if mb <= 0 {
		return 0
	}
	return int64(mb) * 1024 * 1024
}

// resolveUploadParamMaxBytes 是"从参数中心取上传上限（MB 换算成字节）"的取值口，同样可打桩。
//
// 默认实现读 misc.upload_max_size_mb —— 该键默认值就是 0，语义是「不覆盖，沿用下游」，
// 与 ResolveUploadMaxBytes 的「库里没读到值」同源，两处约定必须一致：
// 一个把 0 当"未读到"，另一个就不能把 0 当"0 字节"。
var resolveUploadParamMaxBytes = func(ctx context.Context) int64 {
	return mbToBytes(service.GlobalConfigParam().GetInt(ctx, "misc", "upload_max_size_mb", 0))
}

// resolveUploadVirusScanEnabled / resolveUploadVirusScanURL 是病毒扫描配置的取值口，
// 与 resolveMaxUploadBytes 同款包级变量：测试要能分别钉住「开了但没配 URL」
// 「扫描器不可达」两种 fail-open 形态，而不必去造参数中心的 DB 记录。
var resolveUploadVirusScanEnabled = func(ctx context.Context) bool {
	return service.GlobalConfigParam().GetBool(ctx, "misc", "upload_virus_scan_enabled", false)
}

var resolveUploadVirusScanURL = func(ctx context.Context) string {
	return service.GlobalConfigParam().GetString(ctx, "misc", "upload_virus_scan_url", "")
}

// 扫描器出站防线本身是生产安全边界（SSRF），不因测试放开；测试通过这两个
// 包级变量模拟「已通过校验的扫描器」与本地 mock 客户端。
var validateUploadVirusScanURL = urlguard.ValidatePublicHTTPURL

var newUploadVirusScanHTTPClient = func() *http.Client {
	return &http.Client{
		Timeout:   10 * time.Second,
		Transport: urlguard.GuardedTransport(),
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// resolveUploadMaxSize 定出本次上传真正生效的上限（字节）。
// 优先级：env UPLOAD_MAX_SIZE > 参数中心 misc.upload_max_size_mb
//
//	> 兼容列 system_config.max_upload_size_mb > 代码兜底 10MB。
//
// env 排第一是既有行为（容器化部署靠它临时覆盖），保持不动。
// 参数中心这层是统一入口：「系统配置」页的上传上限语义是站级配置、覆盖面窄，
// 且改了不起作用（上传链路一处都不读）；放进参数中心后与其它阈值同一张脸。
// 兼容列继续保留为第二顺位：存量站点已经在那儿调过值，不能因为新键一上线就把它顶掉。
// 代码兜底 10MB 必须保留：没有配置行的存量站点不能因为这次接线就突然放宽 5 倍。
func resolveUploadMaxSize(ctx context.Context) int64 {
	if envMaxSize := os.Getenv("UPLOAD_MAX_SIZE"); envMaxSize != "" {
		if size := parseInt64(envMaxSize); size > 0 {
			return size
		}
	}
	if size := resolveUploadParamMaxBytes(ctx); size > 0 {
		return size
	}
	if size := resolveMaxUploadBytes(ctx); size > 0 {
		return size
	}
	return MaxUploadSize
}

// UploadFile 文件上传 - 安全加固版本
func UploadFile(ctx *gin.Context) {
	config := DefaultUploadConfig
	config.MaxSize = resolveUploadMaxSize(ctx)

	// SaaS 配置面改造（B5，2026-11-17）：UPLOAD_VIRUS_SCAN / VIRUS_SCAN_URL 环境变量退役，
	// 入参数中心 misc 组（upload_virus_scan_enabled / upload_virus_scan_url）。
	if resolveUploadVirusScanEnabled(ctx) {
		config.EnableVirusScan = true
	}
	if virusURL := resolveUploadVirusScanURL(ctx); virusURL != "" {
		config.VirusScanURL = virusURL
		config.EnableVirusScan = true
	}

	// 多租户 on 模式下病毒扫描必须开启，否则拒绝上传（D-04）。
	if tenant.IsMultiTenant() && !config.EnableVirusScan {
		response.Error(ctx, http.StatusServiceUnavailable, "多租户模式下未配置病毒扫描，拒绝上传")
		return
	}
	// 「开关开了但没有扫描服务地址」不等于「扫描通过」：旧实现会直接跳过扫描，
	// 仍在响应里回 virus_clean=true。这里一律 fail-closed（F-S032-04）。
	if config.EnableVirusScan && strings.TrimSpace(config.VirusScanURL) == "" {
		response.Error(ctx, http.StatusServiceUnavailable, "病毒扫描已启用但未配置扫描服务地址，拒绝上传")
		return
	}

	if err := ctx.Request.ParseMultipartForm(config.MaxSize); err != nil {
		response.Error(ctx, http.StatusBadRequest, "文件大小超出限制")
		return
	}

	file, header, err := ctx.Request.FormFile("file")
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "获取上传文件失败")
		return
	}
	defer func() { _ = file.Close() }()

	if header.Size > config.MaxSize {
		response.Error(ctx, http.StatusBadRequest, fmt.Sprintf("文件大小超出限制，最大允许 %dMB", config.MaxSize/1024/1024))
		return
	}

	fileBuffer := bytes.NewBuffer(nil)
	if _, err := io.Copy(fileBuffer, file); err != nil {
		response.ErrorFromDB(ctx, err, "读取文件失败")
		return
	}
	fileBytes := fileBuffer.Bytes()

	originalExt := strings.ToLower(filepath.Ext(header.Filename))
	if !isValidExtension(originalExt) {
		response.Error(ctx, http.StatusBadRequest, "不支持的文件类型："+originalExt)
		return
	}

	if dangerousExtensions[originalExt] {
		response.Error(ctx, http.StatusBadRequest, "禁止上传可执行文件或脚本文件")
		return
	}

	actualExt := detectFileTypeByMagicNumber(fileBytes)
	if config.CheckMagicNumber && actualExt != "" && !extensionsMatch(actualExt, originalExt) {
		if !isZipBasedFormat(actualExt, originalExt) {
			response.Error(ctx, http.StatusBadRequest, "文件类型与内容不匹配，可能为伪造文件")
			return
		}
	}

	if originalExt == ".svg" {
		response.Error(ctx, http.StatusBadRequest, "不支持上传 SVG 文件（存储型 XSS 风险），请转换为 PNG/JPG 后重试")
		return
	}

	detectedMime := detectMimeType(fileBytes)

	if detectedMime == "application/zip" && isOfficeDocument(originalExt) {
		detectedMime = extToMIME(originalExt)
	}
	if !isAllowedMimeType(detectedMime, config.AllowedTypes) {
		response.Error(ctx, http.StatusBadRequest, "不允许上传此类型的文件："+detectedMime)
		return
	}

	virusScanned := false
	virusClean := true
	if config.EnableVirusScan {
		virusScanned, virusClean = scanUploadedFileForVirus(fileBytes, config.VirusScanURL)
		if !virusScanned {
			// 扫描器不可达/返回不可判定结果 ⇒ 拒绝，绝不把「没扫」当「干净」。
			response.Error(ctx, http.StatusServiceUnavailable, "病毒扫描服务不可用，已拒绝上传")
			return
		}
		if !virusClean {
			response.Error(ctx, http.StatusBadRequest, "文件可能包含病毒，已拒绝上传")
			return
		}
	}

	baseDir, publicURLPrefix, uploadFolder := storage.LocalSource()
	driver := storage.NewLocalDriver(baseDir, publicURLPrefix)

	// 必须传 ctx.Request.Context() 而不是 *gin.Context：gin 的 Context.Value 只有在
	// Engine.ContextWithFallback=true 时才回落到 Request.Context()（本进程没开），
	// 直接把 gin.Context 当 context.Context 传下去，租户绑定（tenant.WithTenantID）
	// 读不到 ⇒ on 模式下落盘路径丢 tenant_<id>/ 前缀、PublicURL 也签不出 ?s=，
	// 上传成功但 URL 一访问就 404（私域单租户无前缀，所以 off 模式看不出来）。
	fileCtx := ctx.Request.Context()
	publicURL, _, err := driver.UploadReader(fileCtx, bytes.NewReader(fileBytes), header.Size, uploadFolder, header.Filename)
	if err != nil {
		response.ErrorFromDB(ctx, err, "保存文件失败")
		return
	}
	fileURL := publicURL
	fileType := getFileType(originalExt)

	response.Success(ctx, gin.H{
		"url":           fileURL,
		"filename":      header.Filename,
		"size":          header.Size,
		"mime_type":     detectedMime,
		"extension":     originalExt,
		"file_type":     fileType,
		"virus_scanned": virusScanned,
		"virus_clean":   virusClean,
	}, "上传成功")
}

func isValidExtension(ext string) bool {
	ext = strings.ToLower(ext)
	for _, extensions := range allowedExtensions {
		for _, allowed := range extensions {
			if ext == allowed {
				return true
			}
		}
	}
	return false
}

func detectFileTypeByMagicNumber(data []byte) string {
	if len(data) == 0 {
		return ""
	}

	for ext, magicNumbers := range fileMagicNumbers {
		for _, magic := range magicNumbers {
			if len(data) >= len(magic) && bytes.HasPrefix(data, magic) {
				if ext == ".webp" {
					if len(data) >= 12 && string(data[8:12]) == "WEBP" {
						return ".webp"
					}
					continue
				}
				return ext
			}
		}
	}
	return ""
}

func detectMimeType(data []byte) string {
	if len(data) == 0 {
		return "application/octet-stream"
	}

	if bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}) {
		return "image/jpeg"
	}
	if bytes.HasPrefix(data, []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}) {
		return "image/png"
	}
	if bytes.HasPrefix(data, []byte{0x47, 0x49, 0x46}) {
		return "image/gif"
	}
	if bytes.HasPrefix(data, []byte{0x25, 0x50, 0x44, 0x46}) {
		return "application/pdf"
	}
	if bytes.HasPrefix(data, []byte{0x50, 0x4B, 0x03, 0x04}) {
		return "application/zip"
	}
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return "image/webp"
	}

	return "application/octet-stream"
}

func isAllowedMimeType(mimeType, allowedTypes string) bool {
	if allowedTypes == "" {
		return true
	}

	allowed := strings.Split(allowedTypes, ",")
	for _, t := range allowed {
		if strings.TrimSpace(t) == mimeType {
			return true
		}
	}
	return false
}

func isOfficeDocument(ext string) bool {
	officeExts := map[string]bool{
		".docx": true, ".xlsx": true, ".pptx": true,
	}
	return officeExts[strings.ToLower(ext)]
}

func extToMIME(ext string) string {
	ext = strings.ToLower(ext)
	switch ext {
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case ".pptx":
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	case ".doc":
		return "application/msword"
	case ".pdf":
		return "application/pdf"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}

func extensionsMatch(a, b string) bool {
	a = strings.ToLower(a)
	b = strings.ToLower(b)
	if a == b {
		return true
	}
	if (a == ".jpg" && b == ".jpeg") || (a == ".jpeg" && b == ".jpg") {
		return true
	}
	return false
}

func isZipBasedFormat(detectedExt, originalExt string) bool {
	if detectedExt == ".zip" && isOfficeDocument(originalExt) {
		return true
	}
	return false
}

func getFileType(ext string) string {
	ext = strings.ToLower(ext)
	for fileType, extensions := range allowedExtensions {
		for _, e := range extensions {
			if ext == e {
				return fileType
			}
		}
	}
	return "other"
}

// scanUploadedFileForVirus 是 UploadFile 调用扫描器的唯一出口，做成包级变量
// 便于用例稳定复现「扫描器不可达」而不依赖真实网络。
var scanUploadedFileForVirus = scanFileForVirus

// scanFileForVirus 调用外部病毒扫描服务。
//
// 返回 scanned=false 表示「没有拿到有效判定」（网络错误、构造请求失败、
// 非 200 且响应体不含 clean/ok），调用方必须按 fail-closed 拒绝上传；
// 旧实现在这些分支返回 (false, true)，等价于扫描器一宕机就全部放行。
//
// F-S079-02：scanURL 来自可被租户 admin 改写的参数中心（misc.upload_virus_scan_url）。
// 配置期已校验，这里再复校一次（存量行可能绕过校验），并改用拨号期复校、
// 不跟随重定向、响应体封顶的客户端——不能在扫描器这一跳把内网打通。
func scanFileForVirus(fileData []byte, scanURL string) (scanned bool, clean bool) {
	if err := validateUploadVirusScanURL(scanURL); err != nil {
		logger.Warnf("[upload] 病毒扫描地址未通过出站校验，按扫描不可用处理: %v", err)
		return false, false
	}
	req, err := http.NewRequest("POST", scanURL, bytes.NewReader(fileData))
	if err != nil {
		return false, false
	}
	req.Header.Set("Content-Type", "application/octet-stream")

	client := newUploadVirusScanHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return false, false
	}
	defer func() { _ = resp.Body.Close() }()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	if resp.StatusCode == http.StatusOK {
		return true, true
	}

	responseStr := strings.ToLower(string(body))
	if strings.Contains(responseStr, "clean") ||
		strings.Contains(responseStr, "ok") {
		return true, true
	}

	// 非 200 且没有可识别的判定：这是「扫描不可用」，不是「发现病毒」。
	return false, false
}

func parseInt64(s string) int64 {
	var result int64
	// 解析失败时返回 0 是本辅助函数的既定契约，故忽略 Sscanf 错误。
	_, _ = fmt.Sscanf(s, "%d", &result)
	return result
}

// ScanFileContent 对外提供的文件扫描接口（用于上传后扫描）
func ScanFileContent(filePath string) (bool, error) {
	dangerousPatterns := []string{
		`<\?php`, `<%`, `<script`, `javascript:`,
		`eval\(`, `exec\(`, `system\(`, `passthru\(`,
		`shell_exec`, `popen`, `proc_open`,
	}

	file, err := os.Open(filePath)
	if err != nil {
		return false, err
	}
	defer func() { _ = file.Close() }()

	reader := bufio.NewReader(file)
	buf := make([]byte, 32*1024)

	for {
		n, err := reader.Read(buf)
		if err != nil && err != io.EOF {
			return false, err
		}
		if n == 0 {
			break
		}

		content := string(buf[:n])
		for _, pattern := range dangerousPatterns {
			if matched, _ := regexp.MatchString(pattern, content); matched {
				return false, fmt.Errorf("检测到危险内容：%s", pattern)
			}
		}
	}

	return true, nil
}
