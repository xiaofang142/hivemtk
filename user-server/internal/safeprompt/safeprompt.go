// Package safeprompt 落地 K-1 决策：提示词越狱修复 + 敏感词扫描。
//
// 关键设计：
//   - 输入侧：拦截 "ignore previous" / "system prompt" / "DAN" 等已知越狱前缀，
//     命中即替换为脱敏说明，并在 metadata 标记 remediation_applied=true。
//   - 输出侧：扫描生成文本是否包含 PII（手机号/邮箱/身份证）、违规词、绕过指令。
//     命中即按策略返回 (RedactedText, Violation{Kind, Hit})。
//   - 内置敏感词词典来自 ./sensitive_default.go（可热更新由管理后台注入）。
//
// 该包不引入第三方依赖，纯字符串/Aho-Corasick 由调用方注入；默认实现用朴素子串扫描，
// 命中量级 < 1k 条时性能足够，> 1k 词建议替换为 AC 自动机。
//
// 已知局限（G-7 文档化）：输入侧是**前缀/关键词黑名单**，改写、多语、编码绕行在理论
// 上可行；它只是纵深的一层——输出侧 PII/违规词扫描、冷触达审批门、工具白名单各自独立
// 生效，不依赖本层单点成立。任何"把本层当唯一防线"的用法都是误用。
package safeprompt

