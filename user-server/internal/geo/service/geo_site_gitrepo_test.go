package service

// geo_site_gitrepo_test.go —— S042-02：git_repo 出站目的地的 SSRF 口径与管理员门槛。
//
// 红转绿锚点：修复前 validateGitRepoURL 只看 scheme 前缀，https://127.0.0.1、
// https://169.254.169.254、解析到 10.0.0.1 的域名、以及 ssh:// / git@ 形态全部
// 原样通过；Create/Update 也不要求管理员，任何 staff 都能把 origin 指向任意主机。

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/geo/model"
)

// stubGitRepoDNS 用固定解析结果替换真实 DNS，保证测试离线且可断言多记录场景。
func stubGitRepoDNS(t *testing.T, table map[string][]string) {
	t.Helper()
	orig := gitRepoLookupIP
	gitRepoLookupIP = func(host string) ([]net.IP, error) {
		raw, ok := table[host]
		if !ok {
			return nil, fmt.Errorf("no such host %s", host)
		}
		out := make([]net.IP, 0, len(raw))
		for _, s := range raw {
			ip := net.ParseIP(s)
			if ip == nil {
				t.Fatalf("测试夹具 IP 非法: %s", s)
			}
			out = append(out, ip)
		}
		return out, nil
	}
	t.Cleanup(func() { gitRepoLookupIP = orig })
}

func TestValidateGitRepoURL_RejectsSSRFAndAmbiguity(t *testing.T) {
	stubGitRepoDNS(t, map[string][]string{
		"github.com":          {"140.82.112.3"},
		"public.example.com":  {"93.184.216.34"},
		"private.example.com": {"10.0.0.1"},
		"mixed.example.com":   {"93.184.216.34", "192.168.1.10"},
	})

	cases := []struct{ name, in string }{
		{"http 明文", "http://github.com/o/r.git"},
		{"ssh 协议", "ssh://git@github.com/o/r.git"},
		{"scp 形态", "git@github.com:o/r.git"},
		{"file 协议", "file:///etc/passwd"},
		{"本地路径", "/srv/repo.git"},
		{"userinfo 口令", "https://user:ghp_secret@github.com/o/r.git"},
		{"仅用户名 userinfo", "https://ghp_secret@github.com/o/r.git"},
		{"query 凭证", "https://github.com/o/r.git?access_token=ghp_secret"},
		{"fragment", "https://github.com/o/r.git#main"},
		{"回环 IPv4", "https://127.0.0.1/o/r.git"},
		{"回环 IPv6", "https://[::1]/o/r.git"},
		{"IPv4-mapped 回环", "https://[::ffff:127.0.0.1]/o/r.git"},
		{"私网 10/8", "https://10.1.2.3/o/r.git"},
		{"私网 192.168/16", "https://192.168.1.5/o/r.git"},
		{"私网 172.16/12", "https://172.16.0.9/o/r.git"},
		{"CGNAT 100.64/10", "https://100.64.0.1/o/r.git"},
		{"链路本地/元数据", "https://169.254.169.254/latest/meta-data"},
		{"阿里云元数据", "https://100.100.100.200/latest/meta-data"},
		{"未指定地址", "https://0.0.0.0/o/r.git"},
		{"ULA IPv6", "https://[fd00::1]/o/r.git"},
		{"NAT64 内嵌回环", "https://[64:ff9b::7f00:1]/o/r.git"},
		{"6to4 内嵌私网", "https://[2002:0a00:0001::]/o/r.git"},
		{"十进制 IP", "https://2130706433/o/r.git"},
		{"十六进制 IP", "https://0x7f.0.0.1/o/r.git"},
		{"八进制 IP", "https://0177.0.0.1/o/r.git"},
		{"localhost", "https://localhost/o/r.git"},
		{"localhost 子域", "https://git.localhost/o/r.git"},
		{".local 后缀", "https://nas.local/o/r.git"},
		{".internal 后缀", "https://metadata.google.internal/o/r.git"},
		{"尾点绕过", "https://metadata.google.internal./o/r.git"},
		{"单标签主机", "https://intranet/o/r.git"},
		{"反斜杠歧义", `https://github.com\@evil.example/o/r.git`},
		{"空白字符", "https://github.com/o/r .git"},
		{"DNS 解析到私网", "https://private.example.com/o/r.git"},
		{"DNS 公网+私网混合", "https://mixed.example.com/o/r.git"},
		{"DNS 解析失败", "https://nxdomain.example.com/o/r.git"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := validateGitRepoURL(tc.in)
			if err == nil {
				t.Fatalf("应拒绝 %q，实际通过并返回 %q", tc.in, got)
			}
			if !errors.Is(err, ErrSiteConfigInvalid) {
				t.Errorf("错误应可判定为 ErrSiteConfigInvalid（控制器映射 400），实际 %v", err)
			}
			if strings.Contains(err.Error(), "ghp_secret") {
				t.Errorf("错误文案回显了 URL 凭证: %v", err)
			}
		})
	}
}

func TestValidateGitRepoURL_AllowsPublicHTTPS(t *testing.T) {
	stubGitRepoDNS(t, map[string][]string{
		"github.com":         {"140.82.112.3"},
		"public.example.com": {"93.184.216.34"},
	})

	cases := []string{
		"https://github.com/o/r.git",
		"https://public.example.com:8443/group/repo.git",
		"https://93.184.216.34/o/r.git",  // 公网 IP 字面量允许
		"  https://github.com/o/r.git  ", // TrimSpace
	}
	for _, in := range cases {
		got, err := validateGitRepoURL(in)
		if err != nil {
			t.Errorf("公网 https 地址 %q 应通过，实际 %v", in, err)
			continue
		}
		if want := strings.TrimSpace(in); got != want {
			t.Errorf("规范化结果 = %q，期望 %q", got, want)
		}
	}
}

