package app

import (
	"context"
	"time"

	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"gorm.io/gorm"
)

func InitAIReplyRecoveryRuntime(database *gorm.DB, ingress *service.InboxIngressService) *service.AIReplyRecoveryWorker {
	if database == nil || ingress == nil {
		logger.Warnf("[AIReplyRecovery] 缺少数据库或入站服务，持久补偿未装配")
		return nil
	}
	store := repository.NewAIReplyRecoveryRepository(database)
	ingress.SetAIReplyRecoveryRecorder(store)
	worker := service.NewAIReplyRecoveryWorker(store, ingress)
	if err := worker.Start(context.Background()); err != nil {
		logger.Warnf("[AIReplyRecovery] 持久补偿启动失败：%v", err)
		return nil
	}
	logger.Infof("[AIReplyRecovery] 持久补偿已装配")
	return worker
}

func StopAIReplyRecoveryRuntime(worker *service.AIReplyRecoveryWorker) {
	if worker == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := worker.Stop(ctx); err != nil {
		logger.Warnf("[AIReplyRecovery] 持久补偿停止超时：%v", err)
	}
}
