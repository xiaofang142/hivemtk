package cron

import (
	"context"

	kbservice "hivemtk-user/internal/aiagent/knowledge/service"
	"hivemtk-user/internal/pkg/utils/logger"
)

func KBStaleProcessingSweeper(sweep func(ctx context.Context) (int64, error)) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		if sweep == nil {
			return nil
		}
		marked, err := sweep(ctx)
		if err != nil {
			return err
		}
		if marked > 0 {
			logger.Infof("[KBRecovery] 本轮收敛 %d 篇卡在处理中的文档", marked)
		}
		return nil
	}
}

func RegisterKBStaleProcessingSweepTask(kb *kbservice.KnowledgeBaseService) {
	if kb == nil {
		return
	}
	mgr := GetTaskManager()
	_, err := mgr.AddTask("0 */10 * * * *", mgr.goTask("kb_stale_processing_sweep", func(ctx context.Context) {
		if err := fanoutTask(ctx, KBStaleProcessingSweeper(kb.SweepStaleProcessingDocuments)); err != nil {
			logger.Warnf("[KBRecovery] 卡死文档扫描失败: %v", err)
		}
	}))
	if err != nil {
		logger.Warnf("[KBRecovery] 注册定时任务失败: %v", err)
	}
}
