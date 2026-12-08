package app

import (
	"context"
	"time"

	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"gorm.io/gorm"
)

func InitVisitorIngressOutboxRuntime(database *gorm.DB, ingress *service.InboxIngressService) *service.VisitorIngressOutboxWorker {
	if database == nil || ingress == nil {
		logger.Warnf("[VisitorIngress] 缺少数据库或入站服务，持久重试未装配")
		return nil
	}
	worker := service.NewVisitorIngressOutboxWorker(
		repository.NewVisitorIngressOutboxRepository(database),
		service.InboxIngressReplayer(ingress),
	)
	if err := worker.Start(context.Background()); err != nil {
		logger.Warnf("[VisitorIngress] 持久重试启动失败：%v", err)
		return nil
	}
	logger.Infof("[VisitorIngress] 持久重试已装配")
	return worker
}

func StopVisitorIngressOutboxRuntime(worker *service.VisitorIngressOutboxWorker) {
	if worker == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := worker.Stop(ctx); err != nil {
		logger.Warnf("[VisitorIngress] 持久重试停止超时：%v", err)
	}
}
