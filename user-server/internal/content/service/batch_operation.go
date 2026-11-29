package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/content/model"
	contentrepo "hivemtk-user/internal/content/repository"
	cdpmodel "hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"
	cdprepo "hivemtk-user/internal/repository"
)

// BatchOperationService 批量操作服务
type BatchOperationService struct {
	batchOpRepo *contentrepo.BatchOperationRepository
	clueRepo    cdprepo.ClueRepository
	userRepo    cdprepo.UserRepository
}

// BatchOperationDeps 批量操作服务的仓储依赖。
type BatchOperationDeps struct {
	BatchOpRepo *contentrepo.BatchOperationRepository
	ClueRepo    cdprepo.ClueRepository
	UserRepo    cdprepo.UserRepository
}

// BatchOperationDeps 的装配（仓储构造）由装配处完成：internal/router 直接填本
// 结构体，service 层不再持 *gorm.DB 形参（AV-04c）。

// NewBatchOperationService 创建批量操作服务（依赖由装配处注入）。
func NewBatchOperationService(deps BatchOperationDeps) *BatchOperationService {
	return &BatchOperationService{
		batchOpRepo: deps.BatchOpRepo,
		clueRepo:    deps.ClueRepo,
		userRepo:    deps.UserRepo,
	}
}

// ErrBatchOperationNotCancellable 历史任务已进入终态，不能再取消。
// 对外暴露 service 别名，controller 不直接 import repository。
var ErrBatchOperationNotCancellable = contentrepo.ErrBatchOperationNotCancellable

// ErrUnsupportedImportType / ErrUnsupportedExportType 入口类型不合法。
//
// 单独给哨兵：控制器要把它翻成 400「参数错误」，而不是 500「导入失败」——
// 用户传了个不存在的 type 不是服务端故障。
var (
	ErrUnsupportedImportType = errors.New("不支持的导入类型")
	ErrUnsupportedExportType = errors.New("不支持的导出类型")
)

// ImportType 导入类型
type ImportType string

const (
	ImportTypeClue ImportType = "clue"
	ImportTypeUser ImportType = "user"
)

// ImportError 导入错误
type ImportError struct {
	Row     int    `json:"row"`
	Reason  string `json:"reason"`
	Content string `json:"content,omitempty"`
}

// ImportResult 导入结果
type ImportResult struct {
	ImportType ImportType    `json:"import_type"`
	Total      int           `json:"total"`
	Success    int           `json:"success"`
	Failed     int           `json:"failed"`
	Skipped    int           `json:"skipped"`
	Errors     []ImportError `json:"errors,omitempty"`
	ImportedAt string        `json:"imported_at"`
}

// ImportFromCSV 从 CSV 导入线索
func (s *BatchOperationService) ImportFromCSV(ctx context.Context, importType ImportType, file multipart.File) (*ImportResult, error) {
	result := &ImportResult{
		ImportType: importType,
		Errors:     make([]ImportError, 0),
		ImportedAt: time.Now().Format("2006-01-02 15:04:05"),
	}

	reader := csv.NewReader(file)
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true

	rows, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("解析 CSV 失败: %w", err)
	}

	if len(rows) == 0 {
		return result, nil
	}

	// Excel 导出的中文 CSV 几乎必带 UTF-8 BOM（EF BB BF）；csv.Reader 把它算进
	// 第一列表头（"\ufeff姓名"），TrimSpace 不认 U+FEFF，于是所有列名匹配全灭、
	// 整批报「缺少必要列」。在公共入口剥一次，clue/user 两条导入路径同享。
	rows[0][0] = strings.TrimPrefix(rows[0][0], "\ufeff")

	header := rows[0]
	dataRows := rows[1:]
	result.Total = len(dataRows)

	switch importType {
	case ImportTypeClue:
		s.importClues(ctx, dataRows, header, result)
	case ImportTypeUser:
		s.importUsers(ctx, dataRows, header, result)
	default:
		return nil, fmt.Errorf("%w: %s（支持 clue / user）", ErrUnsupportedImportType, importType)
	}

	return result, nil
}

