package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"hivemtk-user/internal/pkg/utils/logger"
)

const (
	knowledgeProcessingSweepBatchSize = 100
	knowledgeProcessingStaleFactor    = 2
)

func (s *KnowledgeBaseService) SweepStaleProcessingDocuments(ctx context.Context) (int64, error) {
	if s.docs == nil {
		return 0, errors.New("知识库文档仓储未装配")
	}
	staleAfter := knowledgeProcessingStaleFactor * AsyncProcessingTimeout()
	cutoff := time.Now().Add(-staleAfter)
	errMsg := fmt.Sprintf("处理超时（超过 %d 分钟无进展），请重新导入", int(staleAfter.Minutes()))

	var marked int64
	var afterID uint
	var sweepErrs []error
	for {
		ids, err := s.docs.ListStaleProcessingIDs(ctx, cutoff, afterID, knowledgeProcessingSweepBatchSize)
		if err != nil {
			return marked, errors.Join(append(sweepErrs, err)...)
		}
		if len(ids) == 0 {
			return marked, errors.Join(sweepErrs...)
		}
		for _, id := range ids {
			afterID = id
			failed, err := s.docs.FailStaleProcessing(ctx, id, cutoff, errMsg)
			if err != nil {
				sweepErrs = append(sweepErrs, fmt.Errorf("文档 %d: %w", id, err))
				continue
			}
			if failed {
				marked++
				logger.Warnf("[KBRecovery] 文档 %d 处理超时，已标记失败", id)
			}
		}
	}
}
