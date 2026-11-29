package service

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	bizerr "hivemtk-user/internal/domain/errors"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/storage"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"
)

// backupExtraTables 是导出/恢复共认的扩表清单（data.json 键 → 数据库表名）。
// 两端必须同源：历史上恢复端认 23 张而导出端只写 3 张，导致恢复对缺表静默
// no-op 并最终报 completed（备份实际残缺）。任何一端变更都必须同步另一端。
var backupExtraTables = []struct {
	key       string
	tableName string
}{
	{"mfa", "user_mfa"},
	{"obs_config", "obs_config"},
	{"email_accounts", "email_accounts"},
	{"email_jobs", "email_jobs"},
	{"dnc", "customer_do_not_contact"},
	{"system_config", "system_config"},
	{"webhook_subscriptions", "webhook_subscriptions"},
	{"password_history", "password_history"},

	{"customer_sessions", "customer_sessions"},
	{"messages", "message"},
	{"csat_scores", "csat_surveys"},
	{"customers", "customers"},
	{"agent_statuses", "agent_statuses"},
	{"alert_rules", "alert_rules"},
	{"automation_rules", "automation_rules"},
	{"bridge_accounts", "bridge_accounts"},
	{"operation_logs", "operation_logs"},
	{"login_events", "login_events"},
	{"security_alerts", "security_alerts"},
	{"password_reset_tokens", "password_reset_tokens"},
	// 史上无 "prompts" 表（迁移与 model 均不存在；真实表为 prompt_templates/
	// prompt_ab_tests/prompt_candidates）。AUD 批误加入此 stale 条目后导出端
	// DumpTable("prompts") 必返 42P01，全量备份全部 failed（2026-11-12 实测）。
	{"ai_agents", "ai_agents"},
	{"feature_flags", "feature_flags"},
}

// BackupService 备份服务
type BackupService struct {
	backupRepo     *repository.BackupRepository
	backupDataRepo repository.BackupDataRepository
}

func validateBackupName(name string) error {
	if name == "" {
		return errors.New("backup_name 不能为空")
	}
	if len(name) > 128 {
		return errors.New("backup_name 长度不能超过 128")
	}
	for _, c := range name {
		isSafe := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '_' || c == '-'
		if !isSafe {
			return fmt.Errorf("backup_name 包含非法字符 %q（仅允许 [A-Za-z0-9_-]）", c)
		}
	}
	return nil
}

// NewBackupServiceWithRepos 创建备份服务实例（仓储由装配层注入）
func NewBackupServiceWithRepos(backupRepo *repository.BackupRepository, backupDataRepo repository.BackupDataRepository) *BackupService {
	return &BackupService{
		backupRepo:     backupRepo,
		backupDataRepo: backupDataRepo,
	}
}

// NewBackupService 兼容旧装配点：绑定全局 DB 的仓储。
func NewBackupService() *BackupService {
	return NewBackupServiceWithRepos(repository.NewBackupRepository(), repository.NewBackupDataRepository())
}

// CreateBackupRequest 创建备份请求
type CreateBackupRequest struct {
	BackupName string           `json:"backup_name" binding:"required"`
	BackupType model.BackupType `json:"backup_type"`
}

// CreateBackup 创建备份
func (s *BackupService) CreateBackup(ctx context.Context, createdBy uint, req *CreateBackupRequest) (*model.Backup, error) {
	backup := &model.Backup{
		BackupName: req.BackupName,
		BackupType: req.BackupType,
		Status:     model.BackupStatusPending,
		CreatedBy:  createdBy,
		StartedAt:  time.Now(),
	}

	if backup.BackupType == "" {
		backup.BackupType = model.BackupTypeFull
	}
	if backup.BackupName == "" {
		backup.BackupName = fmt.Sprintf("backup_%s", time.Now().Format("20060102_150405"))
	}

	if err := validateBackupName(backup.BackupName); err != nil {
		return nil, err
	}

	if err := s.backupRepo.Create(ctx, backup); err != nil {
		return nil, err
	}

	// 后台执行协程拿独立快照：executeBackup 会持续改写状态/路径字段，与调用方共享
	// 同一 *model.Backup 即为数据竞争（go test -race 实证），调用方还可能读到未落库
	// 的中间态。返回原始指针，语义恒为"刚入库的那一行（pending）"。
	// 备份是全实例动作：必须走 SystemScope 才能跨租户读取，否则 on 模式下
	// 隔离 callback 只会导出调用方所属租户的数据，备份"成功"但内容残缺。
	job := *backup
	// utils.SafeGo 收口：备份长任务（导出/压缩/文件 IO）panic 不击穿进程
	utils.SafeGo(ctx, "backup.execute", func(_ context.Context) {
		s.executeBackup(tenant.WithSystemScope(context.WithoutCancel(ctx)), &job)
	})

	return backup, nil
}

