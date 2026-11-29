// Package text 提供文本处理工具
package text

import (
	"strings"
	"unicode/utf8"
)

// StripHTML 简单 HTML 标签剥离(含移除 script/style 块)
func StripHTML(html string) string {
	html = StripBetween(html, "<script", "</script>")
	html = StripBetween(html, "<style", "</style>")

	var result strings.Builder
	inTag := false
	for _, r := range html {
		if r == '<' {
			inTag = true
			continue
		}
		if r == '>' {
			inTag = false
			result.WriteRune(' ')
			continue
		}
		if !inTag {
			result.WriteRune(r)
		}
	}
	return strings.TrimSpace(result.String())
}

// StripBetween 移除 start..end(含)之间所有成对出现的段落
func StripBetween(s, start, end string) string {
	for {
		si := strings.Index(s, start)
		if si < 0 {
			return s
		}
		ei := strings.Index(s[si:], end)
		if ei < 0 {
			return s
		}
		s = s[:si] + s[si+ei+len(end):]
	}
}

// TruncateUTF8Bytes 按字节上限截断，但截断点回退到 rune 边界并清洗非法字节。
//
// 收件箱预览等场景按字节限长（列宽/varchar），直接 s[:limit] 会把 3 字节 CJK
// 字符切半；PostgreSQL 拒收非法 UTF-8（22021），在事务里会导致整条入站消息
// 回滚。与 repository 的 truncateUTF8Safe 同口径。
func TruncateUTF8Bytes(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.ToValidUTF8(s[:cut], "")
}

// Truncate 截断字符串到 max 字符,超出部分用 "…" 补足
func Truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
