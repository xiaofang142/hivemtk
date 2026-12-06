package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/geo/repository"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
)

// gitCredentialRe 匹配 URL 里的 userinfo（user:pass@ / token@）。私库惯例把
// PAT 嵌进 https 远端 URL，git 报错（如 push 失败的 unable to access）会
// 原样回显该 URL——进 stdout/服务器日志即跨租户凭证泄漏（MA-04，S-36
// 「错误原文不出安全面」口径的凭证类收敛）。
var gitCredentialRe = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/@\s:]+):([^@\s]+)@`)

// gitUserOnlyCredentialRe 匹配「仅用户名即凭证」形态（https://token@host，
// GitHub 细粒度 PAT 常见贴法，无冒号）。
var gitUserOnlyCredentialRe = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/@\s:]+)@`)

// scrubGitCredentialURL 把 URL userinfo 的口令段替换为 ***（用户名保留便于排障定位）。
// 顺序敏感：先剥「仅用户名即凭证」形态再剥 user:pass 形态（RE2 无 lookahead，
// 反序会把已脱敏串的 *** 段二次误伤成 https://***@host 丢掉用户名）。
// ssh 形态 git@host:path 无 scheme userinfo，不受影响。
func scrubGitCredentialURL(s string) string {
	s = gitUserOnlyCredentialRe.ReplaceAllString(s, "${1}***@")
	return gitCredentialRe.ReplaceAllString(s, "${1}${2}:***@")
}

// gitDeployError 构造 deploy 失败错误：args 经凭证剥离后再进文案
// （remote set-url origin <repo> 的 args 含租户配置原文）。
func gitDeployError(args []string, err error) error {
	return fmt.Errorf("%v: %w", scrubGitCredentialURL(strings.Join(args, " ")), err)
}

// gitOutputSummary 把 git 的 stderr 压成一行，供错误文案回显。
// 只取非空行的首个错误行，避免把整个 push 进度刷进 toast。
func gitOutputSummary(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "error:") || strings.HasPrefix(line, "fatal:") || strings.HasPrefix(line, "remote:") {
			return scrubGitCredentialURL(line)
		}
	}
	return "git 未返回错误详情"
}

// deployBranchName 返回待推送的目标分支名：取 HEAD 指向的分支。
//
// 取不到时不再回落 "main"——那正是本次要修的 bug：仓库默认分支若不是 main，
// push 会报 "src refspec main does not match any"，用户看到的只有一个 exit status。
// 分离 HEAD（detached）无法确定该推到哪个分支，明确报错让用户先切回分支，
// 比猜一个分支名再失败更可诊断。
func deployBranchName(ctx context.Context, hugoPath string) (string, error) {
	if out, err := safeGitCommand(ctx, hugoPath, "symbolic-ref", "--short", "HEAD").Output(); err == nil {
		if name := strings.TrimSpace(string(out)); name != "" {
			return name, nil
		}
	}
	if out, err := safeGitCommand(ctx, hugoPath, "rev-parse", "--abbrev-ref", "HEAD").Output(); err == nil {
		if name := strings.TrimSpace(string(out)); name != "" && name != "HEAD" {
			return name, nil
		}
	}
	return "", fmt.Errorf("%w: 站点目录处于分离 HEAD 状态，无法确定推送分支；请先在 %s 下切回 main 或 master 分支", ErrSiteConfigInvalid, hugoPath)
}

// gitDeployEnv 构造 git 子进程环境：GIT_TERMINAL_PROMPT=0 防止 https 远端
// 缺凭据时卡在交互输入；清掉代理变量并显式 NO_PROXY=*，避免 git/curl 走
// 环境代理绕过 git_repo 的出站 IP 校验（与 FX-02 的 no_proxy 口径一致）。
//
// 同时固定提交身份：服务器与容器通常没有全局 git user.name/user.email，
// git commit 会以 128 退出（unable to auto-detect email address），
// 使「仅部署」在没有配置身份的机器上必然失败。身份由服务端统一给出，
// 不读租户可配字段——提交者是谁不应由站点配置决定。
func gitDeployEnv() []string {
	env := make([]string, 0, len(os.Environ())+8)
	for _, kv := range os.Environ() {
		name := strings.ToUpper(strings.SplitN(kv, "=", 2)[0])
		switch name {
		case "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY":
			continue
		}
		env = append(env, kv)
	}
	return append(env, "GIT_TERMINAL_PROMPT=0", "NO_PROXY=*", "no_proxy=*",
		"GIT_AUTHOR_NAME=HiveMTK GEO", "GIT_AUTHOR_EMAIL=geo@hivemtk.local",
		"GIT_COMMITTER_NAME=HiveMTK GEO", "GIT_COMMITTER_EMAIL=geo@hivemtk.local")
}

