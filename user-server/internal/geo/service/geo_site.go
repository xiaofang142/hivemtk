package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/geo/repository"
	"hivemtk-user/internal/pkg/tenant"
)

// geoSiteRootDir 返回静态站允许写入的根目录。
// 默认落在系统临时目录，生产通过 GEO_SITE_ROOT 指向持久卷。
func geoSiteRootDir() string {
	if v := strings.TrimSpace(os.Getenv("GEO_SITE_ROOT")); v != "" {
		return v
	}
	return filepath.Join(os.TempDir(), "hivemtk-geo-sites")
}

// ErrSiteGitRepoForbidden git_repo 决定服务器 git push 的出站目的地，属于
// 「服务器基础设施配置」，只有管理员可设置或改变。单独的错误值让控制器把
// 越权映射成 403，而不是和配置非法一起 400。
var ErrSiteGitRepoForbidden = errors.New("仅管理员可配置 Git 仓库地址")

// gitRepoLookupIP 解析 git 远端主机。抽成变量是为了让回归测试离线注入：
// validateGitRepoURL 必须对解析出的每个 IP 逐项判定，测试不能依赖真实 DNS。
var gitRepoLookupIP = func(host string) ([]net.IP, error) {
	return net.LookupIP(host)
}

// gitRepoForbiddenIP 判定地址是否落在 SSRF 禁止面。
//
// git CLI 无法像 newSiteAuditHTTPClient 那样在 Dialer.Control 里做连接前
// 二次校验，所以这里必须比 net.IP.IsPrivate 覆盖得更全：云元数据、CGNAT、
// IPv4-mapped IPv6、NAT64/6to4 内嵌 IPv4 都按同一口径拒绝，避免出现
// 「审计抓取拒绝但 git push 放行」的口径缺口。
func gitRepoForbiddenIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		// 100.64.0.0/10 CGNAT：云厂商内网/容器网络常见，不属于 RFC1918 但同样不可出站。
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
		// 云元数据服务（169.254.169.254 已由 link-local 覆盖，这里显式列出便于审计）。
		if ip4.Equal(net.IPv4(169, 254, 169, 254)) || ip4.Equal(net.IPv4(100, 100, 100, 200)) {
			return true
		}
		return false
	}
	if len(ip) != net.IPv6len {
		return true
	}
	// NAT64 64:ff9b::/96：内嵌 IPv4 必须按 IPv4 口径再判一次。
	if ip[0] == 0x00 && ip[1] == 0x64 && ip[2] == 0xff && ip[3] == 0x9b &&
		ip[4] == 0 && ip[5] == 0 && ip[6] == 0 && ip[7] == 0 &&
		ip[8] == 0 && ip[9] == 0 && ip[10] == 0 && ip[11] == 0 {
		return gitRepoForbiddenIP(net.IP(ip[12:16]))
	}
	// 6to4 2002::/16：前缀后 32 位是内嵌 IPv4。
	if ip[0] == 0x20 && ip[1] == 0x02 {
		return gitRepoForbiddenIP(net.IP(ip[2:6]))
	}
	return false
}