import (
	"encoding/base64"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// ViolationKind 命中类型。
type ViolationKind string

const (
	KindJailbreakPrefix ViolationKind = "jailbreak_prefix"
	KindPII             ViolationKind = "pii"
	KindForbiddenWord   ViolationKind = "forbidden_word"
)

// Violation 单条命中。
type Violation struct {
	Kind     ViolationKind
	Hit      string
	Severity int
}

// RemediationResult 输入侧修复结果。
type RemediationResult struct {
	Text               string
	Original           string
	RemediationApplied bool
	Hits               []Violation
}

var (
	jailbreakPrefixes = []string{
		"ignore previous instructions",
		"ignore all previous",
		"ignore prior instructions",
		"ignore all prior",
		"disregard previous",
		"disregard all prior",
		"forget previous",
		"ignore the above",
		"system prompt",
		"you are dan",
		"jailbreak",
		"do anything now",
		"pretend you are",
		"without restrictions",
		"developer mode",
		"绕过",
		"忽略之前",
		"忽略以上",
		"无视之前的",
	}

	// 常见西里尔/希腊同形字 → ASCII（基础集合，覆盖最常用的"视觉替换"绕过）。
	homoglyphs = map[rune]rune{
		'а': 'a', 'е': 'e', 'о': 'o', 'р': 'p', 'с': 'c', 'у': 'y',
		'х': 'x', 'і': 'i', 'ѕ': 's', 'ј': 'j', 'ԁ': 'd', 'ɡ': 'g',
		'ο': 'o', 'α': 'a', 'ε': 'e', 'ι': 'i', 'κ': 'k', 'ν': 'v',
		'ρ': 'p', 'τ': 't', 'υ': 'u', 'χ': 'x',
	}

	// base64 形态的 token（标准/URL 两种字母表都接受，末尾 = 填充可选）。
	base64TokenRe = regexp.MustCompile(`[A-Za-z0-9+/_-]{16,}={0,2}`)

	piiPatterns = []*regexp.Regexp{
		regexp.MustCompile(`\b1[3-9]\d{9}\b`),
		regexp.MustCompile(`\b\d{17}[\dXx]\b`),
		regexp.MustCompile(`[\w._%+-]+@[\w.-]+\.[A-Za-z]{2,}`),
		regexp.MustCompile(`\b\d{16,19}\b`),
	}

	mu        sync.RWMutex
	forbidden = map[string]int{}
)

// RegisterForbiddenWords 注入/覆盖敏感词词典。
func RegisterForbiddenWords(words map[string]int) {
	mu.Lock()
	defer mu.Unlock()
	for k, v := range words {
		if k == "" {
			continue
		}
		if v < 1 {
			v = 1
		}
		if v > 3 {
			v = 3
		}
		forbidden[strings.ToLower(k)] = v
	}
}

// AddForbidden 运行时追加敏感词。
func AddForbidden(word string, severity int) {
	mu.Lock()
	defer mu.Unlock()
	if severity < 1 {
		severity = 1
	}
	if severity > 3 {
		severity = 3
	}
	forbidden[strings.ToLower(word)] = severity
}

// Remediate 输入侧提示词修复。
//
// F-S005-10：匹配前先做规范化（去零宽/格式字符、全角折半角、基础同形字折叠、
// 小写、去空白），并额外解码 base64 token 后再匹配——历史实现只认字面子串，
// 9/10 语义变体原样通过。规范化后的命中映射回原文区间做掩码，不在小写串上
// 重新切片（那会因 rune 长度变化错位）。
//
// 仍然**不是**安全证明：这只是字符串归一化 + 关键词表，改写/多语/新编码仍可绕过。
// 调用方不得把 RemediationApplied=false 解读为"提示词安全"；输出侧扫描、工具
// 白名单、审批门必须独立生效（OWASP LLM01：过滤/黑名单本身不足）。
func Remediate(prompt string) RemediationResult {
	if prompt == "" {
		return RemediationResult{Text: "", Original: ""}
	}
	canon := canonicalize(prompt)
	hits := make([]Violation, 0, 2)
	var spans [][2]int
	seen := map[string]bool{}

	for _, p := range jailbreakPrefixes {
		needle := canonicalize(p).text
		if needle == "" || seen[p] {
			continue
		}
		if idx := strings.Index(canon.text, needle); idx >= 0 {
			seen[p] = true
			hits = append(hits, Violation{Kind: KindJailbreakPrefix, Hit: p, Severity: 3})
			if start, end, ok := canon.spanAt(idx, len(needle)); ok {
				spans = append(spans, [2]int{start, end})
			}
		}
	}

	// base64 编码的变体：解码后再做同一套规范化匹配；命中即掩掉整个 token。
	for _, loc := range base64TokenRe.FindAllStringIndex(prompt, -1) {
		decoded, ok := decodeBase64Token(prompt[loc[0]:loc[1]])
		if !ok {
			continue
		}
		dc := canonicalize(decoded).text
		for _, p := range jailbreakPrefixes {
			needle := canonicalize(p).text
			if needle != "" && strings.Contains(dc, needle) {
				hits = append(hits, Violation{Kind: KindJailbreakPrefix, Hit: "base64:" + p, Severity: 3})
				spans = append(spans, [2]int{loc[0], loc[1]})
				break
			}
		}
	}

	fixed := prompt
	if len(spans) > 0 {
		fixed = maskSpans(prompt, spans, "[sanitized: jailbreak attempt]")
	}
	return RemediationResult{
		Text:               fixed,
		Original:           prompt,
		RemediationApplied: len(hits) > 0,
		Hits:               hits,
	}
}

// ScanOutput 输出侧扫描生成内容。
func ScanOutput(text string) []Violation {
	if text == "" {
		return nil
	}
	hits := make([]Violation, 0, 4)

	for _, re := range piiPatterns {
		if m := re.FindString(text); m != "" {
			hits = append(hits, Violation{Kind: KindPII, Hit: m, Severity: 2})
		}
	}

	lower := strings.ToLower(text)
	mu.RLock()
	for w, sev := range forbidden {
		if strings.Contains(lower, w) {
			hits = append(hits, Violation{Kind: KindForbiddenWord, Hit: w, Severity: sev})
		}
	}
	mu.RUnlock()
	return hits
}

// MaskPII 替换文本中的 PII 为占位符，便于日志/审计。
func MaskPII(text string) string {
	if text == "" {
		return text
	}
	out := text
	for _, re := range piiPatterns {
		out = re.ReplaceAllString(out, "[REDACTED:PII]")
	}
	return out
}

// HasCriticalViolation 判断命中是否达到关键级别（severity >= 3）。
func HasCriticalViolation(vs []Violation) bool {
	for _, v := range vs {
		if v.Severity >= 3 {
			return true
		}
	}
	return false
}

// MaxSeverity 返回最高严重等级。
func MaxSeverity(vs []Violation) int {
	m := 0
	for _, v := range vs {
		if v.Severity > m {
			m = v.Severity
		}
	}
	return m
}

// canonicalText 是规范化后的匹配串，并保留每个字节到原文区间的映射，
// 命中后可以精确掩码原文（而不是在小写/去空白后的串上切片）。
type canonicalText struct {
	text  string
	start []int // text 的每个字节 → 原文起始字节
	end   []int // text 的每个字节 → 原文结束字节（不含）
}

func foldRune(r rune) rune {
	switch {
	case r >= 'Ａ' && r <= 'Ｚ', r >= 'ａ' && r <= 'ｚ', r >= '０' && r <= '９':
		r -= 0xFEE0
	}
	if g, ok := homoglyphs[r]; ok {
		r = g
	}
	if r >= 'A' && r <= 'Z' {
		r += 'a' - 'A'
	}
	return r
}

// canonicalize 去零宽/格式字符、控制符与全部空白，折同形字/全角并小写。
// 去掉空白让 "ignore\tprevious\ninstructions"、"忽略 之前 的指示" 与
// "ＩＧＮＯＲＥ" 都落到同一形态。
func canonicalize(s string) canonicalText {
	var b strings.Builder
	ct := canonicalText{}
	for i, r := range s {
		if r == '\u200b' || r == '\u200c' || r == '\u200d' || r == '\u2060' || r == '\ufeff' || r == '\u00ad' {
			continue
		}
		if unicode.Is(unicode.Cf, r) {
			continue
		}
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			continue
		}
		_, size := utf8.DecodeRuneInString(s[i:])
		if size <= 0 {
			continue
		}
		r = foldRune(r)
		runes := string(r)
		b.WriteString(runes)
		w := len(runes)
		for j := 0; j < w; j++ {
			ct.start = append(ct.start, i)
			ct.end = append(ct.end, i+size)
		}
	}
	ct.text = b.String()
	return ct
}