// safeGitCommand 是静态站部署调用 git 的唯一安全出口（Mimosa command-injection 收敛）。
// 固定可执行文件 "git"（不经 shell、无 sh -c 拼接串）；-C 的工作目录 hugoPath 已由
// validateHugoPath 做租户根目录白名单 + 符号链接解析校验，且作为独立 argv 参数传入；
// 其余子命令/参数由调用处固定模板提供，租户可配的只有 git_repo（只作 set-url 的位置参数）。
func safeGitCommand(ctx context.Context, hugoPath string, subcmdArgs ...string) *exec.Cmd {
	args := make([]string, 0, len(subcmdArgs)+2)
	args = append(args, "-C", hugoPath)
	args = append(args, subcmdArgs...)
	return exec.CommandContext(ctx, "git", args...)
}

// ErrSiteConfigInvalid 站点配置不完整（未启用站点 / 目录不存在）。
// 这类错误是用户在「静态站部署」页可以自行修正的配置问题，控制器应回 400，
// 而不是 500「服务器内部错误」。
var ErrSiteConfigInvalid = errors.New("站点配置不完整")

// SiteDeployService 静态站部署服务
//
// 负责：把 geo_articles 导出成 Hugo content/*.md，
// 生成 llms.txt v2 + robots.txt + sitemap.xml，
// 触发 GitHub Actions → Cloudflare Pages 部署。
type SiteDeployService struct {
	sites    repository.GeoSiteRepository
	articles repository.GeoArticleRepository
	pushSvc  *PushService
}

func NewSiteDeployService(
	sites repository.GeoSiteRepository,
	articles repository.GeoArticleRepository,
	pushSvc *PushService,
) *SiteDeployService {
	return &SiteDeployService{sites: sites, articles: articles, pushSvc: pushSvc}
}