func (s *BatchOperationService) importClues(ctx context.Context, rows [][]string, header []string, result *ImportResult) {
	colMap := make(map[string]int)
	for i, h := range header {
		colMap[strings.TrimSpace(h)] = i
	}

	requiredCols := []string{"姓名", "账户", "类型", "城市", "地址", "描述", "来源 ID"}
	for _, col := range requiredCols {
		if _, ok := colMap[col]; !ok {
			if col == "姓名" {
				if _, ok := colMap["name"]; !ok {
					result.Errors = append(result.Errors, ImportError{
						Row:    0,
						Reason: fmt.Sprintf("缺少必要列: %s", col),
					})
					result.Failed = len(rows)
					return
				}
			}
		}
	}

	for i, row := range rows {
		if len(row) < 2 {
			result.Failed++
			result.Errors = append(result.Errors, ImportError{
				Row:     i + 2,
				Reason:  "行数据列数不足",
				Content: strings.Join(row, ","),
			})
			continue
		}

		getValue := func(name string) string {
			if idx, ok := colMap[name]; ok && idx < len(row) {
				return strings.TrimSpace(row[idx])
			}
			return ""
		}

		name := getValue("姓名")
		if name == "" {
			name = getValue("name")
		}
		account := getValue("账户")
		if account == "" {
			account = getValue("account")
		}
		typeStr := getValue("类型")
		if typeStr == "" {
			typeStr = getValue("type")
		}
		city := getValue("城市")
		if city == "" {
			city = getValue("city")
		}
		address := getValue("地址")
		if address == "" {
			address = getValue("address")
		}
		desc := getValue("描述")
		if desc == "" {
			desc = getValue("desc")
		}
		sourceID := getValue("来源 ID")
		if sourceID == "" {
			sourceID = getValue("source_id")
		}

		if name == "" && account == "" {
			result.Failed++
			result.Errors = append(result.Errors, ImportError{
				Row:     i + 2,
				Reason:  "姓名和账户至少需要一个",
				Content: strings.Join(row, ","),
			})
			continue
		}

		clueType, _ := strconv.ParseInt(typeStr, 10, 64)

		clue := &cdpmodel.Clue{
			SourceID: sourceID,
			Account:  account,
			Type:     clueType,
			Name:     name,
			City:     city,
			Address:  address,
			Desc:     desc,
		}

		if err := s.clueRepo.Create(ctx, clue); err != nil {
			result.Failed++
			result.Errors = append(result.Errors, ImportError{
				Row:     i + 2,
				Reason:  err.Error(),
				Content: strings.Join(row, ","),
			})
			continue
		}
		result.Success++
	}
}

func (s *BatchOperationService) importUsers(ctx context.Context, rows [][]string, header []string, result *ImportResult) {
	colMap := make(map[string]int)
	for i, h := range header {
		colMap[strings.TrimSpace(h)] = i
	}

	for i, row := range rows {
		if len(row) < 2 {
			result.Failed++
			result.Errors = append(result.Errors, ImportError{
				Row:     i + 2,
				Reason:  "行数据列数不足",
				Content: strings.Join(row, ","),
			})
			continue
		}

		getValue := func(name string) string {
			if idx, ok := colMap[name]; ok && idx < len(row) {
				return strings.TrimSpace(row[idx])
			}
			return ""
		}

		username := getValue("用户名")
		if username == "" {
			username = getValue("username")
		}
		email := getValue("邮箱")
		if email == "" {
			email = getValue("email")
		}
		phone := getValue("手机号")
		if phone == "" {
			phone = getValue("phone")
		}
		realName := getValue("姓名")
		if realName == "" {
			realName = getValue("real_name")
		}

		if username == "" {
			result.Failed++
			result.Errors = append(result.Errors, ImportError{
				Row:     i + 2,
				Reason:  "用户名为空",
				Content: strings.Join(row, ","),
			})
			continue
		}

		user := &cdpmodel.User{
			Username: username,
			Email:    email,
			Phone:    phone,
			RealName: realName,
		}

		if err := s.userRepo.Create(ctx, user); err != nil {
			result.Failed++
			result.Errors = append(result.Errors, ImportError{
				Row:     i + 2,
				Reason:  err.Error(),
				Content: strings.Join(row, ","),
			})
			continue
		}
		result.Success++
	}
}

