package service

// navigation_policy.go — 浏览器导航目的地策略（SSRF 防线，F-S058-02）。
//
// 为什么浏览器自动化需要这道门：目标 URL 由租户提供，真正的 HTTP 请求由**运营方机器上的
// Chrome** 发出，结果再经 snapshot/extract/markdown 原路写回 browser_sessions.snapshot、
// browser_steps.result、browser_command_log.payload 并对外可读。于是
// `http://169.254.169.254/latest/meta-data/`、`http://127.0.0.1:<管理端口>/`、
// `http://10.x/…` 都变成「用运营方的网络身份做内网读取」。只校验 scheme 挡不住这一类：
// file:///chrome:// 只是第一层。
//
// 判据分三层（缺一不可）：
//  1. scheme 白名单 http/https（沿用原 ValidateURL 的语义，file:///chrome:// 在这一层拒绝）；
//  2. 目的主机的字面判定：IPv4/IPv6 字面量逐段校验（含 inet_aton 的十进制/十六进制/
//     十进制整数写法）、localhost/私网后缀/云元数据主机名、单标签主机名一律拒绝；
//     URL 内嵌账号口令拒绝（浏览器对 user:pass@host 的解释与解析器可能不同）。
//  3. 尽力而为的 DNS 复核：解析成功且落到内网 → 拒绝；解析失败不额外判死。
//     解析最终发生在 Host 侧，API 侧 DNS 证明不了远端可达性，真正的兜底是字面判定
//     加上部署侧的网络隔离；这一层的价值是拦住「公网域名此刻解析到 10.x」这类现成配置。
//
// 允许访问私网目标的唯一出口是运维显式配置 BROWSER_ALLOW_PRIVATE_HOSTS（逗号分隔）：
// 精确主机名、`*.suffix` 通配、IP（可带端口）与 CIDR。默认不配置 = 全部私网拒绝。
// 内网靶站/本地联调必须由运维显式开口，不能让「没配置」自动等于「放行」。

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"hivemtk-user/internal/browser_automation/model"
	"hivemtk-user/internal/pkg/urlguard"
)

// browserAllowPrivateHostsEnv 私网目的地白名单环境变量（逗号分隔）。
const browserAllowPrivateHostsEnv = "BROWSER_ALLOW_PRIVATE_HOSTS"

// ErrPrivateDestination 目标落在本机/内网/链路本地/云元数据等保留段。
// 与 ErrInvalidURL 分开：前者是「语法合法但目的地不许」，后者是「URL 本身不可用」。
// controller 按 errors.Is 映射成 400，并保留这段文案告诉用户下一步怎么做。
var ErrPrivateDestination = errors.New(
	"目标地址属于本机/内网/链路本地/云元数据等保留段，浏览器自动化默认拒绝访问（如确需访问，请由运维配置 " +
		browserAllowPrivateHostsEnv + "）")

// ValidateNavigationURL 校验一次浏览器导航的目的地（task.Url 与 open_tab 的 target 共用）。
// 返回值可被 controller 用 errors.Is 分两类：ErrInvalidURL（400 语法）与
// ErrPrivateDestination（400 目的地策略）。
func ValidateNavigationURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ErrInvalidURL
	}
	// NUL/换行/制表符会改变底层客户端对 URL 的切分，先去净：这些字符在任何合法导航里
	// 都没有存在理由，出现即按非法 URL 处理。
	if strings.ContainsAny(raw, "\x00\r\n\t") {
		return ErrInvalidURL
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ErrInvalidURL
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ErrInvalidURL
	}
	if u.Host == "" {
		return ErrInvalidURL
	}
	// userinfo 不参与目的地判定却参与浏览器解析（http://good.com@evil/ 的两种读法），
	// 浏览器自动化没有任何场景需要 URL 内嵌口令。
	if u.User != nil {
		return fmt.Errorf("%w: URL 不允许携带账号口令（user:pass@host 会被不同解析器按不同目标处理）", ErrInvalidURL)
	}
	// 反斜杠/空白在部分浏览器里被归一成路径分隔符，Go 的解析器却当作主机名的一部分。
	// 判不了就拒，而不是把它交给两套解析器各读各的。
	if strings.ContainsAny(u.Host, "\\ \t") {
		return ErrInvalidURL
	}

	host := normalizeNavigationHost(u.Hostname())
	if host == "" {
		return ErrInvalidURL
	}
	allow := loadPrivateHostAllowlist()
	if allow.allowsName(host) {
		return nil
	}

	if ip := parseIPLiteral(host); ip != nil {
		if allow.allowsIP(ip) {
			return nil
		}
		if err := urlguard.CheckIP(ip); err != nil {
			return fmt.Errorf("%w: %s（%v）", ErrPrivateDestination, host, err)
		}
		return nil
	}
	// 全数字标签却不是可解析的 IPv4 字面量：这是 inet_aton 的模糊区（"09"、"1.2.3.999"）。
	// 浏览器可能按另一套规则解释成某个内网地址，判不了就拒。
	if allNumericLabels(host) {
		return fmt.Errorf("%w: 无法解析的数字主机名 %q", ErrPrivateDestination, host)
	}
	if isPrivateHostname(host) {
		return fmt.Errorf("%w: 私网/保留主机名 %q", ErrPrivateDestination, host)
	}

	// 尽力而为的 DNS 复核（见文件头第 3 层）。
	if ips, err := net.LookupIP(host); err == nil {
		for _, ip := range ips {
			if allow.allowsIP(ip) {
				continue
			}
			if err := urlguard.CheckIP(ip); err != nil {
				return fmt.Errorf("%w: %q 解析到内网地址（%v）", ErrPrivateDestination, host, err)
			}
		}
	}
	return nil
}

