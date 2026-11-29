package mail

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
)

// SMTP 目标的网络类别闸门（审计 F-S053-04）。
//
// 为什么需要：email_smtp.server/port 由租户在配置页填写，两条外发路径都会直接
// 拨号。没有闸门时，任意有 SMTP 配置权限的账号都能把投递指向 127.0.0.1、
// 169.254.169.254（云元数据）、RFC1918 主机或任意端口，用 SMTP banner/报错做内网
// 探测。这里默认只允许公网地址；私网/回环必须由运维显式放行。
const (
	// EnvAllowPrivateSMTP 显式允许 RFC1918/ULA 私网目标（例如企业内网中继）。
	EnvAllowPrivateSMTP = "EMAIL_SMTP_ALLOW_PRIVATE_NETWORKS"
	// EnvAllowLoopbackSMTP 显式允许回环目标（例如本机测试中继）。
	EnvAllowLoopbackSMTP = "EMAIL_SMTP_ALLOW_LOOPBACK"
)

// smtpLookupTimeout 域名解析上限：解析与连接之间不留长时间窗口，也避免
// 一个卡死的 DNS 拖住排水轮。
const smtpLookupTimeout = 5 * time.Second

var (
	// CGNAT/shared address space：云厂商元数据（如 100.100.100.200）也落在这里，
	// 任何 opt-in 都不放行。
	smtpCGNATPrefix = netip.MustParsePrefix("100.64.0.0/10")
	// 明确的元数据地址。169.254.169.254 已被链路本地规则覆盖，fd00:ec2::254
	// （AWS IPv6 IMDS）是 ULA，需要单独钉死，否则 private opt-in 会放行。
	smtpMetadataIPs = []net.IP{
		net.ParseIP("169.254.169.254"),
		net.ParseIP("fd00:ec2::254"),
	}
)

// ValidateSMTPDestination 校验 SMTP 目标是否允许拨号。
//
// 拒绝：未指定地址、组播、链路本地（含云元数据）、CGNAT、以及默认情况下的
// 回环与 RFC1918/ULA 私网。私网/回环仅在对应环境变量为 true 时放行。
//
// 解析失败、无解析结果、或**任一**解析地址不合规都 fail-closed：不能让轮询里
// 一条公网 A 记录掩护另一条内网 AAAA 记录。
func ValidateSMTPDestination(ctx context.Context, host string, port int) error {
	host = strings.TrimSpace(host)
	// IPv6 字面量可能以 [::1]:25 形式出现；这里只接受不带端口的 host 字段。
	host = strings.Trim(host, "[]")
	if host == "" {
		return fmt.Errorf("SMTP 服务器地址为空")
	}
	if port < 1 || port > 65535 {
		return fmt.Errorf("SMTP 端口非法: %d", port)
	}

	allowPrivate := envBool(EnvAllowPrivateSMTP)
	allowLoopback := envBool(EnvAllowLoopbackSMTP)

	if ip := net.ParseIP(host); ip != nil {
		return checkSMTPIP(host, ip, allowPrivate, allowLoopback)
	}

	lookupCtx, cancel := context.WithTimeout(ctx, smtpLookupTimeout)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(lookupCtx, host)
	if err != nil {
		return fmt.Errorf("SMTP 服务器域名解析失败 %q: %w", host, err)
	}
	if len(addrs) == 0 {
		return fmt.Errorf("SMTP 服务器域名 %q 无解析结果", host)
	}
	for _, addr := range addrs {
		if err := checkSMTPIP(host, addr.IP, allowPrivate, allowLoopback); err != nil {
			return err
		}
	}
	return nil
}

func checkSMTPIP(host string, ip net.IP, allowPrivate, allowLoopback bool) error {
	if ip == nil {
		return fmt.Errorf("SMTP 服务器地址无法识别: %q", host)
	}
	for _, meta := range smtpMetadataIPs {
		if ip.Equal(meta) {
			return fmt.Errorf("SMTP 目标 %s 解析到云元数据地址 %s，已拒绝", host, ip)
		}
	}
	switch {
	case ip.IsUnspecified():
		return fmt.Errorf("SMTP 目标 %s 解析到未指定地址 %s，已拒绝", host, ip)
	case ip.IsMulticast() || ip.IsInterfaceLocalMulticast():
		return fmt.Errorf("SMTP 目标 %s 解析到组播地址 %s，已拒绝", host, ip)
	case ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast():
		return fmt.Errorf("SMTP 目标 %s 解析到链路本地地址 %s，已拒绝（含云元数据网段）", host, ip)
	case isSMTPCGNAT(ip):
		return fmt.Errorf("SMTP 目标 %s 解析到运营商级 NAT 地址 %s，已拒绝", host, ip)
	case ip.IsLoopback():
		if !allowLoopback {
			return fmt.Errorf("SMTP 目标 %s 解析到回环地址 %s，已拒绝（如确需本机中继请设置 %s=true）",
				host, ip, EnvAllowLoopbackSMTP)
		}
	case ip.IsPrivate():
		if !allowPrivate {
			return fmt.Errorf("SMTP 目标 %s 解析到私网地址 %s，已拒绝（如确需内网中继请设置 %s=true）",
				host, ip, EnvAllowPrivateSMTP)
		}
	}
	return nil
}

func isSMTPCGNAT(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	return smtpCGNATPrefix.Contains(addr.Unmap())
}

func envBool(name string) bool {
	v, err := strconv.ParseBool(strings.TrimSpace(os.Getenv(name)))
	return err == nil && v
}