// ExportType 导出类型
type ExportType string

const (
	ExportTypeClue ExportType = "clue"
	ExportTypeUser ExportType = "user"
)

// exportPageSize 全量导出的单页大小。用户仓储会把 limit 夹到 200（传更大值
// 也只返回 200，用 500 判断「最后一页」会提前终止而漏掉第 201 条），故取
// 两仓储都能容纳的 200。逐页遍历到 total，而非「第一页一把梭」。
const exportPageSize = 200

// normalizeExportIDs 去空白/去重，空串剔除。选中导出直接按这些 ID 查库，
// 不再「取第一页后在内存里按 ID 过滤」。
func normalizeExportIDs(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// collectClues 收集待导出的线索：选中导出按租户直查指定 ID（含第一页之外的
// 选中项）；全量导出逐页遍历到总数，不截断。查询失败立刻返回错误，不静默产出
// 半截文件。
func (s *BatchOperationService) collectClues(ctx context.Context, ids []string) ([]*cdpmodel.Clue, error) {
	if len(ids) > 0 {
		return s.clueRepo.GetByIDs(ctx, normalizeExportIDs(ids))
	}
	all := make([]*cdpmodel.Clue, 0)
	for page := 1; ; page++ {
		rows, total, err := s.clueRepo.GetClueList(ctx, page, exportPageSize)
		if err != nil {
			return nil, fmt.Errorf("查询线索失败: %w", err)
		}
		all = append(all, rows...)
		if len(all) >= int(total) || len(rows) < exportPageSize {
			break
		}
	}
	return all, nil
}

// collectUsers 收集待导出的用户。与线索同理：选中按 ID 直查，全量逐页遍历
// （用户仓储 limit 夹到 200，故 201 夹具必须翻到第 2 页）。
func (s *BatchOperationService) collectUsers(ctx context.Context, ids []string) ([]*cdpmodel.User, error) {
	if len(ids) > 0 {
		return s.userRepo.GetByIDs(ctx, normalizeExportIDs(ids))
	}
	all := make([]*cdpmodel.User, 0)
	for page := 1; ; page++ {
		rows, total, err := s.userRepo.GetUserList(ctx, page, exportPageSize)
		if err != nil {
			return nil, fmt.Errorf("查询用户失败: %w", err)
		}
		all = append(all, rows...)
		if len(all) >= int(total) || len(rows) < exportPageSize {
			break
		}
	}
	return all, nil
}

// GenerateCSV 生成 CSV 数据
func (s *BatchOperationService) GenerateCSV(ctx context.Context, exportType ExportType, ids []string) (*bytes.Buffer, error) {
	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)

	switch exportType {
	case ExportTypeClue:
		return s.exportClues(ctx, writer, &buf, ids)
	case ExportTypeUser:
		return s.exportUsers(ctx, writer, &buf, ids)
	default:
		return nil, fmt.Errorf("%w: %s（支持 clue / user）", ErrUnsupportedExportType, exportType)
	}
}

