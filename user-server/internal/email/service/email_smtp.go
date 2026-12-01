package email

import (
	"context"
	"errors"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/crypto"
	"hivemtk-user/internal/repository"
)

type EmailSmtpService struct {
	repo repository.EmailSmtpRepository
	// emailListRepo 日发送记账（email_list.from 计数）用的列表仓储。原实现经
	// NewEmailListService(dbpkg.GetDB()) 借全局句柄拼一个完整列表服务只为调一个
	// 计数方法（AV-04c 收口点）；现在与 repo 同口径在构造期取仓储（句柄解析留在
	// 仓储层），查询契约不变。
	emailListRepo repository.EmailListRepository
}

func NewEmailSmtpService() *EmailSmtpService {
	return &EmailSmtpService{
		repo:          repository.NewEmailSmtpRepository(),
		emailListRepo: repository.NewEmailListRepository(),
	}
}

func (s *EmailSmtpService) CreateEmailSmtp(ctx context.Context, emailSmtp model.EmailSmtp) (*model.EmailSmtp, error) {

	enc, err := crypto.Encrypt(emailSmtp.Password)
	if err != nil {
		return nil, errors.New("SMTP 密码加密失败（FIELD_ENCRYPTION_KEY 未配置或无效），已拒绝明文落库: " + err.Error())
	}
	emailSmtp.Password = enc
	if err := s.repo.Create(ctx, &emailSmtp); err != nil {
		return nil, err
	}
	return &emailSmtp, nil
}

func (s *EmailSmtpService) GetEmailSmtp(ctx context.Context, id string) (*model.EmailSmtp, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *EmailSmtpService) GetEmailSmtpList(ctx context.Context) ([]*model.EmailSmtp, error) {
	return s.repo.GetEmailSmtpList(ctx)
}

// UpdateEmailSmtp 更新 SMTP 配置；Password 一律按**明文**处理，非空时加密后落库。
//
// 已经加密的存量密文不能走这里（会被二次加密，见 F-S053-20-new）；
// DTO 更新未传密码时走 updateEmailSmtpRow 原样回写。
func (s *EmailSmtpService) UpdateEmailSmtp(ctx context.Context, emailSmtp model.EmailSmtp) error {

	if emailSmtp.Password != "" {
		enc, err := crypto.Encrypt(emailSmtp.Password)
		if err != nil {
			return errors.New("SMTP 密码加密失败（FIELD_ENCRYPTION_KEY 未配置或无效），已拒绝明文落库: " + err.Error())
		}
		emailSmtp.Password = enc
	}
	return s.updateEmailSmtpRow(ctx, emailSmtp)
}

// updateEmailSmtpRow 整行回写；Password 原样落库（调用方保证它已是密文或空）。
func (s *EmailSmtpService) updateEmailSmtpRow(ctx context.Context, emailSmtp model.EmailSmtp) error {
	return s.repo.Update(ctx, &emailSmtp)
}

func (s *EmailSmtpService) DeleteEmailSmtp(ctx context.Context, id string) error {
	return s.repo.Delete(ctx, id)
}

func (s *EmailSmtpService) GetRandEmailSmtp(ctx context.Context) (*model.EmailSmtp, error) {
	emailSmtpList, err := s.repo.GetEmailSmtpList(ctx)
	if err != nil {
		return nil, err
	}

	for i := range emailSmtpList {
		if dec, derr := crypto.Decrypt(emailSmtpList[i].Password); derr == nil && dec != "" {
			emailSmtpList[i].Password = dec
		}
	}
	for _, emailSmtp := range emailSmtpList {
		// 记账键必须是 Username：email_list.from 落的是发信账号，读展示名等于永远数到 0，
		// Limit 形同不存在（日上限是唯一挡着发信域被拉黑的闸门）。
		todayCount, err := s.emailListRepo.GetTodayCountByFrom(ctx, emailSmtp.Username)
		if err != nil {
			return nil, err
		}
		if todayCount < emailSmtp.Limit {
			return emailSmtp, nil
		}
	}
	return nil, errors.New("没有找到可用的smtp")
}

// CreateEmailSmtpDTO 通过请求 DTO 创建 SMTP 配置
func (s *EmailSmtpService) CreateEmailSmtpDTO(ctx context.Context, req dto.CreateEmailSmtpRequest) (*dto.EmailSmtpResponse, error) {
	created, err := s.CreateEmailSmtp(ctx, model.EmailSmtp{
		Name:     req.Name,
		Server:   req.Server,
		Port:     req.Port,
		Username: req.Username,
		Password: req.Password,
		Limit:    req.Limit,
	})
	if err != nil {
		return nil, err
	}
	return toEmailSmtpResponse(created), nil
}

// GetEmailSmtpListDTO 获取 SMTP 配置列表（返回 DTO）
func (s *EmailSmtpService) GetEmailSmtpListDTO(ctx context.Context) (*dto.GetEmailSmtpListResponse, error) {
	list, err := s.GetEmailSmtpList(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]*dto.EmailSmtpResponse, 0, len(list))
	for _, item := range list {
		result = append(result, toEmailSmtpResponse(item))
	}
	return &dto.GetEmailSmtpListResponse{List: result, Total: int64(len(result))}, nil
}

// GetEmailSmtpDTO 根据 ID 获取 SMTP 配置（返回 DTO）
func (s *EmailSmtpService) GetEmailSmtpDTO(ctx context.Context, id string) (*dto.EmailSmtpResponse, error) {
	item, err := s.GetEmailSmtp(ctx, id)
	if err != nil {
		return nil, err
	}
	return toEmailSmtpResponse(item), nil
}

func (s *EmailSmtpService) UpdateEmailSmtpDTO(ctx context.Context, req dto.UpdateEmailSmtpRequest) error {
	// 旧行无论如何都要取：password/port/limit 零值保留要用，TenantID 也要——
	// repo.Update 是整行回写（saveWholeRow Select("*")），DTO 不带租户字段，
	// 落下去的 tenant_id=0 会被多租户守卫 fail-closed 拒掉，
	// 更新配置 100% 报 500「更新 SMTP 配置失败」（#376 线上实证）。
	old, err := s.GetEmailSmtp(ctx, req.ID)
	if err != nil {
		return err
	}
	// 零值=保留原值：防止部分字段漏传把端口/限额静默清零（对齐 Password 的保留语义）
	if req.Port == 0 {
		req.Port = old.Port
	}
	if req.Limit == 0 {
		req.Limit = old.Limit
	}
	target := model.EmailSmtp{
		ID:       req.ID,
		TenantID: old.TenantID,
		Name:     req.Name,
		Server:   req.Server,
		Port:     req.Port,
		Username: req.Username,
		Password: req.Password,
		Limit:    req.Limit,
	}
	// 未传密码=保留库里已有的密文，必须**原样**回写：UpdateEmailSmtp 把非空
	// Password 一律当明文加密，把 old.Password（密文）交给它会二次加密，该账号
	// 之后每封信都只解出内层密文，SMTP AUTH 静默失败（F-S053-20-new）。
	if target.Password == "" {
		target.Password = old.Password
		return s.updateEmailSmtpRow(ctx, target)
	}
	return s.UpdateEmailSmtp(ctx, target)
}

func toEmailSmtpResponse(s *model.EmailSmtp) *dto.EmailSmtpResponse {
	if s == nil {
		return nil
	}
	return &dto.EmailSmtpResponse{
		ID:       s.ID,
		Name:     s.Name,
		Server:   s.Server,
		Port:     s.Port,
		Username: s.Username,
		Limit:    s.Limit,
	}
}