// CreateBackupSimple 创建备份（字符串类型入参，供 controller 调用，
// 避免 controller 直接引用 model.BackupType）。
func (s *BackupService) CreateBackupSimple(ctx context.Context, createdBy uint, backupName, backupType string) (*model.Backup, error) {
	return s.CreateBackup(ctx, createdBy, &CreateBackupRequest{
		BackupName: backupName,
		BackupType: ParseBackupType(backupType),
	})
}

// ParseBackupType 把 string 转成 model.BackupType（未知值默认全量备份）
func ParseBackupType(s string) model.BackupType {
	switch s {
	case string(model.BackupTypeFull):
		return model.BackupTypeFull
	case string(model.BackupTypeIncremental):
		return model.BackupTypeIncremental
	case "data", "config":
		return model.BackupTypeFull
	}
	return model.BackupTypeFull
}

func (s *BackupService) executeBackup(ctx context.Context, backup *model.Backup) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("[Backup] executeBackup panic: %v\n%s", r, debug.Stack())
			if backup == nil {
				return
			}
			backup.Status = model.BackupStatusFailed
			backup.ErrorMessage = fmt.Sprintf("backup panic: %v", r)
			if s.backupRepo != nil {
				if err := s.backupRepo.Update(ctx, backup); err != nil {
					logger.Errorf("[backup] update status after panic failed: %v", err)
				}
			}
		}
	}()

	backup.Status = model.BackupStatusRunning
	if err := s.backupRepo.Update(ctx, backup); err != nil {
		logger.Errorf("[backup] update backup status failed: %v", err)
	}

	backupRoot, _ := storage.BackupSource()
	backupDir := filepath.Join(backupRoot, backup.BackupName)
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		backup.Status = model.BackupStatusFailed
		backup.ErrorMessage = err.Error()
		if err := s.backupRepo.Update(ctx, backup); err != nil {
			logger.Errorf("[backup] update backup status failed: %v", err)
		}
		return
	}

	backupFile := filepath.Join(backupDir, fmt.Sprintf("%s.zip", backup.BackupName))
	backup.FilePath = backupFile

	if err := s.backupDatabase(ctx, backupDir); err != nil {
		backup.Status = model.BackupStatusFailed
		backup.ErrorMessage = "数据库备份失败：" + err.Error()
		if err := s.backupRepo.Update(ctx, backup); err != nil {
			logger.Errorf("[backup] update backup status failed: %v", err)
		}
		return
	}

	if err := s.compressBackup(ctx, backupDir, backupFile); err != nil {
		backup.Status = model.BackupStatusFailed
		backup.ErrorMessage = "压缩备份失败：" + err.Error()
		if err := s.backupRepo.Update(ctx, backup); err != nil {
			logger.Errorf("[backup] update backup status failed: %v", err)
		}
		return
	}

	// 备份含 PII 与口令哈希：zip 本体收紧到 0600，与 data.json 同级，
	// 不给同组/其他用户留可读面（AUD-09）。
	if e := os.Chmod(backupFile, 0600); e != nil {
		logger.Warnf("[Backup] 备份文件权限收紧失败 path=%s: %v", backupFile, e)
	}

	if info, err := os.Stat(backupFile); err == nil {
		backup.FileSize = info.Size()
	}

	backup.Status = model.BackupStatusCompleted
	now := time.Now()
	backup.CompletedAt = &now
	if err := s.backupRepo.Update(ctx, backup); err != nil {
		logger.Errorf("[backup] update backup status failed: %v", err)
	}

	// 保留策略：备份成功后清点同型旧备份，防含 PII 的备份无限累积（AUD-05）。
	s.pruneBackups(ctx, backup)
}

// backupRetentionCount 每种备份类型在本机保留的最大份数；超出后删除最旧的
// 目录与记录。备份是运维自救手段，份数无上限既撑爆磁盘也扩大泄露面。
const backupRetentionCount = 30

