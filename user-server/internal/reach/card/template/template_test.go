package template

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	cardpkg "hivemtk-user/internal/reach/card"
)

func TestCardTemplateData(t *testing.T) {
	data := CardTemplateData{
		Title:       "Test Title",
		Description: "Test Description",
		ImageURL:    "https://example.com/image.jpg",
		RedirectURL: "https://example.com/redirect",
	}

	if data.Title != "Test Title" {
		t.Errorf("Expected Title 'Test Title', got %s", data.Title)
	}
	if data.Description != "Test Description" {
		t.Errorf("Expected Description 'Test Description', got %s", data.Description)
	}
}

func TestLiveCodeTemplateData(t *testing.T) {
	data := LiveCodeTemplateData{
		ID:          "123",
		Title:       "Test Title",
		Description: "Test Description",
		ImageURL:    "https://example.com/image.jpg",
		EntryURL:    "https://example.com/entry",
		LandingURL:  "https://example.com/landing",
		ShowStats:   true,
		ShowQR:      true,
		TotalClicks: 100,
		TodayClicks: 10,
		QRCount:     5,
		QRImageURL:  "https://example.com/qr.jpg",
	}

	if data.ID != "123" {
		t.Errorf("Expected ID '123', got %s", data.ID)
	}
	if data.TotalClicks != 100 {
		t.Errorf("Expected TotalClicks 100, got %d", data.TotalClicks)
	}
}

func TestNewTemplateService(t *testing.T) {
	service := NewTemplateService("/tmp/templates")
	if service == nil {
		t.Fatal("NewTemplateService returned nil")
	}
	if service.templateDir != "/tmp/templates" {
		t.Errorf("Expected templateDir '/tmp/templates', got %s", service.templateDir)
	}
}

func TestTemplateService_GenerateDouyinCardPage(t *testing.T) {
	tempDir := t.TempDir()
	tmplContent := `<html><body><h1>{{.Title}}</h1><p>{{.Description}}</p></body></html>`
	tmplPath := filepath.Join(tempDir, "douyin_card.html")
	err := os.WriteFile(tmplPath, []byte(tmplContent), 0644)
	if err != nil {
		t.Fatalf("Failed to create template file: %v", err)
	}

	service := NewTemplateService(tempDir)
	data := &CardTemplateData{
		Title:       "Test Title",
		Description: "Test Description",
	}

	result, err := service.GenerateDouyinCardPage(data)
	if err != nil {
		t.Fatalf("GenerateDouyinCardPage failed: %v", err)
	}

	if !strings.Contains(result, "Test Title") {
		t.Error("Expected result to contain 'Test Title'")
	}
	if !strings.Contains(result, "Test Description") {
		t.Error("Expected result to contain 'Test Description'")
	}
}

func TestTemplateService_GenerateDouyinCardPage_NonExistentTemplate(t *testing.T) {
	tempDir := t.TempDir()
	service := NewTemplateService(tempDir)
	data := &CardTemplateData{
		Title: "Test Title",
	}

	_, err := service.GenerateDouyinCardPage(data)
	if err == nil {
		t.Error("Expected error for non-existent template")
	}
}

func TestTemplateService_GenerateLiveCodePage(t *testing.T) {
	tempDir := t.TempDir()
	tmplContent := `<html><body><h1>{{.Title}}</h1><p>{{.Description}}</p><p>Total: {{.TotalClicks}}</p></body></html>`
	tmplPath := filepath.Join(tempDir, "live_code.html")
	err := os.WriteFile(tmplPath, []byte(tmplContent), 0644)
	if err != nil {
		t.Fatalf("Failed to create template file: %v", err)
	}

	service := NewTemplateService(tempDir)
	data := &LiveCodeTemplateData{
		Title:       "Test Title",
		Description: "Test Description",
		TotalClicks: 100,
	}

	result, err := service.GenerateLiveCodePage(data)
	if err != nil {
		t.Fatalf("GenerateLiveCodePage failed: %v", err)
	}

	if !strings.Contains(result, "Test Title") {
		t.Error("Expected result to contain 'Test Title'")
	}
	if !strings.Contains(result, "Total: 100") {
		t.Error("Expected result to contain 'Total: 100'")
	}
}

