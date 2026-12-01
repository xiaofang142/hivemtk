package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"hivemtk-user/internal/model"
)

// SageX 安装绑定（installation）管理。
//
// 本文件只负责 installation 的增删改查，供管理端核对哪些机器绑在哪个账号上。
// 消息上报统一走 POST /api/channelbus/gateway。

// SageXMaxInstallationIDLength mirrors the installation_id varchar(100) schema contract.
const SageXMaxInstallationIDLength = 100

var (
	// ErrSageXInvalidEnvelope 入参为空或安装绑定 ID 缺失。
	ErrSageXInvalidEnvelope = errors.New("sagex: invalid envelope")
)

// SageXStyleMessage 是 Android 通知里 StyleSpan 展开后的单条消息。
//
// 上报链路虽已删除，但这个结构仍是 lead_notification_normalize.go 的输入契约
// （校验/分析已上报的 raw_notification 数组时用），因此保留。
type SageXStyleMessage struct {
	Text       string `json:"text"`
	Timestamp  int64  `json:"timestamp"`
	SenderName string `json:"sender_name"`
	SenderKey  string `json:"sender_key"`
	MimeType   string `json:"mime_type"`
	HasDataURI bool   `json:"has_data_uri"`
}

// SageXInstallationStore installation 存储端口（仓储实现）。
type SageXInstallationStore interface {
	Create(ctx context.Context, inst *model.SageXInstallation) error
	CreateIfAbsent(ctx context.Context, inst *model.SageXInstallation) (bool, error)
	Update(ctx context.Context, inst *model.SageXInstallation) error
	GetByID(ctx context.Context, id uint) (*model.SageXInstallation, error)
	GetByInstallationID(ctx context.Context, installationID string) (*model.SageXInstallation, error)
	GetByTenantAndInstallationID(ctx context.Context, tenantID uint, installationID string) (*model.SageXInstallation, error)
	TouchLastSeen(ctx context.Context, id uint, at time.Time) error
}

// SageXUploadService installation 管理服务。
type SageXUploadService struct {
	instRepo SageXInstallationStore
}

// NewSageXUploadService 构造 installation 管理服务。
//
// 历史上这里还接 receiptRepo 与 ingress（上报时代的账本与入栈句柄），
// 上报链路删除后两者不再被本服务使用，构造参数一并收窄。
func NewSageXUploadService(instRepo SageXInstallationStore) *SageXUploadService {
	return &SageXUploadService{instRepo: instRepo}
}

func (s *SageXUploadService) CreateInstallation(ctx context.Context, inst *model.SageXInstallation) error {
	if inst == nil {
		return ErrSageXInvalidEnvelope
	}
	if strings.TrimSpace(inst.Token) == "" {
		inst.Token = generateSageXToken()
	}
	if inst.Status == 0 {
		inst.Status = 1
	}
	return s.instRepo.Create(ctx, inst)
}

func (s *SageXUploadService) UpdateInstallation(ctx context.Context, inst *model.SageXInstallation) error {
	if inst == nil || inst.ID == 0 {
		return ErrSageXInvalidEnvelope
	}
	return s.instRepo.Update(ctx, inst)
}

func (s *SageXUploadService) GetInstallationByID(ctx context.Context, id uint) (*model.SageXInstallation, error) {
	return s.instRepo.GetByID(ctx, id)
}

func (s *SageXUploadService) GetInstallationByInstallationID(ctx context.Context, installationID string) (*model.SageXInstallation, error) {
	return s.instRepo.GetByInstallationID(ctx, installationID)
}

func generateSageXToken() string {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "sx_" + hex.EncodeToString([]byte(time.Now().UTC().Format(time.RFC3339Nano)))
	}
	return "sx_" + hex.EncodeToString(buf)
}