// pruneBackups 保留策略清扫：同类型只留最新 backupRetentionCount 份。
// 清扫失败只告警不阻断——本次备份已成功落盘，不因清扫把状态改坏。
func (s *BackupService) pruneBackups(ctx context.Context, keep *model.Backup) {
	list, err := s.backupRepo.ListByType(ctx, keep.BackupType)
	if err != nil {
		logger.Warnf("[Backup] 保留策略列举失败 type=%s: %v", keep.BackupType, err)
		return
	}
	excess := len(list) - backupRetentionCount
	if excess <= 0 {
		return
	}
	for _, old := range list[:excess] {
		if old.ID == keep.ID {
			continue
		}
		if err := s.DeleteBackup(ctx, old.ID); err != nil {
			logger.Warnf("[Backup] 保留策略删除旧备份失败 id=%d: %v", old.ID, err)
		}
	}
}

func (s *BackupService) backupDatabase(ctx context.Context, dir string) error {
	data, err := s.exportData(ctx)
	if err != nil {
		return err
	}

	sqlFile := filepath.Join(dir, "data.json")
	return os.WriteFile(sqlFile, data, 0600)
}

func (s *BackupService) exportData(ctx context.Context) ([]byte, error) {
	if s.backupDataRepo == nil {
		return nil, fmt.Errorf("backupDataRepo is nil")
	}

	now := time.Now()

	clues, err := s.backupDataRepo.DumpClues(ctx)
	if err != nil {
		return nil, err
	}

	users, err := s.dumpAllUsers(ctx)
	if err != nil {
		return nil, err
	}

	links, err := s.dumpAllShortLinks(ctx)
	if err != nil {
		return nil, err
	}

	clueCount := jsonArrayLen(clues)
	userCount := jsonArrayLen(users)
	linkCount := jsonArrayLen(links)

	// 扩表与恢复端 backupExtraTables 同源：导出缺键会被恢复端 fail-closed
	// 探针拦下，但与其靠恢复报错，不如导出端就不产生残缺备份（AUD-04）。
	data := map[string]any{
		"backup_time": now.Format("2006-01-02 15:04:05"),
		"version":     "1.0.0",
		"stats": map[string]int{
			"clues":       clueCount,
			"users":       userCount,
			"short_links": linkCount,
		},
		"clues":      rawMessage(clues),
		"users":      rawMessage(users),
		"short_link": rawMessage(links),
	}
	stats := data["stats"].(map[string]int)
	for _, t := range backupExtraTables {
		rows, err := s.backupDataRepo.DumpTable(ctx, t.tableName)
		if err != nil {
			return nil, fmt.Errorf("导出扩表 %s 失败: %w", t.tableName, err)
		}
		data[t.key] = rawMessage(rows)
		stats[t.key] = jsonArrayLen(rows)
	}
	return json.Marshal(data)
}

func rawMessage(b []byte) json.RawMessage {
	if len(b) == 0 {
		return json.RawMessage("[]")
	}
	return json.RawMessage(b)
}

// dumpAllUsers 分页循环已下沉到 repo（keyset 分批，见 backup_data.go DumpUsers）：
// caller 驱动的 offset 分页在导出窗口内有并发写入时整窗漏行（G-10 二次审核）。
func (s *BackupService) dumpAllUsers(ctx context.Context) ([]byte, error) {
	return s.backupDataRepo.DumpUsers(ctx)
}

// dumpAllShortLinks 分页循环已下沉到 repo（keyset 分批，见 DumpShortLinks），
// 理由同 dumpAllUsers。
func (s *BackupService) dumpAllShortLinks(ctx context.Context) ([]byte, error) {
	return s.backupDataRepo.DumpShortLinks(ctx)
}

func jsonArrayLen(b []byte) int {
	if len(b) < 2 {
		return 0
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(b, &arr); err != nil {
		return 0
	}
	return len(arr)
}

func (s *BackupService) compressBackup(ctx context.Context, dir, output string) (err error) {
	zipFile, err := os.Create(output)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := zipFile.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()

	zipWriter := zip.NewWriter(zipFile)
	defer func() {
		if cerr := zipWriter.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()

	return filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		if info.IsDir() || filepath.Ext(path) == ".zip" {
			return nil
		}

		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name, _ = filepath.Rel(dir, path)
		header.Method = zip.Deflate

		writer, err := zipWriter.CreateHeader(header)
		if err != nil {
			return err
		}

		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()

		_, err = io.Copy(writer, file)
		return err
	})
}

