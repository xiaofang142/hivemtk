package llm

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var (
	ErrLLMOutputTruncated = errors.New("模型输出被长度截断")
	ErrLLMOutputFiltered  = errors.New("模型输出被过滤")
	ErrLLMOutputInvalid   = errors.New("模型输出校验失败")
)

var evidenceIDPattern = regexp.MustCompile(`hub:[0-9]+`)

type OutputValidator func(content string) error

func CheckGenerateResult(result GenerateResult, validators ...OutputValidator) (GenerateResult, error) {
	switch result.FinishReason {
	case "length":
		return GenerateResult{}, modelOutputFailure("output_truncated", "response_metadata", "output_completeness", ErrLLMOutputTruncated)
	case "content_filter":
		return GenerateResult{}, modelOutputFailure("output_filtered", "response_metadata", "output_completeness", ErrLLMOutputFiltered)
	}
	if strings.TrimSpace(result.Content) == "" {
		return GenerateResult{}, modelOutputFailure("output_empty", "local_validator", "output_content", nil)
	}
	for _, validate := range validators {
		if validate == nil {
			continue
		}
		if err := validate(result.Content); err != nil {
			return GenerateResult{}, err
		}
	}
	return result, nil
}

func ValidateJSONOutput(content string) error {
	var payload any
	if err := json.Unmarshal([]byte(content), &payload); err != nil {
		return modelOutputFailure("json_syntax_invalid", "local_json_parser", "output_json", err)
	}
	return nil
}

func ValidateAllowedEvidenceIDs(content string, allowed map[string]bool) error {
	for _, id := range evidenceIDPattern.FindAllString(content, -1) {
		if !allowed[id] {
			return fmt.Errorf("%w: 未授权证据 ID", ErrLLMOutputInvalid)
		}
	}
	return nil
}

func ValidateForbiddenSubstrings(content string, forbidden []string) error {
	for _, fragment := range forbidden {
		if fragment != "" && strings.Contains(content, fragment) {
			return fmt.Errorf("%w: 命中禁止片段", ErrLLMOutputInvalid)
		}
	}
	return nil
}