func TestValidateGitRepoURL_EmptyAllowed(t *testing.T) {
	if got, err := validateGitRepoURL("   "); err != nil || got != "" {
		t.Fatalf("空值应表示「不配置远端」，实际 got=%q err=%v", got, err)
	}
}

// stubGeoSiteRepo 只实现 SiteConfigService 用到的仓储能力，测试不碰数据库。
type stubGeoSiteRepo struct {
	site    *model.GeoSite
	created *model.GeoSite
	updated *model.GeoSite
}

func (r *stubGeoSiteRepo) List(context.Context, int, int) ([]*model.GeoSite, int64, error) {
	return nil, 0, nil
}

func (r *stubGeoSiteRepo) GetByID(_ context.Context, id string) (*model.GeoSite, error) {
	if r.site == nil || r.site.ID != id {
		return nil, gorm.ErrRecordNotFound
	}
	cp := *r.site
	return &cp, nil
}

func (r *stubGeoSiteRepo) GetActive(context.Context) (*model.GeoSite, error) {
	if r.site == nil {
		return nil, gorm.ErrRecordNotFound
	}
	cp := *r.site
	return &cp, nil
}

func (r *stubGeoSiteRepo) Create(_ context.Context, site *model.GeoSite) error {
	r.created = site
	return nil
}

func (r *stubGeoSiteRepo) Update(_ context.Context, site *model.GeoSite) error {
	r.updated = site
	return nil
}

func (r *stubGeoSiteRepo) Delete(context.Context, string) error { return nil }

func (r *stubGeoSiteRepo) UpdateLastDeployAt(context.Context, string, time.Time) error { return nil }

func strPtr(v string) *string { return &v }

func TestSiteConfigGitRepoRequiresAdmin(t *testing.T) {
	stubGitRepoDNS(t, map[string][]string{
		"github.com": {"140.82.112.3"},
	})
	ctx := context.Background()
	repoURL := "https://github.com/o/r.git"
	otherRepoURL := "https://github.com/o/other.git"

	t.Run("创建时非管理员设置 git_repo 被拒", func(t *testing.T) {
		svc := NewSiteConfigService(&stubGeoSiteRepo{})
		_, err := svc.Create(ctx, SiteConfigInput{Domain: strPtr("example.com"), GitRepo: &repoURL})
		if !errors.Is(err, ErrSiteGitRepoForbidden) {
			t.Fatalf("应返回 ErrSiteGitRepoForbidden，实际 %v", err)
		}
	})

	t.Run("创建时管理员可设置 git_repo", func(t *testing.T) {
		repo := &stubGeoSiteRepo{}
		svc := NewSiteConfigService(repo)
		site, err := svc.Create(ctx, SiteConfigInput{Domain: strPtr("example.com"), GitRepo: &repoURL, ActorIsAdmin: true})
		if err != nil {
			t.Fatalf("管理员设置 git_repo 应成功: %v", err)
		}
		if site.GitRepo != repoURL || repo.created == nil {
			t.Fatalf("git_repo 未落库: site=%+v created=%v", site, repo.created)
		}
	})

	t.Run("非管理员不传 git_repo 可创建站点", func(t *testing.T) {
		svc := NewSiteConfigService(&stubGeoSiteRepo{})
		if _, err := svc.Create(ctx, SiteConfigInput{Domain: strPtr("example.com")}); err != nil {
			t.Fatalf("未涉及 git_repo 的创建不应要求管理员: %v", err)
		}
	})

	t.Run("更新时原样回传当前 git_repo 不要求管理员", func(t *testing.T) {
		repo := &stubGeoSiteRepo{site: &model.GeoSite{ID: "s1", Domain: "example.com", Provider: "cloudflare", GitRepo: repoURL, Active: true}}
		svc := NewSiteConfigService(repo)
		if _, err := svc.Update(ctx, "s1", SiteConfigInput{Domain: strPtr("new.example.com"), GitRepo: &repoURL}); err != nil {
			t.Fatalf("前端原样回传现有 git_repo 不应被当成提权: %v", err)
		}
	})

	t.Run("更新时非管理员改动 git_repo 被拒", func(t *testing.T) {
		repo := &stubGeoSiteRepo{site: &model.GeoSite{ID: "s1", Domain: "example.com", Provider: "cloudflare", GitRepo: repoURL, Active: true}}
		svc := NewSiteConfigService(repo)
		_, err := svc.Update(ctx, "s1", SiteConfigInput{GitRepo: &otherRepoURL})
		if !errors.Is(err, ErrSiteGitRepoForbidden) {
			t.Fatalf("应返回 ErrSiteGitRepoForbidden，实际 %v", err)
		}
	})

	t.Run("更新时管理员可改动 git_repo", func(t *testing.T) {
		repo := &stubGeoSiteRepo{site: &model.GeoSite{ID: "s1", Domain: "example.com", Provider: "cloudflare", GitRepo: repoURL, Active: true}}
		svc := NewSiteConfigService(repo)
		site, err := svc.Update(ctx, "s1", SiteConfigInput{GitRepo: &otherRepoURL, ActorIsAdmin: true})
		if err != nil {
			t.Fatalf("管理员改动 git_repo 应成功: %v", err)
		}
		if site.GitRepo != otherRepoURL {
			t.Fatalf("git_repo = %q，期望 %q", site.GitRepo, otherRepoURL)
		}
	})
}