// GetBackupList 获取备份列表
func (s *BackupService) GetBackupList(ctx context.Context, page, pageSize int) ([]*model.Backup, int64, error) {
	return s.backupRepo.GetAll(ctx, page, pageSize)
}

// GetBackupByID 获取备份详情
func (s *BackupService) GetBackupByID(ctx context.Context, id uint) (*model.Backup, error) {
	return s.backupRepo.GetByID(ctx, id)
}

// DeleteBackup 删除备份
func (s *BackupService) DeleteBackup(ctx context.Context, id uint) error {
	backup, err := s.backupRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}

	if backup.FilePath != "" {
		// 备份目录内除 zip 外还有 data.json，整目录清除而非只删 zip，
		// 避免含 PII 的明文 json 留在磁盘上（AUD-05/09 一并收口）。
		if e := os.RemoveAll(filepath.Dir(backup.FilePath)); e != nil && !os.IsNotExist(e) {
			logger.Warnf("[Backup] 删除备份目录失败 path=%s: %v", filepath.Dir(backup.FilePath), e)
		}
	}

	return s.backupRepo.Delete(ctx, id)
}

// RestoreService 恢复服务
type RestoreService struct {
	restoreRepo    *repository.RestoreRecordRepository
	backupRepo     *repository.BackupRepository
	backupDataRepo repository.BackupDataRepository
	// updateRecordFn FA-BACKUP-01：状态落库的可注入 seam，默认调 restoreRepo.Update。
	// restoreRepo 是具体指针无法 mock，测试注入返回错误的 fn 验证「状态写失败不与实际数据脱节」。
	updateRecordFn func(ctx context.Context, record *model.RestoreRecord) error
}

// NewRestoreServiceWithRepos 创建恢复服务实例（仓储由装配层注入）
func NewRestoreServiceWithRepos(
	restoreRepo *repository.RestoreRecordRepository,
	backupRepo *repository.BackupRepository,
	backupDataRepo repository.BackupDataRepository,
) *RestoreService {
	svc := &RestoreService{
		restoreRepo:    restoreRepo,
		backupRepo:     backupRepo,
		backupDataRepo: backupDataRepo,
	}
	svc.updateRecordFn = func(ctx context.Context, record *model.RestoreRecord) error {
		return svc.restoreRepo.Update(ctx, record)
	}
	return svc
}

// persistRecord 统一走状态落库 seam；直接构造 RestoreService（未过构造器）的
// 调用方 updateRecordFn 为 nil，此时回落到 restoreRepo.Update，保持既有行为。
func (s *RestoreService) persistRecord(ctx context.Context, record *model.RestoreRecord) error {
	if s.updateRecordFn != nil {
		return s.updateRecordFn(ctx, record)
	}
	if s.restoreRepo != nil {
		return s.restoreRepo.Update(ctx, record)
	}
	return errors.New("restore record repository not initialized")
}

// NewRestoreService 兼容旧装配点：绑定全局 DB 的仓储。
func NewRestoreService() *RestoreService {
	return NewRestoreServiceWithRepos(
		repository.NewRestoreRecordRepository(),
		repository.NewBackupRepository(),
		repository.NewBackupDataRepository(),
	)
}

// RestoreBackupRequest 恢复备份请求
type RestoreBackupRequest struct {
	BackupID uint `json:"backup_id" binding:"required"`
}

// RestoreBackup 恢复备份
func (s *RestoreService) RestoreBackup(ctx context.Context, createdBy uint, req *RestoreBackupRequest) (*model.RestoreRecord, error) {
	backup, err := s.backupRepo.GetByID(ctx, req.BackupID)
	if err != nil {
		return nil, fmt.Errorf("备份记录不存在")
	}
	if backup.Status != model.BackupStatusCompleted {
		// typed 业务码：控制器原样透出「备份未完成，无法恢复」，
		// 而不是让 HandleDBError 把具体原因吞成 INTERNAL_ERROR_6002（2026-11-12 API 实测定位）。
		return nil, bizerr.New(bizerr.CodeConflict, "备份未完成，无法恢复")
	}

	record := &model.RestoreRecord{
		BackupID:   req.BackupID,
		BackupName: backup.BackupName,
		Status:     "pending",
		CreatedBy:  createdBy,
		RestoredAt: time.Now(),
	}

	if err := s.restoreRepo.Create(ctx, record); err != nil {
		return nil, err
	}

	src := *record
	// utils.SafeGo 收口：恢复长任务（解压/写回全租户）panic 不击穿进程（与备份对称）
	utils.SafeGo(ctx, "restore.execute", func(_ context.Context) {
		// 与备份对称：恢复要写回备份覆盖的全部租户，不能被调用方租户截断。
		s.executeRestore(tenant.WithSystemScope(context.WithoutCancel(ctx)), &src, backup)
	})

	return record, nil
}