// 活码页是公开入口，磁盘模板缺失时必须回落到编译期内嵌副本，而不是 500。
func TestTemplateService_GenerateLiveCodePage_FallsBackWhenDiskTemplateMissing(t *testing.T) {
	tempDir := t.TempDir()
	service := NewTemplateService(tempDir)
	data := &LiveCodeTemplateData{
		Title: "Test Title",
	}

	result, err := service.GenerateLiveCodePage(data)
	if err != nil {
		t.Fatalf("expected embedded fallback, got error: %v", err)
	}
	if !strings.Contains(result, "Test Title") {
		t.Error("Expected embedded result to contain 'Test Title'")
	}
}

func TestTemplateService_GenerateXiaohongshuCardPage(t *testing.T) {
	tempDir := t.TempDir()
	tmplContent := `<html><body><h1>{{.Title}}</h1></body></html>`
	tmplPath := filepath.Join(tempDir, "xiaohongshu_card.html")
	err := os.WriteFile(tmplPath, []byte(tmplContent), 0644)
	if err != nil {
		t.Fatalf("Failed to create template file: %v", err)
	}

	service := NewTemplateService(tempDir)
	data := &CardTemplateData{
		Title: "Test Title",
	}

	result, err := service.GenerateXiaohongshuCardPage(data)
	if err != nil {
		t.Fatalf("GenerateXiaohongshuCardPage failed: %v", err)
	}

	if !strings.Contains(result, "Test Title") {
		t.Error("Expected result to contain 'Test Title'")
	}
}

func TestTemplateService_GenerateKuaishouCardPage(t *testing.T) {
	tempDir := t.TempDir()
	tmplContent := `<html><body><h1>{{.Title}}</h1></body></html>`
	tmplPath := filepath.Join(tempDir, "kuaishou_card.html")
	err := os.WriteFile(tmplPath, []byte(tmplContent), 0644)
	if err != nil {
		t.Fatalf("Failed to create template file: %v", err)
	}

	service := NewTemplateService(tempDir)
	data := &CardTemplateData{
		Title: "Test Title",
	}

	result, err := service.GenerateKuaishouCardPage(data)
	if err != nil {
		t.Fatalf("GenerateKuaishouCardPage failed: %v", err)
	}

	if !strings.Contains(result, "Test Title") {
		t.Error("Expected result to contain 'Test Title'")
	}
}

func TestTemplateService_RenderXianyuCard(t *testing.T) {
	tempDir := t.TempDir()
	tmplContent := `<html><body><h1>{{.Title}}</h1></body></html>`
	tmplPath := filepath.Join(tempDir, "xianyu_card.html")
	err := os.WriteFile(tmplPath, []byte(tmplContent), 0644)
	if err != nil {
		t.Fatalf("Failed to create template file: %v", err)
	}

	service := NewTemplateService(tempDir)
	card := &XianyuCardPageData{
		ID:    1,
		Title: "Test Card Title",
	}

	result, err := service.RenderXianyuCard(card)
	if err != nil {
		t.Fatalf("RenderXianyuCard failed: %v", err)
	}

	if !strings.Contains(result, "Test Card Title") {
		t.Error("Expected result to contain 'Test Card Title'")
	}
}

func TestTemplateService_RenderXianyuCard_NonExistentTemplate(t *testing.T) {
	tempDir := t.TempDir()
	service := NewTemplateService(tempDir)
	card := &XianyuCardPageData{
		ID:    1,
		Title: "Test Card Title",
	}

	_, err := service.RenderXianyuCard(card)
	if err == nil {
		t.Error("Expected error for non-existent template")
	}
}

// Test template execution error
func TestTemplateService_ExecuteError(t *testing.T) {
	tempDir := t.TempDir()
	tmplContent := `<html><body><h1>{{.InvalidField}}</h1></body></html>`
	tmplPath := filepath.Join(tempDir, "douyin_card.html")
	err := os.WriteFile(tmplPath, []byte(tmplContent), 0644)
	if err != nil {
		t.Fatalf("Failed to create template file: %v", err)
	}

	service := NewTemplateService(tempDir)
	data := &CardTemplateData{
		Title: "Test Title",
	}

	_, err = service.GenerateDouyinCardPage(data)
	if err == nil {
		t.Error("Expected error for template execution error")
	}
}

