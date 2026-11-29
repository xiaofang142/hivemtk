package mail

import (
	"context"
	"strings"
	"testing"
)

// TestValidateSMTPDestination 默认只放行公网；私网/回环需显式 env，元数据/CGNAT
// 任何配置下都不放行（审计 F-S053-04）。
func TestValidateSMTPDestination(t *testing.T) {
	cases := []struct {
		name    string
		host    string
		port    int
		env     string
		wantErr bool
	}{
		{"loopback default", "127.0.0.1", 25, "", true},
		{"loopback allowed", "127.0.0.1", 25, EnvAllowLoopbackSMTP, false},
		{"ipv6 loopback default", "::1", 25, "", true},
		{"metadata default", "169.254.169.254", 80, "", true},
		{"metadata with private opt-in", "169.254.169.254", 80, EnvAllowPrivateSMTP, true},
		{"metadata ipv6 with private opt-in", "fd00:ec2::254", 80, EnvAllowPrivateSMTP, true},
		{"private default", "10.0.0.5", 25, "", true},
		{"private allowed", "10.0.0.5", 25, EnvAllowPrivateSMTP, false},
		{"private 192.168 default", "192.168.1.10", 25, "", true},
		{"ula default", "fd00::1", 25, "", true},
		{"ula allowed", "fd00::1", 25, EnvAllowPrivateSMTP, false},
		{"cgnat always rejected", "100.100.100.200", 80, EnvAllowPrivateSMTP, true},
		{"public", "8.8.8.8", 25, "", false},
		{"localhost default", "localhost", 25, "", true},
		{"localhost allowed", "localhost", 25, EnvAllowLoopbackSMTP, false},
		{"empty host", "", 25, "", true},
		{"port zero", "8.8.8.8", 0, "", true},
		{"port too high", "8.8.8.8", 70000, "", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(EnvAllowPrivateSMTP, "false")
			t.Setenv(EnvAllowLoopbackSMTP, "false")
			if tc.env != "" {
				t.Setenv(tc.env, "true")
			}

			err := ValidateSMTPDestination(context.Background(), tc.host, tc.port)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ValidateSMTPDestination(%q:%d) err = %v, wantErr = %v", tc.host, tc.port, err, tc.wantErr)
			}
		})
	}
}

// TestValidateSMTPDestinationRejectsMixedResolution 任一解析地址不合规就拒绝：
// 一条公网 A 记录不能掩护同一域名下的内网 AAAA。
func TestValidateSMTPDestinationRejectsMixedResolution(t *testing.T) {
	// localhost 在 IPv4/IPv6 双栈环境同时解析出 127.0.0.1 与 ::1，默认都必须拒绝。
	err := ValidateSMTPDestination(context.Background(), "localhost", 25)
	if err == nil {
		t.Fatal("localhost 默认应被拒绝")
	}
	if !strings.Contains(err.Error(), "回环") {
		t.Errorf("错误信息应指出回环地址，实际: %v", err)
	}
}