func (s *RestoreService) executeRestore(ctx context.Context, record *model.RestoreRecord, backup *model.Backup) {
	// FA-BACKUP-01：running 是不可逆阶段（解压/写回）之前的栅栏。落库失败必须中止，
	// 否则数据已写入但任务记录仍是 pending/running，API/运维无法对账也不能安全重试。
	record.Status = "running"
	if e := s.persistRecord(ctx, record); e != nil {
		logger.Errorf("[Restore] running 状态落库失败，中止恢复 recordID=%d: %v", record.ID, e)
		return
	}

	// FA-06：每个恢复任务使用私有工作目录（restore_tmp/restore_task_<id>_<纳秒>），
	// 两次并发恢复不再共用 data.json 互相覆盖/互相删除；成功与失败都只清理自己的目录
	// （defer 兜底），失败残留不再污染下一次恢复。
	_, restoreTmp := storage.BackupSource()
	workDir := filepath.Join(restoreTmp, fmt.Sprintf("restore_task_%d_%d", record.ID, time.Now().UnixNano()))
	if err := os.MkdirAll(workDir, 0700); err != nil {
		s.failRestoreRecord(ctx, record, "创建恢复工作目录失败："+err.Error())
		return
	}
	defer func() {
		if e := os.RemoveAll(workDir); e != nil {
			logger.Warnf("[Restore] 清理任务工作目录失败 dir=%s: %v", workDir, e)
		}
	}()

	if err := s.decompressBackup(ctx, backup.FilePath, workDir); err != nil {
		s.failRestoreRecord(ctx, record, "解压备份失败："+err.Error())
		return
	}

	if err := s.restoreDatabase(ctx, backup, workDir); err != nil {
		s.failRestoreRecord(ctx, record, "数据库恢复失败："+err.Error())
		return
	}

	// FA-BACKUP-01：数据已全部写回，completed 落库失败不能静默。先尝试正常落库；
	// 失败则显式标记 unknown + 可诊断 ErrorMessage 再尝试一次持久化，让查询方识别
	// "数据已写但状态待对账"，不再出现"数据已恢复但记录永远停在 running"的脱节。
	record.Status = "completed"
	if e := s.persistRecord(ctx, record); e != nil {
		record.Status = "unknown"
		record.ErrorMessage = "数据已恢复但完成状态落库失败，需对账：" + e.Error()
		if e2 := s.persistRecord(ctx, record); e2 != nil {
			logger.Errorf("[Restore] completed/unknown 状态均落库失败 recordID=%d: %v / %v", record.ID, e, e2)
		} else {
			logger.Warnf("[Restore] completed 落库失败，已标记 unknown 供对账 recordID=%d: %v", record.ID, e)
		}
	}
}

// failRestoreRecord 统一的失败落库出口。
func (s *RestoreService) failRestoreRecord(ctx context.Context, record *model.RestoreRecord, msg string) {
	record.Status = "failed"
	record.ErrorMessage = msg
	if e := s.persistRecord(ctx, record); e != nil {
		// FA-BACKUP-01：失败状态也写不进去时保持内存态 failed + ErrorMessage 可查，并记录告警
		logger.Errorf("[Restore] 失败状态落库失败 recordID=%d status=failed msg=%s: %v", record.ID, msg, e)
	}
}

// FA-BACKUP-02：解压资源边界——条目数、单文件声明/实际大小、累计展开量上限，
// 防止压缩炸弹把私有恢复目录写爆。超限前 return error，defer RemoveAll 清理目录。
const (
	restoreMaxZipEntries = 10000
	restoreMaxEntryBytes = 100 << 20 // 单文件 100MB
	restoreMaxTotalBytes = 500 << 20 // 累计展开 500MB
)