// TestTemplateService_GenerateLiveCodePage_AllFields tests all fields in LiveCodeTemplateData
func TestTemplateService_GenerateLiveCodePage_AllFields(t *testing.T) {
	tempDir := t.TempDir()
	tmplContent := `
<html>
<body>
<h1>{{.ID}}</h1>
<h2>{{.Title}}</h2>
<p>{{.Description}}</p>
<img src="{{.ImageURL}}"/>
<a href="{{.EntryURL}}">Entry</a>
<a href="{{.LandingURL}}">Landing</a>
{{if .ShowStats}}Stats{{end}}
{{if .ShowQR}}QR{{end}}
Total: {{.TotalClicks}}
Today: {{.TodayClicks}}
QR Count: {{.QRCount}}
<img src="{{.QRImageURL}}"/>
</body>
</html>`
	tmplPath := filepath.Join(tempDir, "live_code.html")
	err := os.WriteFile(tmplPath, []byte(tmplContent), 0644)
	if err != nil {
		t.Fatalf("Failed to create template file: %v", err)
	}

	service := NewTemplateService(tempDir)
	data := &LiveCodeTemplateData{
		ID:          "test-id-123",
		Title:       "Live Code Title",
		Description: "Live Code Description",
		ImageURL:    "https://example.com/image.jpg",
		EntryURL:    "https://example.com/entry",
		LandingURL:  "https://example.com/landing",
		ShowStats:   true,
		ShowQR:      true,
		TotalClicks: 1000,
		TodayClicks: 50,
		QRCount:     10,
		QRImageURL:  "https://example.com/qr.jpg",
	}

	result, err := service.GenerateLiveCodePage(data)
	if err != nil {
		t.Fatalf("GenerateLiveCodePage failed: %v", err)
	}

	expectedStrings := []string{
		"test-id-123",
		"Live Code Title",
		"Live Code Description",
		"https://example.com/image.jpg",
		"https://example.com/entry",
		"https://example.com/landing",
		"Stats",
		"QR",
		"1000",
		"50",
		"10",
		"https://example.com/qr.jpg",
	}

	for _, expected := range expectedStrings {
		if !strings.Contains(result, expected) {
			t.Errorf("Expected result to contain '%s', but it doesn't", expected)
		}
	}
}

// TestTemplateService_GenerateXiaohongshuCardPage_AllFields tests all fields in CardTemplateData
func TestTemplateService_GenerateXiaohongshuCardPage_AllFields(t *testing.T) {
	tempDir := t.TempDir()
	tmplContent := `
<html>
<body>
<h1>{{.Title}}</h1>
<p>{{.Description}}</p>
<img src="{{.ImageURL}}"/>
<a href="{{.RedirectURL}}">Redirect</a>
</body>
</html>`
	tmplPath := filepath.Join(tempDir, "xiaohongshu_card.html")
	err := os.WriteFile(tmplPath, []byte(tmplContent), 0644)
	if err != nil {
		t.Fatalf("Failed to create template file: %v", err)
	}

	service := NewTemplateService(tempDir)
	data := &CardTemplateData{
		Title:       "XHS Title",
		Description: "XHS Description",
		ImageURL:    "https://example.com/xhs.jpg",
		RedirectURL: "https://example.com/xhs/redirect",
	}

	result, err := service.GenerateXiaohongshuCardPage(data)
	if err != nil {
		t.Fatalf("GenerateXiaohongshuCardPage failed: %v", err)
	}

	expectedStrings := []string{
		"XHS Title",
		"XHS Description",
		"https://example.com/xhs.jpg",
		"https://example.com/xhs/redirect",
	}

	for _, expected := range expectedStrings {
		if !strings.Contains(result, expected) {
			t.Errorf("Expected result to contain '%s', but it doesn't", expected)
		}
	}
}

// TestTemplateService_GenerateKuaishouCardPage_AllFields tests all fields in CardTemplateData
func TestTemplateService_GenerateKuaishouCardPage_AllFields(t *testing.T) {
	tempDir := t.TempDir()
	tmplContent := `
<html>
<body>
<h1>{{.Title}}</h1>
<p>{{.Description}}</p>
<img src="{{.ImageURL}}"/>
<a href="{{.RedirectURL}}">Redirect</a>
</body>
</html>`
	tmplPath := filepath.Join(tempDir, "kuaishou_card.html")
	err := os.WriteFile(tmplPath, []byte(tmplContent), 0644)
	if err != nil {
		t.Fatalf("Failed to create template file: %v", err)
	}

	service := NewTemplateService(tempDir)
	data := &CardTemplateData{
		Title:       "KS Title",
		Description: "KS Description",
		ImageURL:    "https://example.com/ks.jpg",
		RedirectURL: "https://example.com/ks/redirect",
	}

	result, err := service.GenerateKuaishouCardPage(data)
	if err != nil {
		t.Fatalf("GenerateKuaishouCardPage failed: %v", err)
	}

	expectedStrings := []string{
		"KS Title",
		"KS Description",
		"https://example.com/ks.jpg",
		"https://example.com/ks/redirect",
	}

	for _, expected := range expectedStrings {
		if !strings.Contains(result, expected) {
			t.Errorf("Expected result to contain '%s', but it doesn't", expected)
		}
	}
}