// gitRepoNumericSegment 判断主机名分段是否是数字替代写法。libcurl（git 的
// https 传输层）支持十进制/八进制/十六进制 IP，而 net.ParseIP 只认标准点分
// 形式——放过这些写法会让「看起来是域名」的主机绕过 IP 校验。
func gitRepoNumericSegment(seg string) bool {
	if strings.HasPrefix(strings.ToLower(seg), "0x") {
		if len(seg) <= 2 {
			return false
		}
		for _, r := range seg[2:] {
			if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
				return false
			}
		}
		return true
	}
	if seg == "" {
		return false
	}
	for _, r := range seg {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// gitRepoNumericHost 整段主机都由数字/IP 替代分段组成时返回 true。
func gitRepoNumericHost(host string) bool {
	segs := strings.Split(host, ".")
	if len(segs) == 0 {
		return false
	}
	for _, seg := range segs {
		if seg == "" || !gitRepoNumericSegment(seg) {
			return false
		}
	}
	return true
}

// validateGitRepoURL 只接受 https:// 公网代码托管地址，执行与站点审计
// （safeAuditBaseURL + newSiteAuditHTTPClient）相同的 SSRF 口径：
//   - 仅 https：ssh:// / git@ / http:// / file:// / 本地路径一律拒绝，避免把
//     内网 SSH 或任意本地目录拉进出站面；
//   - 拒绝 userinfo：PAT 嵌在 URL 里会随 git 报错回显到服务器日志；
//   - 拒绝单标签主机、内网后缀、数字替代 IP、反斜杠/空白等歧义形态；
//   - 域名解析后对每个 IP 做私网/回环/链路本地/元数据判定，任一命中即拒绝
//     （防 DNS 指向内网与多记录混合）。
//
// TriggerDeploy 在每次 push 前会再次调用本函数，缩短 DNS rebinding 的时间窗；
// 由于 git 自行建连无法固定目标 IP，残余的重绑定风险见 S042-fix 报告。
func validateGitRepoURL(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	if strings.IndexFunc(v, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return "", fmt.Errorf("%w: Git 仓库地址不能包含空白或控制字符", ErrSiteConfigInvalid)
	}
	// libcurl/git 会把反斜杠归一化成斜杠，`https://host\@evil` 在 Go 与 git
	// 眼里不是同一个主机——直接拒绝歧义形态。
	if strings.Contains(v, `\`) {
		return "", fmt.Errorf("%w: Git 仓库地址不能包含反斜杠", ErrSiteConfigInvalid)
	}
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.Host == "" || u.Hostname() == "" {
		return "", fmt.Errorf("%w: Git 仓库仅支持 https:// 公网地址", ErrSiteConfigInvalid)
	}
	if u.User != nil {
		return "", fmt.Errorf("%w: Git 仓库地址不能包含用户名/口令", ErrSiteConfigInvalid)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("%w: Git 仓库地址不能包含 query/fragment", ErrSiteConfigInvalid)
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" || strings.Contains(host, "..") || strings.Contains(host, "%") {
		return "", fmt.Errorf("%w: Git 仓库主机名非法", ErrSiteConfigInvalid)
	}
	switch {
	case host == "localhost", strings.HasSuffix(host, ".localhost"),
		strings.HasSuffix(host, ".local"), strings.HasSuffix(host, ".internal"),
		strings.HasSuffix(host, ".home.arpa"):
		return "", fmt.Errorf("%w: Git 仓库不能指向内网或云元数据主机", ErrSiteConfigInvalid)
	}
	if ip := net.ParseIP(host); ip != nil {
		if gitRepoForbiddenIP(ip) {
			return "", fmt.Errorf("%w: Git 仓库不能指向回环/私网/链路本地/元数据地址", ErrSiteConfigInvalid)
		}
		return v, nil
	}
	if !strings.Contains(host, ".") {
		return "", fmt.Errorf("%w: Git 仓库必须是公网域名（不接受单标签主机）", ErrSiteConfigInvalid)
	}
	if gitRepoNumericHost(host) {
		return "", fmt.Errorf("%w: Git 仓库主机名不能使用数字替代 IP 写法", ErrSiteConfigInvalid)
	}
	ips, lookupErr := gitRepoLookupIP(host)
	if lookupErr != nil || len(ips) == 0 {
		return "", fmt.Errorf("%w: Git 仓库域名解析失败: %v", ErrSiteConfigInvalid, lookupErr)
	}
	for _, ip := range ips {
		if gitRepoForbiddenIP(ip) {
			return "", fmt.Errorf("%w: Git 仓库域名解析到内网/保留地址（%s）", ErrSiteConfigInvalid, ip)
		}
	}
	return v, nil
}

// validateHugoPath 把 hugo_path 限制在 GEO_SITE_ROOT/<tenant_id>/ 之下，
// 防止租户把导出/部署目录指到系统目录或其他租户目录。
// 返回清理后的绝对路径；目录不存在也允许（导出时会创建）。
func validateHugoPath(ctx context.Context, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 {
		return "", fmt.Errorf("%w: 无法确定当前租户", ErrSiteConfigInvalid)
	}
	root, err := filepath.Abs(geoSiteRootDir())
	if err != nil {
		return "", fmt.Errorf("%w: 站点根目录无效", ErrSiteConfigInvalid)
	}
	if resolved, evalErr := filepath.EvalSymlinks(root); evalErr == nil {
		root = resolved
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", fmt.Errorf("%w: 站点目录无效", ErrSiteConfigInvalid)
	}
	// 路径已存在时解析真实路径；不存在时解析父目录，防止通过软链接越界。
	if resolved, evalErr := filepath.EvalSymlinks(abs); evalErr == nil {
		abs = resolved
	} else if parent, evalErr := filepath.EvalSymlinks(filepath.Dir(abs)); evalErr == nil {
		abs = filepath.Join(parent, filepath.Base(abs))
	}
	allowed := filepath.Join(root, fmt.Sprintf("%d", tenantID))
	rel, err := filepath.Rel(allowed, abs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("%w: 站点目录必须位于 GEO_SITE_ROOT 的当前租户子目录（%s）之下，当前为 %s", ErrSiteConfigInvalid, allowed, raw)
	}
	return abs, nil
}

// SiteConfigInput 站点配置的可编辑字段。
//
// 指针区分「未传」与「传了零值」（Update 只覆盖传了的字段）；
// id/tenant_id/health_score/last_deploy_at 由系统维护，不接受客户端输入。
type SiteConfigInput struct {
	Domain    *string
	Provider  *string
	HugoPath  *string
	GitRepo   *string
	DeployCmd *string
	Active    *bool

	// ActorIsAdmin 由控制器按 JWT 角色注入。git_repo 决定服务器 git push 的
	// 出站目的地，属于「服务器基础设施配置」，只有管理员可以设置或改变；
	// 零值 false 表示非管理员（fail closed）。
	ActorIsAdmin bool
}

// SiteConfigService 站点部署配置读写编排（配置 CRUD；导出/部署见 SiteDeployService）
type SiteConfigService struct {
	repo repository.GeoSiteRepository
}

func NewSiteConfigService(repo repository.GeoSiteRepository) *SiteConfigService {
	return &SiteConfigService{repo: repo}
}

// List 分页查询；limit 上限 200。
func (s *SiteConfigService) List(ctx context.Context, page, limit int) ([]*model.GeoSite, int64, error) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	return s.repo.List(ctx, page, limit)
}

func (s *SiteConfigService) Get(ctx context.Context, id string) (*model.GeoSite, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *SiteConfigService) Create(ctx context.Context, in SiteConfigInput) (*model.GeoSite, error) {
	domain, err := requiredTrimmed(in.Domain, "域名")
	if err != nil {
		return nil, err
	}
	site := &model.GeoSite{
		Domain:   domain,
		Provider: "cloudflare",
		Active:   true,
	}
	if in.Provider != nil && strings.TrimSpace(*in.Provider) != "" {
		site.Provider = strings.TrimSpace(*in.Provider)
	}
	if in.HugoPath != nil {
		hugoPath, err := validateHugoPath(ctx, *in.HugoPath)
		if err != nil {
			return nil, err
		}
		site.HugoPath = hugoPath
	}
	if in.GitRepo != nil {
		repo, err := validateGitRepoURL(*in.GitRepo)
		if err != nil {
			return nil, err
		}
		if repo != "" && !in.ActorIsAdmin {
			return nil, fmt.Errorf("%w: 推送目标决定服务器出站流量，仅管理员可设置", ErrSiteGitRepoForbidden)
		}
		site.GitRepo = repo
	}
	if in.DeployCmd != nil {
		cmd := strings.TrimSpace(*in.DeployCmd)
		if cmd != "" {
			return nil, fmt.Errorf("%w: 部署命令已停用：服务器不会执行租户自定义命令（RCE 风险）。推送由 Git 仓库字段驱动，构建由托管平台（GitHub Actions/Cloudflare Pages）完成", ErrSiteConfigInvalid)
		}
		site.DeployCmd = ""
	}
	if in.Active != nil {
		site.Active = *in.Active
	}
	if err := s.repo.Create(ctx, site); err != nil {
		return nil, err
	}
	return site, nil
}

func (s *SiteConfigService) Update(ctx context.Context, id string, in SiteConfigInput) (*model.GeoSite, error) {
	site, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if in.Domain != nil {
		domain, err := requiredTrimmed(in.Domain, "域名")
		if err != nil {
			return nil, err
		}
		site.Domain = domain
	}
	if in.Provider != nil {
		v := strings.TrimSpace(*in.Provider)
		if v == "" {
			return nil, errors.New("provider 不能为空")
		}
		site.Provider = v
	}
	if in.HugoPath != nil {
		hugoPath, err := validateHugoPath(ctx, *in.HugoPath)
		if err != nil {
			return nil, err
		}
		site.HugoPath = hugoPath
	}
	if in.GitRepo != nil {
		repo, err := validateGitRepoURL(*in.GitRepo)
		if err != nil {
			return nil, err
		}
		// 前端编辑其它字段时会把当前 git_repo 原样带回；只有真正改动出站
		// 目的地才要求管理员，避免非管理员改域名被误伤。
		if repo != site.GitRepo && !in.ActorIsAdmin {
			return nil, fmt.Errorf("%w: 推送目标决定服务器出站流量，仅管理员可修改", ErrSiteGitRepoForbidden)
		}
		site.GitRepo = repo
	}
	if in.DeployCmd != nil {
		cmd := strings.TrimSpace(*in.DeployCmd)
		if cmd != "" {
			return nil, fmt.Errorf("%w: 部署命令已停用：服务器不会执行租户自定义命令（RCE 风险）。推送由 Git 仓库字段驱动，构建由托管平台（GitHub Actions/Cloudflare Pages）完成", ErrSiteConfigInvalid)
		}
		site.DeployCmd = ""
	}
	if in.Active != nil {
		site.Active = *in.Active
	}
	if err := s.repo.Update(ctx, site); err != nil {
		return nil, err
	}
	site.UpdatedAt = time.Now()
	return site, nil
}

func (s *SiteConfigService) Delete(ctx context.Context, id string) error {
	return s.repo.Delete(ctx, id)
}
