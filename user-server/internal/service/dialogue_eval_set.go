package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"hivemtk-user/internal/aiagent/eval"
	"hivemtk-user/internal/model"
)

func (s *DialogueEvalService) ImportEvalSetCSV(ctx context.Context, name, csvText string) (*model.DialogueEvalSet, error) {
	if strings.TrimSpace(csvText) == "" {
		return nil, fmt.Errorf("CSV 内容为空")
	}
	samples, err := eval.ImportDialogueCSV(strings.NewReader(csvText))
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(samples)
	if err != nil {
		return nil, fmt.Errorf("样本序列化失败: %w", err)
	}
	if strings.TrimSpace(name) == "" {
		name = "imported_eval_set"
	}
	set := &model.DialogueEvalSet{Name: name, SampleCount: len(samples), Payload: string(payload)}
	if err := s.repo.CreateSet(ctx, set); err != nil {
		return nil, fmt.Errorf("落库失败: %w", err)
	}
	return set, nil
}

func (s *DialogueEvalService) ListEvalSets(ctx context.Context, limit int) ([]model.DialogueEvalSet, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	return s.repo.ListSets(ctx, limit)
}

func (s *DialogueEvalService) ExportEvalSetCSV(ctx context.Context, id uint) (string, *model.DialogueEvalSet, error) {
	set, err := s.repo.GetSet(ctx, id)
	if err != nil {
		return "", nil, fmt.Errorf("评测集不存在")
	}
	var samples []eval.DialogueSample
	if err := json.Unmarshal([]byte(set.Payload), &samples); err != nil {
		return "", nil, fmt.Errorf("评测集载荷损坏: %w", err)
	}
	var buf strings.Builder
	if err := eval.ExportDialogueCSV(&buf, samples); err != nil {
		return "", nil, err
	}
	return buf.String(), set, nil
}

func (s *DialogueEvalService) loadEvalSetSamples(ctx context.Context, id uint) ([]eval.DialogueSample, error) {
	set, err := s.repo.GetSet(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("评测集 %d 不存在", id)
	}
	var samples []eval.DialogueSample
	if err := json.Unmarshal([]byte(set.Payload), &samples); err != nil {
		return nil, fmt.Errorf("评测集载荷损坏: %w", err)
	}
	if len(samples) == 0 {
		return nil, fmt.Errorf("评测集 %d 为空", id)
	}
	return samples, nil
}