// TestTemplateService_RenderXianyuCard_AllFields tests all fields in xianyu card
func TestTemplateService_RenderXianyuCard_AllFields(t *testing.T) {
	tempDir := t.TempDir()
	tmplContent := `
<html>
<body>
<h1>{{.Title}}</h1>
<p>{{.Description}}</p>
<img src="{{.ImageURL}}"/>
<a href="{{.RedirectURL}}">Buy Now</a>
</body>
</html>`
	tmplPath := filepath.Join(tempDir, "xianyu_card.html")
	err := os.WriteFile(tmplPath, []byte(tmplContent), 0644)
	if err != nil {
		t.Fatalf("Failed to create template file: %v", err)
	}

	service := NewTemplateService(tempDir)
	card := &XianyuCardPageData{
		ID:          1,
		Title:       "Xianyu Item Title",
		Description: "Xianyu Item Description",
		ImageURL:    "https://example.com/xianyu.jpg",
		RedirectURL: "https://example.com/xianyu/buy",
	}

	result, err := service.RenderXianyuCard(card)
	if err != nil {
		t.Fatalf("RenderXianyuCard failed: %v", err)
	}

	expectedStrings := []string{
		"Xianyu Item Title",
		"Xianyu Item Description",
		"https://example.com/xianyu.jpg",
		"https://example.com/xianyu/buy",
	}

	for _, expected := range expectedStrings {
		if !strings.Contains(result, expected) {
			t.Errorf("Expected result to contain '%s', but it doesn't", expected)
		}
	}
}

// TestTemplateService_GenerateDouyinCardPage_AllFields tests all fields in CardTemplateData
func TestTemplateService_GenerateDouyinCardPage_AllFields(t *testing.T) {
	tempDir := t.TempDir()
	tmplContent := `
<html>
<body>
<h1>{{.Title}}</h1>
<p>{{.Description}}</p>
<img src="{{.ImageURL}}"/>
<a href="{{.RedirectURL}}">Watch Video</a>
</body>
</html>`
	tmplPath := filepath.Join(tempDir, "douyin_card.html")
	err := os.WriteFile(tmplPath, []byte(tmplContent), 0644)
	if err != nil {
		t.Fatalf("Failed to create template file: %v", err)
	}

	service := NewTemplateService(tempDir)
	data := &CardTemplateData{
		Title:       "Douyin Video Title",
		Description: "Douyin Video Description",
		ImageURL:    "https://example.com/douyin.jpg",
		RedirectURL: "https://example.com/douyin/watch",
	}

	result, err := service.GenerateDouyinCardPage(data)
	if err != nil {
		t.Fatalf("GenerateDouyinCardPage failed: %v", err)
	}

	expectedStrings := []string{
		"Douyin Video Title",
		"Douyin Video Description",
		"https://example.com/douyin.jpg",
		"https://example.com/douyin/watch",
	}

	for _, expected := range expectedStrings {
		if !strings.Contains(result, expected) {
			t.Errorf("Expected result to contain '%s', but it doesn't", expected)
		}
	}
}

