package email

import (
	"errors"
	"fmt"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/mail"
	"hivemtk-user/internal/pkg/utils/logger"
	"regexp"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"

	"context"

	"github.com/google/uuid"
)

// EmailListService 列表服务
type EmailListService struct {
	repo             repository.EmailListRepository
	clueRepo         repository.ClueRepository
	systemConfigRepo repository.SystemConfigRepository
}

// NewEmailListService 创建列表服务实例。线索仓储显式注入（DI 装配点传
// repository.NewClueRepositoryWithDB(<句柄>)，默认装配用 NewClueRepositoryDefault()），
// service 层不接收 *gorm.DB 形参（arch_gorm_guard gorm_handle_param）。
func NewEmailListService(clueRepo repository.ClueRepository) *EmailListService {
	return &EmailListService{
		repo:             repository.NewEmailListRepository(),
		clueRepo:         clueRepo,
		systemConfigRepo: repository.NewSystemConfigRepository(),
	}
}

var emailAddrRe = regexp.MustCompile(`^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$`)

func (s *EmailListService) CreateEmailList(ctx context.Context, subject string, content string, attachments string) (total int64, err error) {
	cluesList, clueTotal, err := s.clueRepo.GetClueAllList(ctx, 1)
	if err != nil {
		return 0, err
	}
	if clueTotal == 0 {
		return 0, errors.New("线索库没有线索")
	}

	jobsService := NewEmailJobsService()
	jobs := model.EmailJobs{
		Subject:      subject,
		EmailTotal:   clueTotal,
		SendTotal:    0,
		SuccessTotal: 0,
		FailTotal:    0,
		ReadTotal:    0,
	}
	job, err := jobsService.CreateEmailJobs(ctx, jobs)
	if err != nil {
		return 0, err
	}

	systemConfig, err := s.systemConfigRepo.GetConfig(ctx)
	if err != nil {
		return 0, err
	}

	emailList := make([]*model.EmailList, 0)
	for _, clue := range cluesList {

		toAccount := strings.TrimSpace(clue.Account)
		if toAccount == "" {
			continue
		}

		if !emailAddrRe.MatchString(toAccount) {
			continue
		}

		parsemap := mail.TemplateParseMap{
			Name:    clue.Name,
			City:    clue.City,
			Address: clue.Address,
			Account: clue.Account,
		}

		traceID := uuid.New()

		subjectCopy := subject
		contentCopy := content
		subjectCopy = mail.Parse(subjectCopy, parsemap)
		contentCopy = mail.Parse(contentCopy, parsemap)

		contentCopy = mail.BuildTrace(contentCopy, traceID, systemConfig.WebsiteURL)

		emailInfo := model.EmailList{
			Subject:     subjectCopy,
			Content:     contentCopy,
			Attachments: attachments,
			IsSend:      0,
			SendTime:    time.Time{},
			IsRead:      0,
			ReadTime:    time.Time{},
			To:          toAccount,
			JobsID:      job.ID,
			TraceID:     traceID,
			CreatedAt:   time.Now(),
		}

		emailList = append(emailList, &emailInfo)
	}

	if len(emailList) == 0 {
		// 全部线索都被过滤（空账号/非法地址）：沿用既有契约返回 0 行。
		// 不调用 BatchCreate —— GORM 对空切片返回 ErrEmptySlice，会被误报成 DB 故障。
		return 0, nil
	}

	total, err = s.repo.BatchCreate(ctx, emailList)
	if err != nil {
		// 行没落库，任务就不能留着冒充"进行中的活动"：失败即回收，
		// 否则仪表盘上会出现 email_total=N、永远没有收件人的孤儿任务
		// （审计 F-S053-02）。
		if derr := jobsService.DeleteEmailJobs(ctx, job.ID); derr != nil {
			logger.Errorf("邮件批次写入失败后回收任务失败 [%s]: %v", job.ID, derr)
		}
		return 0, err
	}
	if total != int64(len(emailList)) {
		if derr := jobsService.DeleteEmailJobs(ctx, job.ID); derr != nil {
			logger.Errorf("邮件批次行数不符后回收任务失败 [%s]: %v", job.ID, derr)
		}
		return 0, fmt.Errorf("邮件批次写入行数不符：期望 %d 行，实际 %d 行", len(emailList), total)
	}
	return total, nil
}

// GetEmailListByID 根据ID获取列表
func (s *EmailListService) GetEmailListByID(ctx context.Context, id uuid.UUID) (*model.EmailList, error) {
	return s.repo.GetByID(ctx, id)
}

// GetEmailListList 获取列表列表
func (s *EmailListService) GetEmailListList(ctx context.Context, page int, pageSize int) ([]*model.EmailList, int64, error) {
	return s.repo.List(ctx, page, pageSize)
}

// UpdateEmailList 更新列表
func (s *EmailListService) UpdateEmailList(ctx context.Context, list model.EmailList) error {
	return s.repo.Update(ctx, &list)
}