// validateTaskNavigation 对任务级导航面做一次性收口：task.Url 与 steps[] 里 open_tab 的
// target 共用同一道目的地策略。空 target 表示回退 task.Url（executor 的语义），不重复校验。
// Brain 模式的 steps 在运行期生成，由 executor 下发前的同一道门拦截；
// 且 Brain 轮内 open_tab 已在 brainPlanStepRejection 被整体禁用（F-S059-01）。
func validateTaskNavigation(t *model.BrowserTask) error {
	if t == nil {
		return nil
	}
	// task.Url 是执行面兜底 open_tab 的目标，必须与编排里的 open_tab 走同一道门。
	if err := ValidateNavigationURL(t.Url); err != nil {
		return invalidInput("任务起始 URL 不可用: %v", err)
	}
	if len(t.Steps) == 0 {
		return nil
	}
	steps, err := ParseSteps(t.Steps)
	if err != nil {
		// 编排解析失败是用户输入错（400），不是服务端故障：裸 error 会落到
		// baErrToResponse 的 default 分支变成 500，把「你提交的 steps 坏了」藏成内部错误。
		return invalidInput("%v", err)
	}
	for i, s := range steps {
		if s.Action != "open_tab" {
			continue
		}
		target := strings.TrimSpace(s.Target)
		if target == "" {
			continue // 回退 task.Url，已在函数开头校验
		}
		if err := ValidateNavigationURL(target); err != nil {
			return invalidInput("编排第 %d 步（open_tab）目标地址不可用: %v", i+1, err)
		}
	}
	return nil
}

// normalizeNavigationHost 主机名归一：小写、去尾部点（host. 与 host 在 DNS 上等价）、
// 去 IPv6 zone（fe80::1%eth0 的 zone 不影响地址段判定）。
func normalizeNavigationHost(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	if i := strings.LastIndexByte(h, '%'); i >= 0 {
		h = h[:i] // IPv6 zone
	}
	h = strings.TrimRight(h, ".")
	return h
}

// parseIPLiteral 解析 IP 字面量，含浏览器接受的 inet_aton 退化写法
// （http://2130706433/、http://0x7f000001/、http://127.1/ 都是 127.0.0.1）。
// 只做解析，不做策略判定；策略统一交给 urlguard.CheckIP。
func parseIPLiteral(host string) net.IP {
	if ip := net.ParseIP(host); ip != nil {
		return ip
	}
	parts := strings.Split(host, ".")
	if len(parts) < 1 || len(parts) > 4 {
		return nil
	}
	vals := make([]uint64, len(parts))
	for i, p := range parts {
		if p == "" {
			return nil
		}
		v, err := strconv.ParseUint(p, 0, 32) // base 0：0x 十六进制、前导 0 八进制
		if err != nil {
			return nil
		}
		vals[i] = v
	}
	var n uint64
	switch len(vals) {
	case 1:
		if vals[0] > 0xffffffff {
			return nil
		}
		n = vals[0]
	case 2:
		if vals[0] > 0xff || vals[1] > 0xffffff {
			return nil
		}
		n = vals[0]<<24 | vals[1]
	case 3:
		if vals[0] > 0xff || vals[1] > 0xff || vals[2] > 0xffff {
			return nil
		}
		n = vals[0]<<24 | vals[1]<<16 | vals[2]
	default:
		for _, v := range vals {
			if v > 0xff {
				return nil
			}
		}
		n = vals[0]<<24 | vals[1]<<16 | vals[2]<<8 | vals[3]
	}
	ip := make(net.IP, 4)
	binary.BigEndian.PutUint32(ip, uint32(n))
	return ip
}