// decompressBackup 把备份 zip 解到 destDir（FA-06：目录由调用方按任务给定，
// 不再共用全局 restore_tmp 根）。
func (s *RestoreService) decompressBackup(ctx context.Context, backupFile, destDir string) error {
	r, err := zip.OpenReader(backupFile)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	// FA-BACKUP-02：条目数上限（重复条目也计入，先挡总量）
	if len(r.File) > restoreMaxZipEntries {
		return fmt.Errorf("备份条目数超限: %d > %d", len(r.File), restoreMaxZipEntries)
	}

	var totalExpanded int64
	for _, f := range r.File {
		// FA-BACKUP-02：声明大小必须先校验（压缩炸弹常在 UncompressedSize64 暴露）
		if f.UncompressedSize64 > restoreMaxEntryBytes {
			return fmt.Errorf("备份条目声明大小超限: %s (%d > %d)", f.Name, f.UncompressedSize64, restoreMaxEntryBytes)
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}

		// filepath.Clean + IsLocal：规范化后仍是"当前目录内的相对路径"才放行。
		// 覆盖绝对路径、盘符、".." 上跳（含 sub/../.. 组合）；不再误杀 "b..c" 这类合法文件名。
		name := filepath.Clean(f.Name)
		if !filepath.IsLocal(name) {
			_ = rc.Close()
			return fmt.Errorf("非法的备份条目路径: %s", f.Name)
		}
		path := filepath.Join(destDir, name)

		if f.FileInfo().IsDir() {
			_ = rc.Close()
			if e := os.MkdirAll(path, 0700); e != nil {
				return e
			}
			continue
		}

		if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			_ = rc.Close()
			return e
		}
		// 0600：备份解出的明文数据在 restore_tmp 清理前不对同组/其他用户可读
		outFile, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
		if err != nil {
			_ = rc.Close()
			return err
		}

		// 循环体内禁止 defer（大备份数千条目会堆积数千 FD 触发 EMFILE），逐文件显式关闭
		// FA-BACKUP-02：用 LimitedReader 同时挡"单文件实际大小"和"累计展开量"；
		// 多读 1 字节用于检测超限（读到上限+1 即判超限）。
		remaining := int64(restoreMaxTotalBytes) - totalExpanded
		perFileLimit := int64(restoreMaxEntryBytes) + 1
		limit := remaining
		if perFileLimit < limit {
			limit = perFileLimit
		}
		if limit < 0 {
			limit = 0
		}
		written, copyErr := io.Copy(outFile, io.LimitReader(rc, limit))
		closeErr := outFile.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		// FA-BACKUP-02：声明与实际不一致（被 LimitReader 截断或压缩流撒谎）即拒绝
		if uint64(written) != f.UncompressedSize64 {
			return fmt.Errorf("备份条目实际大小与声明不符: %s (actual=%d declared=%d)", f.Name, written, f.UncompressedSize64)
		}
		totalExpanded += written
		if totalExpanded > restoreMaxTotalBytes {
			return fmt.Errorf("备份累计展开量超限: %d > %d", totalExpanded, restoreMaxTotalBytes)
		}
	}
	return nil
}

