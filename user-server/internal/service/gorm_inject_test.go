package service

import (
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func (s *BridgeOfflineReplayService) WithDB(d *gorm.DB) *BridgeOfflineReplayService {
	s.repo = repository.NewBridgeOfflineReplayRepositoryWithDB(d)
	return s
}

func (s *HandoffChainService) WithDB(d *gorm.DB) *HandoffChainService {
	s.repo = repository.NewHandoffChainRepositoryWithDB(d)
	return s
}

func (s *KnowledgeUpdateService) WithDB(d *gorm.DB) *KnowledgeUpdateService {
	s.repo = repository.NewKBDocumentChunkRepositoryWithDB(d)
	return s
}