// GenerateJSONL 生成 JSONL 格式（每行一个 JSON 对象）
func (s *BatchOperationService) GenerateJSONL(ctx context.Context, exportType ExportType, ids []string) (*bytes.Buffer, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	switch exportType {
	case ExportTypeClue:
		clues, err := s.collectClues(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, clue := range clues {
			_ = enc.Encode(map[string]any{
				"id": clue.ID, "name": clue.Name, "account": clue.Account,
				"type": clue.Type, "city": clue.City, "address": clue.Address,
				"desc": clue.Desc, "source_id": clue.SourceID,
				"is_verify":  clue.IsVerify,
				"created_at": time.Unix(clue.CreateTime, 0).Format("2006-01-02T15:04:05Z07:00"),
			})
		}
	case ExportTypeUser:
		users, err := s.collectUsers(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, u := range users {
			_ = enc.Encode(map[string]any{
				"id": u.ID, "username": u.Username, "email": u.Email,
				"phone": u.Phone, "real_name": u.RealName, "status": int64(u.Status),
				"created_at": time.Unix(u.CreateTime, 0).Format("2006-01-02T15:04:05Z07:00"),
			})
		}
	default:
		return nil, fmt.Errorf("%w: %s（支持 clue / user）", ErrUnsupportedExportType, exportType)
	}
	return &buf, nil
}

// GenerateMarkdown 生成 Markdown 表格格式
func (s *BatchOperationService) GenerateMarkdown(ctx context.Context, exportType ExportType, ids []string) (*bytes.Buffer, error) {
	var buf bytes.Buffer
	var headers []string
	var rows [][]string
	switch exportType {
	case ExportTypeClue:
		headers = []string{"ID", "姓名", "账户", "类型", "城市", "来源", "是否验证", "创建时间"}
		clues, err := s.collectClues(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, clue := range clues {
			rows = append(rows, []string{
				clue.ID, clue.Name, clue.Account, strconv.FormatInt(clue.Type, 10),
				clue.City, clue.SourceID, strconv.FormatInt(clue.IsVerify, 10),
				time.Unix(clue.CreateTime, 0).Format("2006-01-02 15:04:05"),
			})
		}
	case ExportTypeUser:
		headers = []string{"ID", "用户名", "邮箱", "手机号", "真实姓名", "状态", "创建时间"}
		users, err := s.collectUsers(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, u := range users {
			rows = append(rows, []string{u.ID, u.Username, u.Email, u.Phone, u.RealName, strconv.FormatInt(int64(u.Status), 10), time.Unix(u.CreateTime, 0).Format("2006-01-02 15:04:05")})
		}
	default:
		return nil, fmt.Errorf("%w: %s（支持 clue / user）", ErrUnsupportedExportType, exportType)
	}

	fmt.Fprintf(&buf, "| %s |\n", strings.Join(headers, " | "))
	fmt.Fprintf(&buf, "|%s|\n", strings.Repeat("---|", len(headers)))
	for _, row := range rows {
		escaped := make([]string, len(row))
		for i, cell := range row {
			escaped[i] = markdownCell(cell)
		}
		fmt.Fprintf(&buf, "| %s |\n", strings.Join(escaped, " | "))
	}
	return &buf, nil
}

// csvFormulaPrefixes 触发电子表格公式求值的首字符（含全角变体）。
// encoding/csv 只转义引号/分隔符，不会中和公式（OWASP CSV Injection）。
var csvFormulaPrefixes = []string{"=", "+", "-", "@", "＝", "＋", "－", "＠"}

// csvSafeCell 中和 CSV 公式注入（F-S049-01）。
//
// 以公式字符（允许前导空格）、制表符或换行开头，或含 CR/LF 的单元格前置单引号，
// 让 Excel/WPS 按文本渲染；与 controller/operation_log.go 的 csvSafeCell 同口径，
// 并覆盖全角 ＝＋－＠。线索/用户名等字段可由 CSV 导入与公开留资写入，导出前必须过。
func csvSafeCell(v string) string {
	if v == "" {
		return v
	}
	if strings.HasPrefix(v, "\t") || strings.ContainsAny(v, "\r\n") {
		return "'" + v
	}
	trimmed := strings.TrimLeft(v, " ")
	for _, p := range csvFormulaPrefixes {
		if strings.HasPrefix(trimmed, p) {
			return "'" + v
		}
	}
	return v
}

// markdownCellReplacer 转义 Markdown 表格分隔符/换行，防止单元格里的 `|`、
// 换行或反斜杠破坏表格结构（F-S049-01/F-S049-18）。
var markdownCellReplacer = strings.NewReplacer(
	"\\", "\\\\",
	"|", "\\|",
	"\r\n", "<br>",
	"\r", "<br>",
	"\n", "<br>",
)

func markdownCell(v string) string { return markdownCellReplacer.Replace(v) }

func (s *BatchOperationService) exportClues(ctx context.Context, writer *csv.Writer, buf *bytes.Buffer, ids []string) (*bytes.Buffer, error) {
	headers := []string{"ID", "姓名", "账户", "类型", "城市", "地址", "描述", "来源ID", "是否验证", "创建时间"}
	if err := writer.Write(headers); err != nil {
		return nil, err
	}

	clues, err := s.collectClues(ctx, ids)
	if err != nil {
		return nil, err
	}

	for _, clue := range clues {
		row := []string{
			clue.ID,
			csvSafeCell(clue.Name),
			csvSafeCell(clue.Account),
			strconv.FormatInt(clue.Type, 10),
			csvSafeCell(clue.City),
			csvSafeCell(clue.Address),
			csvSafeCell(clue.Desc),
			csvSafeCell(clue.SourceID),
			strconv.FormatInt(clue.IsVerify, 10),
			time.Unix(clue.CreateTime, 0).Format("2006-01-02 15:04:05"),
		}
		if err := writer.Write(row); err != nil {
			return nil, err
		}
	}

	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	return buf, nil
}

func (s *BatchOperationService) exportUsers(ctx context.Context, writer *csv.Writer, buf *bytes.Buffer, ids []string) (*bytes.Buffer, error) {
	headers := []string{"ID", "用户名", "邮箱", "手机号", "真实姓名", "状态", "创建时间"}
	if err := writer.Write(headers); err != nil {
		return nil, err
	}

	users, err := s.collectUsers(ctx, ids)
	if err != nil {
		return nil, err
	}

	for _, u := range users {
		row := []string{
			u.ID,
			csvSafeCell(u.Username),
			csvSafeCell(u.Email),
			csvSafeCell(u.Phone),
			csvSafeCell(u.RealName),
			strconv.Itoa(int(u.Status)),
			time.Unix(u.CreateTime, 0).Format("2006-01-02 15:04:05"),
		}
		if err := writer.Write(row); err != nil {
			return nil, err
		}
	}

	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	return buf, nil
}

// TemplateDefinition 模板定义
type TemplateDefinition struct {
	Type        string
	Description string
	Headers     []string
	Examples    [][]string
}

// GetTemplate 获取模板定义
func (s *BatchOperationService) GetTemplate(importType ImportType) (*TemplateDefinition, error) {
	switch importType {
	case ImportTypeClue:
		return &TemplateDefinition{
			Type:        string(ImportTypeClue),
			Description: "线索导入模板 - 每行一条线索记录",
			Headers:     []string{"姓名", "账户", "类型", "城市", "地址", "描述", "来源ID"},
			Examples: [][]string{
				{"张三", "13800138000", "0", "北京", "北京市朝阳区", "示例客户", "source_001"},
				{"李四", "13900139000", "1", "上海", "上海市浦东新区", "潜在客户", "source_002"},
			},
		}, nil
	case ImportTypeUser:
		return &TemplateDefinition{
			Type:        string(ImportTypeUser),
			Description: "用户导入模板 - 每行一个用户记录",
			Headers:     []string{"用户名", "邮箱", "手机号", "真实姓名"},
			Examples: [][]string{
				{"user001", "user001@example.com", "13800138000", "用户一"},
			},
		}, nil
	default:
		return nil, fmt.Errorf("%w: %s（支持 clue / user）", ErrUnsupportedImportType, importType)
	}
}

// GenerateTemplateCSV 生成模板 CSV
func (s *BatchOperationService) GenerateTemplateCSV(importType ImportType) (*bytes.Buffer, error) {
	tmpl, err := s.GetTemplate(importType)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)

	if err := writer.Write(tmpl.Headers); err != nil {
		return nil, err
	}
	for _, ex := range tmpl.Examples {
		if err := writer.Write(ex); err != nil {
			return nil, err
		}
	}

	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	return &buf, nil
}

// BatchDelete 删除多条线索
func (s *BatchOperationService) BatchDeleteClues(ctx context.Context, ids []string) (int, error) {
	if len(ids) == 0 {
		return 0, errors.New("ID 列表不能为空")
	}
	count := 0
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if err := s.clueRepo.Delete(ctx, id); err != nil {
			logger.Error(err, "删除线索失败: "+id)
			continue
		}
		count++
	}
	return count, nil
}

// BatchUpdateRequest 批量更新请求
type BatchUpdateRequest struct {
	IDs    []string          `json:"ids"`
	Fields map[string]string `json:"fields"`
}

// BatchUpdateClues 批量更新线索
func (s *BatchOperationService) BatchUpdateClues(ctx context.Context, req *BatchUpdateRequest) (int, error) {
	if len(req.IDs) == 0 {
		return 0, errors.New("ID 列表不能为空")
	}
	if len(req.Fields) == 0 {
		return 0, errors.New("更新字段不能为空")
	}

	updates := make(map[string]any)
	if v, ok := req.Fields["name"]; ok {
		updates["name"] = v
	}
	if v, ok := req.Fields["city"]; ok {
		updates["city"] = v
	}
	if v, ok := req.Fields["address"]; ok {
		updates["address"] = v
	}
	if v, ok := req.Fields["desc"]; ok {
		updates["desc"] = v
	}
	if v, ok := req.Fields["is_verify"]; ok {
		if iv, err := strconv.ParseInt(v, 10, 64); err == nil {
			updates["is_verify"] = iv
		}
	}
	if v, ok := req.Fields["type"]; ok {
		if iv, err := strconv.ParseInt(v, 10, 64); err == nil {
			updates["type"] = iv
		}
	}

	if len(updates) == 0 {
		return 0, errors.New("无可更新字段")
	}

	trimmedIDs := make([]string, 0, len(req.IDs))
	for _, id := range req.IDs {
		id = strings.TrimSpace(id)
		if id != "" {
			trimmedIDs = append(trimmedIDs, id)
		}
	}
	return s.clueRepo.BatchUpdateInTx(ctx, trimmedIDs, updates)
}

// ReadAllFromReader 工具函数：从 io.Reader 读取所有内容
func ReadAllFromReader(r io.Reader) ([]byte, error) {
	return io.ReadAll(r)
}

// GetHistories 获取批量操作历史列表
func (s *BatchOperationService) GetHistories(ctx context.Context, page, pageSize int) ([]*model.BatchOperationHistory, int64, error) {
	return s.batchOpRepo.ListHistories(ctx, page, pageSize)
}

// GetHistoryByID 根据 ID 获取批量操作历史
func (s *BatchOperationService) GetHistoryByID(ctx context.Context, id uint) (*model.BatchOperationHistory, error) {
	return s.batchOpRepo.GetHistoryByID(ctx, id)
}

// RecordHistory 落一条批量操作历史（旁路观测，失败不阻断主流程的判定交给调用方）。
func (s *BatchOperationService) RecordHistory(ctx context.Context, h *model.BatchOperationHistory) error {
	if h == nil || s.batchOpRepo == nil {
		// 零值服务实例（控制器单测的接缝写法）没有仓储：历史是旁路观测，
		// 这里直接跳过，不能因为补落库把既有调用路径打成 panic。
		return nil
	}
	return s.batchOpRepo.CreateHistory(ctx, h)
}

// CancelHistory 取消批量操作（标记为已取消）
func (s *BatchOperationService) CancelHistory(ctx context.Context, id uint) error {
	return s.batchOpRepo.CancelHistory(ctx, id)
}