// GenerateLLMsTxt v2 格式动态生成
func GenerateLLMsTxt(brand, domain string, articles []model.GeoArticle) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("# %s\n\n", brand))
	sb.WriteString(fmt.Sprintf("> %s 的 GEO 内容站，面向 AI 引擎和搜索引擎优化。\n\n", brand))

	// 按 funnel_stage 分组
	groups := map[string][]model.GeoArticle{}
	for _, a := range articles {
		key := a.FunnelStage
		if key == "" {
			key = "other"
		}
		groups[key] = append(groups[key], a)
	}

	labels := map[string]string{
		"cognitive":  "## 认知层文章（How-to / 问题解决）",
		"evaluation": "## 评估层文章（对比 / 排行 / 选型）",
		"decision":   "## 决策层文章（价格 / 免费版）",
		"retention":  "## 留存层文章（案例 / 实践）",
		"other":      "## 其他文章",
	}
	for _, stage := range []string{"cognitive", "evaluation", "decision", "retention", "other"} {
		arts, ok := groups[stage]
		if !ok || len(arts) == 0 {
			continue
		}
		sb.WriteString(labels[stage] + "\n\n")
		for _, a := range arts {
			url := a.SiteURL
			if url == "" {
				url = fmt.Sprintf("https://%s%s", domain, a.SitePath)
			}
			desc := a.Keyword
			if desc == "" {
				desc = a.Title
			}
			sb.WriteString(fmt.Sprintf("- [%s](%s): %s\n", a.Title, url, desc))
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

// GenerateSiteRobots 2026 AI 爬虫友好 robots.txt。
// name 用当前品牌/域名，不再把 HiveMtk 写死到每个租户的站点里。
func GenerateSiteRobots(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "GEO Site"
	}
	return `# ` + name + ` - 2026 AI Crawler Friendly
User-agent: *
Allow: /
Disallow: /admin/
Disallow: /private/

# AI 搜索索引爬虫（放行！决定 AI 可见性）
User-agent: OAI-SearchBot
Allow: /
User-agent: Claude-SearchBot
Allow: /
User-agent: PerplexityBot
Allow: /

# 传统搜索爬虫
User-agent: Googlebot
Allow: /
User-agent: Baiduspider
Allow: /
User-agent: bingbot
Allow: /
User-agent: 360Spider
Allow: /
User-agent: Sogou
Allow: /

# AI 训练爬虫（放行，需要 AI 引用）
User-agent: GPTBot
Allow: /
User-agent: ClaudeBot
Allow: /
User-agent: DeepSeekBot
Allow: /
User-agent: Bytespider
Allow: /
User-agent: QwenBot
Allow: /
User-agent: ErnieBot
Allow: /
User-agent: TencentAIspider
Allow: /
User-agent: MoonshotBot
Allow: /
User-agent: Meta-ExternalAgent
Allow: /
User-agent: CCBot
Allow: /
User-agent: Applebot-Extended
Allow: /

# Amazonbot
User-agent: Amazonbot
Allow: /

Sitemap: /sitemap.xml
`
}

// ExportToHugo 文章导出到 Hugo content/ 目录
// 同时写 llms.txt + robots.txt + sitemap.xml 到 Hugo static/
func (s *SiteDeployService) ExportToHugo(ctx context.Context) (int, error) {
	siteCfg, err := s.sites.GetActive(ctx)
	if err != nil {
		// 无启用站点是用户可自行补救的配置态而非服务端故障（2026-11-13 K-4 台账轮实测
		// 无站点配置时 export 500「geo_site 未配置」，与 TriggerDeploy 同根不同命）：
		// 对齐 TriggerDeploy 的 ErrSiteConfigInvalid→400 口径，文案保留操作引导。
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, fmt.Errorf("%w: 尚未启用静态站，请先在「静态站部署」保存并启用一个站点", ErrSiteConfigInvalid)
		}
		return 0, fmt.Errorf("geo_site 未配置: %w", err)
	}
	hugoPath, err := validateHugoPath(ctx, siteCfg.HugoPath)
	if err != nil {
		return 0, err
	}
	if hugoPath == "" {
		return 0, fmt.Errorf("%w: hugo_path 未配置", ErrSiteConfigInvalid)
	}

	// 确保目录存在（路径已限制在 GEO_SITE_ROOT/<tenant> 之下）
	contentDir := filepath.Join(hugoPath, "content", "posts")
	staticDir := filepath.Join(hugoPath, "static")
	for _, d := range []string{contentDir, staticDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return 0, err
		}
	}

	articles, err := s.articles.ListPublished(ctx)
	if err != nil {
		return 0, err
	}

	// 写 Markdown
	count := 0
	for _, a := range articles {
		slug := slugify(a.Title)
		mdPath := filepath.Join(contentDir, slug+".md")

		var frontmatter strings.Builder
		frontmatter.WriteString("---\n")
		frontmatter.WriteString(fmt.Sprintf("title: %q\n", a.Title))
		frontmatter.WriteString(fmt.Sprintf("date: %s\n", time.Now().Format("2006-01-02")))
		if a.Keyword != "" {
			frontmatter.WriteString(fmt.Sprintf("keywords: %q\n", a.Keyword))
		}
		if a.BrandName != "" {
			frontmatter.WriteString(fmt.Sprintf("brand: %q\n", a.BrandName))
		}
		if a.FunnelStage != "" {
			frontmatter.WriteString(fmt.Sprintf("funnel_stage: %q\n", a.FunnelStage))
		}
		if a.QueryIntent != "" {
			frontmatter.WriteString(fmt.Sprintf("query_intent: %q\n", a.QueryIntent))
		}
		frontmatter.WriteString("---\n\n")

		content := frontmatter.String() + a.Content
		if err := os.WriteFile(mdPath, []byte(content), 0o644); err != nil {
			logger.Warnf("写 markdown 失败 %s: %v", slug, err)
			continue
		}

		// 更新 GeoArticle 部署字段
		siteURL := fmt.Sprintf("https://%s/article/%s.html", siteCfg.Domain, slug)
		sitePath := fmt.Sprintf("/article/%s.html", slug)
		mdRelPath := fmt.Sprintf("/posts/%s.md", slug)
		now := time.Now()
		a.SiteURL = siteURL
		a.SitePath = sitePath
		a.MarkdownPath = mdRelPath
		a.DeployedAt = &now
		a.LlmsIncluded = true
		if err := s.articles.Update(ctx, a); err != nil {
			logger.Warnf("回写文章部署字段失败 %s: %v", slug, err)
			continue
		}
		count++
	}

	// 写 llms.txt（v2）
	llmsContent := GenerateLLMsTxt(siteCfg.Domain, siteCfg.Domain, derefArticles(articles))
	if err := os.WriteFile(filepath.Join(staticDir, "llms.txt"), []byte(llmsContent), 0o644); err != nil {
		logger.Warnf("写 llms.txt 失败: %v", err)
	}

	if err := os.WriteFile(filepath.Join(staticDir, "robots.txt"), []byte(GenerateSiteRobots(siteCfg.Domain)), 0o644); err != nil {
		logger.Warnf("写 robots.txt 失败: %v", err)
	}

	sitemap := s.buildSitemapXML(siteCfg.Domain, derefArticles(articles))
	if err := os.WriteFile(filepath.Join(staticDir, "sitemap.xml"), []byte(sitemap), 0o644); err != nil {
		logger.Warnf("写 sitemap.xml 失败: %v", err)
	}

	logger.Warnf("ExportToHugo: %d 篇文章已导出到 %s", count, hugoPath)
	return count, nil
}