// MarkEmailListSkipped 合规跳过收口：只写 is_send/is_success，保留 send_time 为 NULL
// （与"合规跳过不写完结时间、不占日发额度"的既有契约一致，见 EmailListCron）。
func (s *EmailListService) MarkEmailListSkipped(ctx context.Context, id uuid.UUID) error {
	return s.repo.MarkSkipped(ctx, id)
}

// DeleteEmailList 删除列表
func (s *EmailListService) DeleteEmailList(ctx context.Context, id uuid.UUID) error {
	return s.repo.Delete(ctx, id)
}

// GetUnsentEmailList 获取未发送的邮件列表
func (s *EmailListService) GetUnsentEmailList(ctx context.Context, limit int) ([]*model.EmailList, error) {
	return s.repo.GetUnsentEmailList(ctx, limit)
}

// GetTodayCountByFrom 获取今日发送个数
func (s *EmailListService) GetTodayCountByFrom(ctx context.Context, from string) (int64, error) {
	return s.repo.GetTodayCountByFrom(ctx, from)
}

// UpdateEmailListReadInfo 更新邮件状态
func (s *EmailListService) UpdateEmailListReadInfo(ctx context.Context, traceID uuid.UUID) error {
	emailList, err := s.repo.GetByTraceID(ctx, traceID)
	if err != nil {
		return err
	}
	if emailList.IsRead > 0 {
		return nil
	}

	emailList.IsRead = 1
	emailList.ReadTime = time.Now()
	res := s.repo.Update(ctx, emailList)

	jobsService := NewEmailJobsService()
	if e := jobsService.IncreaseReadTotal(ctx, emailList.JobsID); e != nil {
		logger.Warnf("邮件已读数累加失败 [%s]: %v", emailList.ID, e)
	}

	if res != nil {
		return res
	}
	return nil
}

// GetEmailListListDTO 获取邮件列表（返回 DTO）
func (s *EmailListService) GetEmailListListDTO(ctx context.Context, page, pageSize int) (*dto.GetEmailListResponse, error) {
	lists, total, err := s.GetEmailListList(ctx, page, pageSize)
	if err != nil {
		return nil, err
	}
	list := make([]*dto.EmailListResponse, 0, len(lists))
	for _, l := range lists {
		list = append(list, toEmailListResponse(l))
	}
	return &dto.GetEmailListResponse{List: list, Total: total}, nil
}

// GetEmailListByIDDTO 根据 ID 获取邮件（返回 DTO）
func (s *EmailListService) GetEmailListByIDDTO(ctx context.Context, id uuid.UUID) (*dto.EmailListResponse, error) {
	l, err := s.GetEmailListByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return toEmailListResponse(l), nil
}

// UpdateEmailListDTO 通过请求 DTO 更新邮件
func (s *EmailListService) UpdateEmailListDTO(ctx context.Context, req dto.UpdateEmailListRequest) error {
	id, err := uuid.Parse(req.ID)
	if err != nil {
		return err
	}
	columns := map[string]any{
		"subject": req.Subject,
		"content": req.Content,
	}
	// nil = 请求未带 attachments（保留旧值）；显式空数组 = 清空。
	if req.Attachments != nil {
		columns["attachments"] = strings.Join(req.Attachments, ",")
	}
	// 定向更新可编辑列，而不是整行回写：DTO 不带 to/from/jobs_id/trace_id/
	// tenant_id，saveWholeRow 会把它们写成零值 —— 排期中的营销行会失去收件人/
	// 发信账号/任务归属，on 模式下还会被租户守卫 fail-closed 成 500（F-S053-01）。
	return s.repo.UpdateEditable(ctx, id, columns)
}

func toEmailListResponse(l *model.EmailList) *dto.EmailListResponse {
	if l == nil {
		return nil
	}
	return &dto.EmailListResponse{
		ID:          l.ID.String(),
		Subject:     l.Subject,
		Content:     l.Content,
		Attachments: splitCSV(l.Attachments),
		CreatedAt:   l.CreatedAt,
		UpdatedAt:   l.UpdatedAt,
		From:        l.From,
		To:          l.To,
		IsSend:      int64(l.IsSend),
		SendTime:    l.SendTime,
		IsRead:      int64(l.IsRead),
		ReadTime:    l.ReadTime,
		JobsID:      l.JobsID.String(),
		IsSuccess:   int64(l.IsSuccess),
	}
}

// GetTrackingEvents 获取邮件列表关联的追踪事件（按 JobsID 查询 email_tracking_events）
func (s *EmailListService) GetTrackingEvents(ctx context.Context, listID uuid.UUID, page, limit int) ([]*model.EmailTrackingEvent, int64, error) {
	list, err := s.GetEmailListByID(ctx, listID)
	if err != nil {
		return nil, 0, err
	}
	if list == nil || list.JobsID == uuid.Nil {
		return []*model.EmailTrackingEvent{}, 0, nil
	}
	trackingRepo := repository.NewEmailTrackingRepository(nil)
	return trackingRepo.ListEventsByJob(ctx, list.JobsID.String(), page, limit)
}