// TestRenderXianyuCard_EmbedsReportToken 用仓库里的真实模板断言：
// 三条埋点 fetch 都带 X-Xianyu-Card-Token，且渲染时现场签发的凭证能按卡片 id 验签。
func TestRenderXianyuCard_EmbedsReportToken(t *testing.T) {
	// go test 的 CWD 就是本包目录，模板 xianyu_card.html 与测试文件同目录。
	service := NewTemplateService(".")

	html, err := service.RenderXianyuCard(&XianyuCardPageData{
		ID:    42,
		Title: "闲鱼卡片",
	})
	if err != nil {
		t.Fatalf("RenderXianyuCard failed: %v", err)
	}

	for _, action := range []string{"click", "share", "view"} {
		if !strings.Contains(html, "/api/xianyu/42/"+action) {
			t.Errorf("渲染结果里缺少 /api/xianyu/42/%s 上报地址", action)
		}
	}
	if got := strings.Count(html, "'X-Xianyu-Card-Token': XIANYU_CARD_TOKEN"); got != 3 {
		t.Errorf("三条上报口都应带 X-Xianyu-Card-Token，实际命中 %d 处", got)
	}

	m := regexp.MustCompile(`const XIANYU_CARD_TOKEN = '([^']+)'`).FindStringSubmatch(html)
	if len(m) != 2 {
		t.Fatalf("渲染结果里没找到 XIANYU_CARD_TOKEN：卡片页会不带凭证上报")
	}
	if err := cardpkg.VerifyXianyuReportToken(42, m[1]); err != nil {
		t.Errorf("渲染时签发的凭证验签失败: %v", err)
	}
	if err := cardpkg.VerifyXianyuReportToken(43, m[1]); err == nil {
		t.Error("凭证必须与卡片 id 绑定，42 的凭证不应通过 43 的校验")
	}
}

// TestRenderCardChatPage_XianyuEmbedsReportTracking N-1 方案 A·闲鱼相位：用户实际
// 打开的卡片页是 card_chat.html（RenderXianyuCard 零生产调用方），埋点必须落在这份
// 模板里才有数。断言：闲鱼渲染签发凭证、脚本只接 view/click 两个自然事件、凭证与
// 卡片 ID 绑定。
func TestRenderCardChatPage_XianyuEmbedsReportTracking(t *testing.T) {
	realTmpl, err := os.ReadFile("../../../template/card_chat.html")
	if err != nil {
		t.Fatalf("读取真实 card_chat.html 失败: %v", err)
	}
	tempDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tempDir, "card_chat.html"), realTmpl, 0644); err != nil {
		t.Fatalf("布置临时模板失败: %v", err)
	}
	service := NewTemplateService(tempDir)

	html, err := service.RenderCardChatPage("xianyu", 7, "标题", "描述", "https://img", "a,b", "https://base")
	if err != nil {
		t.Fatalf("RenderCardChatPage(xianyu) failed: %v", err)
	}
	if !strings.Contains(html, "X-Xianyu-Card-Token") {
		t.Error("闲鱼聊天页应带 X-Xianyu-Card-Token 上报头")
	}
	// 只有两个自然事件：打开=view、点 CTA=click；share 在本页没有触发点，不造假。
	if !strings.Contains(html, "report('view')") || !strings.Contains(html, "report('click')") {
		t.Error("埋点脚本应挂 view 与 click 两个事件")
	}
	if strings.Contains(html, "report('share')") {
		t.Error("本页没有分享入口，不应出现 share 上报")
	}

	m := regexp.MustCompile(`var TOKEN = '([^']+)'`).FindStringSubmatch(html)
	if len(m) != 2 {
		t.Fatalf("渲染结果里没找到 TOKEN：聊天页会不带凭证上报")
	}
	if err := cardpkg.VerifyXianyuReportToken(7, m[1]); err != nil {
		t.Errorf("聊天页签发的凭证验签失败: %v", err)
	}
	if err := cardpkg.VerifyXianyuReportToken(8, m[1]); err == nil {
		t.Error("凭证必须与卡片 id 绑定，7 的凭证不应通过 8 的校验")
	}
}

// TestRenderCardChatPage_OtherPlatformsNoTracking 其它平台当前没有上报口：
// 模板必须整体不渲染上报脚本（{{if .ReportToken}} 分支），不发出必然 403 的请求。
func TestRenderCardChatPage_OtherPlatformsNoTracking(t *testing.T) {
	realTmpl, err := os.ReadFile("../../../template/card_chat.html")
	if err != nil {
		t.Fatalf("读取真实 card_chat.html 失败: %v", err)
	}
	tempDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tempDir, "card_chat.html"), realTmpl, 0644); err != nil {
		t.Fatalf("布置临时模板失败: %v", err)
	}
	service := NewTemplateService(tempDir)

	html, err := service.RenderCardChatPage("douyin", 7, "标题", "描述", "https://img", "a,b", "https://base")
	if err != nil {
		t.Fatalf("RenderCardChatPage(douyin) failed: %v", err)
	}
	if strings.Contains(html, "X-Xianyu-Card-Token") || strings.Contains(html, "report(") {
		t.Error("非闲鱼平台不应渲染埋点脚本（没有对应上报口，只会产出 403 噪音）")
	}
}