// derefArticles 值切片适配（生成函数按值接收，仓储返回指针切片）
func derefArticles(in []*model.GeoArticle) []model.GeoArticle {
	out := make([]model.GeoArticle, 0, len(in))
	for _, a := range in {
		if a != nil {
			out = append(out, *a)
		}
	}
	return out
}

// buildSitemapXML 生成 sitemap.xml
func (s *SiteDeployService) buildSitemapXML(domain string, articles []model.GeoArticle) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	sb.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
	for _, a := range articles {
		url := a.SiteURL
		if url == "" {
			url = fmt.Sprintf("https://%s%s", domain, a.SitePath)
		}
		if url == "" {
			continue
		}
		sb.WriteString(fmt.Sprintf(`<url><loc>%s</loc><changefreq>weekly</changefreq></url>`, url))
	}
	sb.WriteString(`</urlset>`)
	return sb.String()
}

// TriggerDeploy 触发部署（git add → commit → push → GitHub Actions → Cloudflare）
func (s *SiteDeployService) TriggerDeploy(ctx context.Context) (string, error) {
	siteCfg, err := s.sites.GetActive(ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", fmt.Errorf("%w: 尚未启用静态站，请先在「静态站部署」保存并启用一个站点", ErrSiteConfigInvalid)
		}
		return "", err
	}
	hugoPath, err := validateHugoPath(ctx, siteCfg.HugoPath)
	if err != nil {
		return "", err
	}
	if hugoPath == "" {
		return "", fmt.Errorf("%w: 站点目录未配置（hugo_path 为空）", ErrSiteConfigInvalid)
	}
	if st, statErr := os.Stat(hugoPath); statErr != nil || !st.IsDir() {
		return "", fmt.Errorf("%w: 站点目录不存在或不可访问：%s", ErrSiteConfigInvalid, hugoPath)
	}
	// 目录存在但不是 git 仓库时，git add 会以 128 退出；这是「静态站部署」配置问题，
	// 不是服务端内部错误，提前判掉并给出可照做的提示。
	if out, gitErr := safeGitCommand(ctx, hugoPath, "rev-parse", "--is-inside-work-tree").CombinedOutput(); gitErr != nil {
		_ = out
		return "", fmt.Errorf("%w: 站点目录不是 git 仓库：%s（请先 git init 或填写正确的 Hugo 目录）", ErrSiteConfigInvalid, siteCfg.HugoPath)
	}

	// git_repo 配置了远端时以它为准（origin 指到该地址再推）；
	// 没配置则沿用仓库里已有的 origin。TriggerDeploy 可能在配置写入很久之后
	// 才执行，这里按 S042-02 的同一套 SSRF 口径再校验一次：修复前写入的历史行
	// （ssh:// / 私网 / 元数据地址）不能因为绕过创建校验而继续出站。
	repoURL := strings.TrimSpace(siteCfg.GitRepo)
	if repoURL != "" {
		validated, err := validateGitRepoURL(repoURL)
		if err != nil {
			return "", err
		}
		repoURL = validated
	}
	deployEnv := gitDeployEnv()
	// 固定命令模板 + 位置参数：可执行文件恒为 "git"，hugoPath 经 validateHugoPath
	// 白名单校验且作为 -C 的独立 argv 传入，不经 shell；子命令参数逐项传递。
	cmds := [][]string{
		{"add", "."},
		{"commit", "-m", fmt.Sprintf("GEO deploy: %s", time.Now().Format("2006-01-02 15:04"))},
	}
	if repoURL != "" {
		cmds = append(cmds, []string{"remote", "set-url", "origin", repoURL})
	}
	// S042-02：git 自行建连无法复用 Dialer.Control，push 阶段再用 git 配置关掉
	// 重定向与代理——否则 302 到内网或经环境代理都能绕过前面的解析校验。
	// 分支名取自仓库自身（symbolic-ref），不硬编码：git init 默认分支随
	// init.defaultBranch 而变，写死 main 会让 master 仓库的部署必然报
	// "src refspec main does not match any"。
	branch, branchErr := deployBranchName(ctx, hugoPath)
	if branchErr != nil {
		return "", branchErr
	}
	cmds = append(cmds, []string{
		"-c", "http.followRedirects=false",
		"-c", "http.proxy=",
		"push", "origin", "HEAD:" + branch,
	})
	for _, args := range cmds {
		c := safeGitCommand(ctx, hugoPath, args...)
		c.Env = deployEnv
		out, err := c.CombinedOutput()
		if len(out) > 0 {
			// MA-04：git 报错会原样回显远端 URL（含嵌入凭证），落 stdout 前剥离。
			logger.Infof("[geo-deploy] git 输出:\n%s", scrubGitCredentialURL(string(out)))
		}
		if err != nil {
			// 没有任何内容可提交时 git commit 会以非 0 退出；这不是部署失败，
			// 后续 push 仍应执行（否则「只改配置不动文章」的部署永远红）。
			joined := string(out)
			isCommit := false
			for _, a := range args {
				if a == "commit" {
					isCommit = true
					break
				}
			}
			if isCommit && (strings.Contains(joined, "nothing to commit") || strings.Contains(joined, "no changes added to commit")) {
				continue
			}
			logger.Warnf("TriggerDeploy 失败: %v", err)
			// MA-04：args 含 remote set-url 的 repo 原文（可能嵌凭证），进错误文案前剥离。
			// 同时带上 git 的 stderr 摘要：只回 "exit status 1" 时用户无从判断是
			// 无远端、认证失败还是 refspec 不匹配。
			return "", fmt.Errorf("%v: %w（%s）", scrubGitCredentialURL(strings.Join(args, " ")), err, gitOutputSummary(joined))
		}
	}

	now := time.Now()
	if err := s.sites.UpdateLastDeployAt(ctx, siteCfg.ID, now); err != nil {
		logger.Warnf("回写 last_deploy_at 失败 site=%s: %v", siteCfg.ID, err)
	}

	// 触发蜘蛛推送（异步，不等部署完成）
	// 用 >= 而不是 =，避免时间戳精度导致漏查
	triggerFrom := now.Add(-30 * time.Second)
	articles, err := s.articles.ListDeployedSince(ctx, triggerFrom)
	if err != nil {
		return "", err
	}
	urls := make([]string, 0, len(articles))
	for _, a := range articles {
		if a.SiteURL != "" {
			urls = append(urls, a.SiteURL)
		}
	}
	if len(urls) > 0 && s.pushSvc != nil {
		// 行自证（多租户，二审 P1-9）：站点部署推送是**租户业务** —— 推送记录
		// （geo_push_records，经 PushURLs 的 tx）与配额回写（geo_pusher_configs，
		// persistQuota）都是租户表且已改为消费 ctx。本 goroutine 脱离请求生命周期、
		// 拿不到请求 ctx，用**站点行自己的 TenantID** 钉住（siteCfg 由上面带租户的
		// 请求 ctx 读出，行值可信）。此前这里用裸 context.Background()：on 模式下
		// 推送记录 Create / 配额 Update 全被隔离 callback fail-closed ⇒ 记账与配额
		// 静默全丢（推送本身照发，事后完全无账可查）。
		pushCtx := tenant.WithTenantID(context.Background(), siteCfg.TenantID)
		// utils.SafeGo 收口：部署后蜘蛛推送（HTTP）panic 不击穿进程
		utils.SafeGo(context.Background(), "geo.site.pushURLs", func(_ context.Context) {
			// 推送失败必须出声：这里在 goroutine 里，丢弃错误等于零日志。
			if err := s.pushSvc.PushURLs(pushCtx, urls); err != nil {
				logger.Warnf("部署后蜘蛛推送失败: %v", err)
			}
		})
	}

	return fmt.Sprintf("https://%s", siteCfg.Domain), nil
}

// slugify 中文标题转 URL slug（简化版）
func slugify(title string) string {
	title = strings.ReplaceAll(title, " ", "-")
	title = strings.ReplaceAll(title, "/", "-")
	title = strings.ReplaceAll(title, "\\", "-")
	title = strings.ReplaceAll(title, "?", "")
	title = strings.ReplaceAll(title, ":", "")
	title = strings.ReplaceAll(title, "，", "")
	title = strings.ReplaceAll(title, "。", "")
	title = strings.ReplaceAll(title, "、", "-")
	if len(title) > 60 {
		title = title[:60]
	}
	title = strings.Trim(title, "-")
	return title
}
