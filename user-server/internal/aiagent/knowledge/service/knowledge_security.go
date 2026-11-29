// Package service 知识库子域 —— 安全/输入校验
//
// URL 校验(SSRF 防护)+ HTML 标签剥离等安全相关函数；
// 本文件保留为薄包装以维持外部兼容。
package service

import (
	"hivemtk-user/internal/pkg/urlguard"
	"hivemtk-user/internal/pkg/utils/text"
)

// validateURL URL 导入的出站校验（F-S064-01）：网段判据统一委托 urlguard
// 单一事实源（scheme 仅 http/https；拒绝环回/私网/链路本地/CGNAT/云元数据）。
// 旧实现只拦 loopback/private/link-local，漏拒 CGNAT 与 0.0.0.0/8。
func validateURL(rawURL string) error {
	return urlguard.ValidatePublicHTTPURL(rawURL)
}

func stripHTML(html string) string {
	return text.StripHTML(html)
}