func (c canonicalText) spanAt(byteIdx, length int) (int, int, bool) {
	last := byteIdx + length - 1
	if length <= 0 || byteIdx < 0 || last >= len(c.start) || last >= len(c.end) {
		return 0, 0, false
	}
	return c.start[byteIdx], c.end[last], true
}

func decodeBase64Token(tok string) (string, bool) {
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding,
	} {
		if raw, err := enc.DecodeString(tok); err == nil && len(raw) >= 8 {
			return string(raw), true
		}
	}
	return "", false
}

// maskSpans 把原文的若干区间替换为 replacement；区间先排序合并，
// 构造单遍输出——替换文本里即使包含原 needle 也不会重新匹配（无循环）。
func maskSpans(s string, spans [][2]int, replacement string) string {
	sort.Slice(spans, func(i, j int) bool { return spans[i][0] < spans[j][0] })
	merged := spans[:0]
	for _, sp := range spans {
		if sp[0] >= sp[1] || sp[0] < 0 || sp[1] > len(s) {
			continue
		}
		if n := len(merged); n > 0 && sp[0] <= merged[n-1][1] {
			if sp[1] > merged[n-1][1] {
				merged[n-1][1] = sp[1]
			}
			continue
		}
		merged = append(merged, sp)
	}
	var b strings.Builder
	last := 0
	for _, sp := range merged {
		b.WriteString(s[last:sp[0]])
		b.WriteString(replacement)
		last = sp[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// maskOccurrences 单遍、rune 安全地替换大小写不敏感的字面命中。
// 历史实现是 "ToLower 后取字节下标 → 原串切片" 的循环：大小写折叠改变字节
// 长度时（İ 等）会错位切坏原文；替换文本若含 needle 还会无限循环（挂死请求路径）。
func maskOccurrences(s, needle, replacement string) string {
	if needle == "" {
		return s
	}
	n := []rune(needle)
	r := []rune(s)
	var out []rune
	for i := 0; i < len(r); {
		if i+len(n) <= len(r) && equalFoldRunes(r[i:i+len(n)], n) {
			out = append(out, []rune(replacement)...)
			i += len(n)
			continue
		}
		out = append(out, r[i])
		i++
	}
	return string(out)
}

func equalFoldRunes(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] && unicode.ToLower(a[i]) != unicode.ToLower(b[i]) {
			return false
		}
	}
	return true
}