func (s *RestoreService) restoreDatabase(ctx context.Context, backup *model.Backup, workDir string) error {
	jsonFile := filepath.Join(workDir, "data.json")
	data, err := os.ReadFile(jsonFile)
	if err != nil {
		return err
	}

	var backupData struct {
		Version   string           `json:"version"`
		Clues     []map[string]any `json:"clues"`
		Users     []map[string]any `json:"users"`
		ShortLink []map[string]any `json:"short_link"`
	}
	if err := json.Unmarshal(data, &backupData); err != nil {
		return err
	}

	// fail-closed 完整性探针：导出端与恢复端共用 backupExtraTables 同源清单；
	// 缺任一键说明是清单不一致时代的残缺备份，拒绝按"空扩表"静默恢复并报
	// completed（AUD-04：旧格式只有 clues/users/short_link 三键）。
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	var missingKeys []string
	for _, key := range []string{"clues", "users", "short_link"} {
		if _, ok := raw[key]; !ok {
			missingKeys = append(missingKeys, key)
		}
	}
	for _, t := range backupExtraTables {
		if _, ok := raw[t.key]; !ok {
			missingKeys = append(missingKeys, t.key)
		}
	}
	if len(missingKeys) > 0 {
		return fmt.Errorf("备份格式不完整，缺少键: %s（该备份产生于导出/恢复清单不一致的旧版本，请用当前版本程序重新执行备份）",
			strings.Join(missingKeys, ", "))
	}

	// FA-05：基础三表逐行失败不再被 continue 吞掉——收集失败明细，
	// 任一行失败即任务失败并带可对账计数；已写入的行保持现状，
	// 修复后重试时「已存在记录跳过」语义保证幂等续跑。
	restoredClues, failedClues := s.restoreClues(ctx, backupData.Clues)
	restoredUsers, failedUsers := s.restoreUsers(ctx, backupData.Users)
	restoredLinks, failedLinks := s.restoreShortLinks(ctx, backupData.ShortLink)
	var failedBase []string
	if len(failedClues) > 0 {
		failedBase = append(failedBase, fmt.Sprintf("线索失败 %d 条: %s", len(failedClues), summarizeIDs(failedClues)))
	}
	if len(failedUsers) > 0 {
		failedBase = append(failedBase, fmt.Sprintf("用户失败 %d 条: %s", len(failedUsers), summarizeIDs(failedUsers)))
	}
	if len(failedLinks) > 0 {
		failedBase = append(failedBase, fmt.Sprintf("短链失败 %d 条: %s", len(failedLinks), summarizeIDs(failedLinks)))
	}
	if len(failedBase) > 0 {
		return fmt.Errorf("基础数据恢复失败（%s）；已成功写入的行保持现状，修复后重试时已存在记录会跳过",
			strings.Join(failedBase, "；"))
	}

	restoredExtraTables := 0
	var failedExtraTables []string
	for _, t := range backupExtraTables {
		var rows []map[string]any
		if err := json.Unmarshal(raw[t.key], &rows); err != nil {
			return fmt.Errorf("解析扩表 %s 失败: %w", t.tableName, err)
		}
		if len(rows) == 0 {
			continue
		}
		if err := s.backupDataRepo.RestoreTable(ctx, t.tableName, rows); err != nil {
			logger.Error(err, fmt.Sprintf("恢复扩表 %s 失败", t.tableName))
			failedExtraTables = append(failedExtraTables, t.tableName)
			continue
		}
		restoredExtraTables++
	}
	if len(failedExtraTables) > 0 {
		return fmt.Errorf("恢复扩表失败: %s（数据库处于该备份恢复前的状态或部分表失败，请检查日志）",
			strings.Join(failedExtraTables, ", "))
	}

	logger.Info(fmt.Sprintf("备份 %s 恢复完成: 线索 %d 条, 用户 %d 个, 短链 %d 条, 扩表 %d 组",
		backup.BackupName, restoredClues, restoredUsers, restoredLinks, restoredExtraTables))

	return nil
}

// restoreClues / restoreUsers / restoreShortLinks：返回（恢复数, 失败标识列表）。
func (s *RestoreService) restoreClues(ctx context.Context, rows []map[string]any) (int, []string) {
	restored, failed := 0, []string{}
	for _, c := range rows {
		id, _ := c["id"].(string)
		if id == "" {
			continue
		}
		tenantID := backupRowTenantID(c)
		exists, err := s.backupDataRepo.ClueExists(ctx, tenantID, id)
		if err != nil {
			logger.Error(err, "检查线索失败: "+id)
			failed = append(failed, id)
			continue
		}
		if exists {
			continue
		}
		// F-S013-03：整行写回，不再按旧版 10 列投影重建（one_id/customer_id/
		// status/lead_role/level/evidence_json 等列必须随备份恢复）。
		row := make(map[string]any, len(c)+2)
		for k, v := range c {
			row[k] = v
		}
		row["tenant_id"] = tenantID
		row["id"] = id
		if err := s.backupDataRepo.RestoreClue(ctx, row); err != nil {
			logger.Error(err, "恢复线索失败: "+id)
			failed = append(failed, id)
			continue
		}
		restored++
	}
	return restored, failed
}

func (s *RestoreService) restoreUsers(ctx context.Context, rows []map[string]any) (int, []string) {
	restored, failed := 0, []string{}
	for _, u := range rows {
		username, _ := u["username"].(string)
		if username == "" {
			continue
		}
		tenantID := backupRowTenantID(u)
		exists, err := s.backupDataRepo.UserExistsByUsername(ctx, tenantID, username)
		if err != nil {
			logger.Error(err, "检查用户失败: "+username)
			failed = append(failed, username)
			continue
		}
		if exists {
			continue
		}

		// 角色/状态/关联字段随备份恢复（FA-05）：恢复出的用户不再一律回落
		// role=user/status=1 默认值——管理员的权限与 account_id 关联必须还原。
		if err := s.backupDataRepo.RestoreUser(ctx, map[string]any{
			"tenant_id":  tenantID,
			"id":         u["id"],
			"username":   username,
			"email":      u["email"],
			"phone":      u["phone"],
			"password":   u["password"],
			"role":       u["role"],
			"status":     u["status"],
			"account_id": u["account_id"],
			"real_name":  u["real_name"],
		}); err != nil {
			logger.Error(err, "恢复用户失败: "+username)
			failed = append(failed, username)
			continue
		}
		restored++
	}
	return restored, failed
}

