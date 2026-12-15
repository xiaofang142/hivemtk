package model

import (
	"encoding/json"
	"strings"
)

func ParseCRMTags(raw string) []string {
	var values []string
	if json.Unmarshal([]byte(raw), &values) != nil {
		values = strings.FieldsFunc(raw, func(r rune) bool {
			return strings.ContainsRune(",，、;；\r\n", r)
		})
	}
	return UniqueCRMTags(values)
}

func UniqueCRMTags(values []string) []string {
	tags := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		tag := strings.TrimSpace(value)
		key := strings.ToLower(tag)
		if key != "" && !seen[key] {
			seen[key] = true
			tags = append(tags, tag)
		}
	}
	return tags
}

func NormalizeCRMTags(raw string) string {
	encoded, _ := json.Marshal(ParseCRMTags(raw))
	return string(encoded)
}
