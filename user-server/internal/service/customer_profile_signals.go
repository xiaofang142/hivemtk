package service

import (
	"strings"

	"hivemtk-user/internal/model"
)

// profileTranscriptSignals 关键词与语义两重整理对话，产出候选标签。
//
// 画像智能体的职责是「整理用户对话、更新画像池」，不是给对话打分。
// 两重整理的分工：
//   - 关键词整理：画像池与规则词表里明确出现的词，命中即候选，可核对；
//   - 语义整理：画像池里由历史画像沉淀的标签，其词干在对话中出现即候选，
//     覆盖「约酒」「组局」这类没有命中字面词但同义的表达。
//
// 两重产出都只作为候选交给 LLM 复核，不直接落库，避免误命中污染画像。
func profileTranscriptSignals(transcript string, rule *model.CustomerProfileRule) (keywords []string, semantic []string) {
	text := strings.ToLower(strings.TrimSpace(transcript))
	if text == "" || rule == nil {
		return nil, nil
	}
	seen := make(map[string]struct{}, 16)
	appendWord := func(dst *[]string, word string) {
		word = strings.TrimSpace(word)
		if word == "" {
			return
		}
		key := strings.ToLower(word)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		*dst = append(*dst, word)
	}

	for _, word := range rule.Keywords {
		if strings.Contains(text, strings.ToLower(strings.TrimSpace(word))) {
			appendWord(&keywords, strings.TrimSpace(word))
		}
	}
	for _, word := range rule.TagPool {
		w := strings.TrimSpace(word)
		if w == "" || strings.Contains(text, strings.ToLower(w)) {
			continue
		}
		if profileSemanticHit(text, w) {
			appendWord(&semantic, w)
		}
	}
	for _, word := range rule.SemanticKeywords {
		w := strings.TrimSpace(word)
		if w == "" {
			continue
		}
		if sons := profileSemanticTokens(w); len(sons) > 0 {
			for _, token := range sons {
				if strings.Contains(text, token) {
					appendWord(&semantic, w)
					break
				}
			}
			continue
		}
		if strings.Contains(text, strings.ToLower(w)) {
			appendWord(&semantic, w)
		}
	}
	return keywords, semantic
}

// profileSemanticHit 判断画像池标签的语义核心是否在对话中出现。
//
// 画像池标签多为「关注价格」「需求紧迫」这类短语，整词比对几乎必然落空，
// 因此按分隔符与长度切出 2 字以上的片段做包含判断。
func profileSemanticHit(text, tag string) bool {
	for _, token := range profileSemanticTokens(tag) {
		if strings.Contains(text, token) {
			return true
		}
	}
	return false
}

// profileSemanticTokens 把标签切成可独立比对的语义片段。
func profileSemanticTokens(raw string) []string {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	normalized = strings.NewReplacer("关注", "", "行为", "", "需求", "", "倾向", "", "偏好", "", ":", "", "：", "", "、", " ").Replace(normalized)
	fields := strings.FieldsFunc(normalized, func(r rune) bool {
		return r == ' ' || r == ',' || r == '，' || r == '/' || r == '|'
	})
	tokens := make([]string, 0, len(fields))
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if len([]rune(field)) < 2 {
			continue
		}
		tokens = append(tokens, field)
	}
	return tokens
}