func (s *RestoreService) restoreShortLinks(ctx context.Context, rows []map[string]any) (int, []string) {
	restored, failed := 0, []string{}
	for _, l := range rows {
		code, _ := l["short_code"].(string)
		if code == "" {
			continue
		}
		tenantID := backupRowTenantID(l)
		exists, err := s.backupDataRepo.ShortLinkExistsByCode(ctx, tenantID, code)
		if err != nil {
			logger.Error(err, "检查短链失败: "+code)
			failed = append(failed, code)
			continue
		}
		if exists {
			continue
		}
		// F-S013-04：整行写回，password/expire_time/status 等安全字段不丢。
		row := make(map[string]any, len(l)+2)
		for k, v := range l {
			row[k] = v
		}
		row["tenant_id"] = tenantID
		row["short_code"] = code
		if err := s.backupDataRepo.RestoreShortLink(ctx, row); err != nil {
			logger.Error(err, "恢复短链失败: "+code)
			failed = append(failed, code)
			continue
		}
		restored++
	}
	return restored, failed
}

// summarizeIDs 失败明细截前 10 条，避免超长错误串落库。
func summarizeIDs(ids []string) string {
	if len(ids) > 10 {
		return strings.Join(ids[:10], ", ") + fmt.Sprintf(" …等共 %d 条", len(ids))
	}
	return strings.Join(ids, ", ")
}

// backupRowTenantID 读取备份行归属租户；旧格式没有该字段，按默认租户归属
// （与恢复时 Create 落库的列默认值一致）。
func backupRowTenantID(row map[string]any) uint {
	for _, key := range []string{"tenant_id", "TenantID"} {
		v, ok := row[key]
		if !ok {
			continue
		}
		switch n := v.(type) {
		case uint:
			if n != 0 {
				return n
			}
		case int:
			if n > 0 {
				return uint(n)
			}
		case int64:
			if n > 0 {
				return uint(n)
			}
		case float64:
			if n > 0 && n == float64(uint(n)) {
				return uint(n)
			}
		}
	}
	return tenant.DefaultTenantID
}

// GetRestoreList 获取恢复记录列表
func (s *RestoreService) GetRestoreList(ctx context.Context, page, pageSize int) ([]*model.RestoreRecord, int64, error) {
	return s.restoreRepo.GetAll(ctx, page, pageSize)
}

// GetLastRestore 获取最近一次恢复记录
func (s *RestoreService) GetLastRestore(ctx context.Context) (*model.RestoreRecord, error) {
	return s.restoreRepo.GetLastRestore(ctx)
}

// ScheduleBackupService 定时备份服务
type ScheduleBackupService struct {
	backupService *BackupService
}

// NewScheduleBackupService 创建定时备份服务实例
func NewScheduleBackupService() *ScheduleBackupService {
	return &ScheduleBackupService{
		backupService: NewBackupService(),
	}
}

func (s *ScheduleBackupService) CreateDailyBackup(ctx context.Context) error {
	logger.Info("执行定时备份任务...")

	successCount := 0
	failCount := 0
	req := &CreateBackupRequest{
		BackupName: fmt.Sprintf("daily_backup_%s_%d", time.Now().Format("20060102"), time.Now().UnixNano()%1000000),
		BackupType: model.BackupTypeFull,
	}
	if _, err := s.backupService.CreateBackup(ctx, 0, req); err != nil {
		logger.Error(err, "定时备份失败")
		failCount++
	} else {
		successCount++
	}

	logger.Info(fmt.Sprintf("定时备份任务完成: 成功 %d, 失败 %d", successCount, failCount))
	return nil
}

// RunDailyBackup 运行每日备份（定时任务入口）
func RunDailyBackup() {
	service := NewScheduleBackupService()
	if err := service.CreateDailyBackup(context.Background()); err != nil {
		logger.Errorf("[Backup] 定时备份任务失败: %v", err)
	}
}