// allNumericLabels host 的每一段都是纯十进制数字（含空段以外的所有段）。
func allNumericLabels(host string) bool {
	parts := strings.Split(host, ".")
	if len(parts) == 0 {
		return false
	}
	for _, p := range parts {
		if p == "" {
			return false
		}
		for _, r := range p {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}

// metadataHosts 云厂商元数据服务的公开主机名。IP 字面量（169.254.169.254 /
// fd00:ec2::254）由 urlguard 的保留段判定覆盖；这里补的是「名字」这一层。
var metadataHosts = map[string]struct{}{
	"metadata":                      {},
	"metadata.google.internal":      {},
	"metadata.goog":                 {},
	"instance-data":                 {},
	"instance-data.ec2.internal":    {},
	"metadata.azure.com":            {},
	"metadata.azure.internal":       {},
	"metadata.tencentyun.com":       {},
	"metadata.tencent.internal":     {},
	"metadata.platform.equinix":     {},
	"metadata.oraclecloud.internal": {},
}

// privateHostSuffixes 只在内网有意义的保留后缀（RFC 6761/6762/8375 与常见内网习惯命名）。
var privateHostSuffixes = []string{
	".localhost",
	".local",
	".localdomain",
	".internal",
	".intranet",
	".lan",
	".home.arpa",
	".corp",
}

// isPrivateHostname 主机名层面的私网判据。单标签主机名（http://wiki/）只可能由内网 DNS
// 解析，公网根域里不存在——不拦它等于给「内网短名」留了一条稳定通道。
func isPrivateHostname(host string) bool {
	if _, ok := metadataHosts[host]; ok {
		return true
	}
	if host == "localhost" {
		return true
	}
	for _, suffix := range privateHostSuffixes {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return !strings.Contains(host, ".")
}

// privateHostAllowlist 运维显式放行的私网目的地（BROWSER_ALLOW_PRIVATE_HOSTS）。
// 每次调用重新读环境变量：配置变更无需重启，测试用 t.Setenv 也不会被进程级缓存串味。
type privateHostAllowlist struct {
	names     map[string]struct{}
	wildcards []string // 存 ".example.com" 形态（匹配子域，不匹配裸域）
	ips       []net.IP
	nets      []*net.IPNet
}

func (a privateHostAllowlist) allowsName(host string) bool {
	if _, ok := a.names[host]; ok {
		return true
	}
	for _, suffix := range a.wildcards {
		if strings.HasSuffix(host, suffix) && len(host) > len(suffix) {
			return true
		}
	}
	return false
}

func (a privateHostAllowlist) allowsIP(ip net.IP) bool {
	for _, want := range a.ips {
		if want.Equal(ip) {
			return true
		}
	}
	for _, n := range a.nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// loadPrivateHostAllowlist 解析环境变量。非法条目跳过（记 Warn 的代价高于收益：
// 这条路径在每次任务创建/执行时都会走）。
func loadPrivateHostAllowlist() privateHostAllowlist {
	out := privateHostAllowlist{names: map[string]struct{}{}}
	for _, entry := range strings.Split(os.Getenv(browserAllowPrivateHostsEnv), ",") {
		entry = normalizeNavigationHost(entry)
		if entry == "" {
			continue
		}
		// 允许写 host:port（运维习惯按监听地址抄），端口对目的地判定无意义。
		if h, _, err := net.SplitHostPort(entry); err == nil && h != "" {
			entry = normalizeNavigationHost(h)
		}
		if strings.HasPrefix(entry, "*.") {
			out.wildcards = append(out.wildcards, entry[1:])
			continue
		}
		if strings.Contains(entry, "/") {
			if _, n, err := net.ParseCIDR(entry); err == nil {
				out.nets = append(out.nets, n)
				continue
			}
		}
		if ip := parseIPLiteral(entry); ip != nil {
			out.ips = append(out.ips, ip)
			continue
		}
		out.names[entry] = struct{}{}
	}
	return out
}

// validateNavigateTarget 是执行面最后一道导航闸：Brain 生成的 open_tab target
// 来自不可信页面快照，必须在向扩展下发任何帧之前复核；与创建面共用同一策略。
func validateNavigateTarget(ctx context.Context, task *model.BrowserTask, raw string) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	_ = task // 任务级域名约束当前由 BROWSER_ALLOW_PRIVATE_HOSTS/URL 策略承载
	return ValidateNavigationURL(raw)
}
