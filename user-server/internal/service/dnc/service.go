package dnc

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"hivemtk-user/internal/identity"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/dbstate"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

// EmailOneIDPrefix 无法反查 one_id 时，邮箱维度归一键前缀。
// 与 email 首身份客户的 customer.unified_id 同形（model.GenerateCustomerUnifiedID）。
const EmailOneIDPrefix = "email:"

// PhoneOneIDPrefix 无法反查 one_id 时，phone 维度归一键前缀。
//
// 说明：one_id（customer.unified_id）是全局退订的聚合键，必须优先通过
// customer 表按手机号反查真实 OneID。仅当客户档案中不存在该手机号
// （如陌生号码直接回复退订）时，才降级使用 "phone:"+phone 作为归一键，
// 保证该号码后续仍可被拦截；一旦该 phone 关联到客户，应以真实 OneID 为准。
const PhoneOneIDPrefix = "phone:"

// PhoneToOneIDResolver 手机号 → OneID 反查函数；返回空串表示无法反查
type PhoneToOneIDResolver func(ctx context.Context, phone string) string

// EmailToOneIDResolver 邮箱 → OneID 反查函数；返回空串表示无法反查
type EmailToOneIDResolver func(ctx context.Context, email string) string

// DoNotContactService 客户全局跨渠道退订标志位服务
//
// 合规语义：
//   - Block / Unblock：写入/移除全局标志位，所有动作写审计日志（结构化留痕）
//   - IsBlocked：发送前置检查，先查渠道精确行再查全局行(channel="")，任一命中即 blocked
//   - BackfillFromSMSUnsubscribe：存量 sms_unsubscribes 数据一次性回填到全局表（幂等）
type DoNotContactService struct {
	repo              repository.CustomerDoNotContactRepository
	smsUnsubRepo      repository.SmsUnsubscribeRepository
	resolveOneID      PhoneToOneIDResolver
	resolveEmailOneID EmailToOneIDResolver
}

// NewDoNotContactService 创建全局退订标志位服务
func NewDoNotContactService(repo repository.CustomerDoNotContactRepository) *DoNotContactService {
	if repo == nil {
		repo = repository.NewCustomerDoNotContactRepository(nil)
	}
	s := &DoNotContactService{repo: repo}
	return s
}

// SetSmsUnsubscribeRepo 注入短信退订仓库（BackfillFromSMSUnsubscribe 使用）
func (s *DoNotContactService) SetSmsUnsubscribeRepo(repo repository.SmsUnsubscribeRepository) {
	s.smsUnsubRepo = repo
}

// SetPhoneResolver 注入 phone→one_id 反查实现（默认走 customer 表）
func (s *DoNotContactService) SetPhoneResolver(fn PhoneToOneIDResolver) {
	s.resolveOneID = fn
}

// SetEmailResolver 注入 email→one_id 反查实现（默认走 customer 表）
func (s *DoNotContactService) SetEmailResolver(fn EmailToOneIDResolver) {
	s.resolveEmailOneID = fn
}

func (s *DoNotContactService) defaultPhoneResolver() PhoneToOneIDResolver {
	customerRepo := repository.NewCustomerRepository()
	return func(ctx context.Context, phone string) string {
		// 无全局库（测试装配早期/离线用例）按"查不到"处理，由调用方走降级键；
		// 不能让 nil 句柄在这里 panic —— 降级键仍可命中陌生号码的退订行。
		if dbstate.Get() == nil {
			return ""
		}
		customer, err := customerRepo.GetByPhone(ctx, phone)
		if err != nil {
			logger.Errorf("[DNC] 反查 customer 失败 phone=%s: %v", phone, err)
			return ""
		}
		if customer == nil || customer.UnifiedID == "" {
			return ""
		}
		return customer.UnifiedID
	}
}

func (s *DoNotContactService) defaultEmailResolver() EmailToOneIDResolver {
	customerRepo := repository.NewCustomerRepository()
	return func(ctx context.Context, email string) string {
		// 同 defaultPhoneResolver：无全局库时按查不到处理，不 panic。
		if dbstate.Get() == nil {
			return ""
		}
		customer, err := customerRepo.GetByEmail(ctx, email)
		if err != nil {
			logger.Errorf("[DNC] 反查 customer 失败 email=%s: %v", email, err)
			return ""
		}
		if customer == nil || customer.UnifiedID == "" {
			return ""
		}
		return customer.UnifiedID
	}
}

// ResolveOneID 标识 → 全局退订聚合键的公开反查（reach 外发前置检查用）。
//
// 口径与 PhoneToOneIDResolver 一致：identifier 视为手机号，优先经 customer 表
// 反查真实 oneID；查不到（陌生号码/非手机标识）降级 "phone:"+id 归一键——
// 保证该标识后续仍可被拦截，一旦关联到客户应以真实 oneID 为准。
// 非 phone 形态的标识（chat_id/open_id 等）反查路径尚未建设，原样返回
// （DNC 表无对应行 → 不拦），遗留面随各渠道反查实现逐步补齐。
func (s *DoNotContactService) ResolveOneID(ctx context.Context, identifier string) string {
	if s == nil || strings.TrimSpace(identifier) == "" {
		return ""
	}
	if id := s.resolvePhoneToOneID(ctx, identifier); id != "" {
		return id
	}
	// 反查失败/无结果：降级 phone: 归一键（该标识后续仍可被拦截）
	return PhoneOneIDPrefix + identifier
}

// ResolveOneIDForChannel 按渠道把显式收件人解析为 DNC 生产写入用的聚合键。
//
// 为什么不能直接拿裸收件人查库（F-S096-01）：DNC 行写入的是 customer.unified_id
// （phone:<sha256> / email:<normalized>，见 model.GenerateCustomerUnifiedID）或
// BlockFromPhone 的 phone:<normalized> 降级键。裸号码/裸邮箱在生产表里永远不命中，
// 退订客户会被显式外发分支继续触达。
//
// 口径与写入侧一致：
//   - email：NormalizeEmail 后按 customer 表反查真实 OneID —— 邮箱属于手机优先
//     建立的客户时得到的就是 phone:<hash>（这正是不反查就漏拦的形态）；
//     查不到降级 "email:"+normalized，与 email 首身份客户的 UnifiedID 同形。
//   - 其余（phone 类渠道）：NormalizePhone 后反查真实 OneID；查不到降级
//     "phone:"+normalized，与 BlockFromPhone 给陌生号码写的键一致。
//
// 反查失败/未注入/无库时只降级不报错；是否拒发由调用方按 IsBlockedStrict 的
// fail-closed 口径决定（查询错误一律按已退订处理，见 ProactiveReachService.checkDoNotContact）。
func (s *DoNotContactService) ResolveOneIDForChannel(ctx context.Context, channel, identifier string) string {
	if s == nil {
		return ""
	}
	identifier = strings.TrimSpace(identifier)
	if identifier == "" {
		return ""
	}
	switch channel {
	case "email":
		// 允许调用方已带生产前缀（email:xxx），避免二次拼成 email:email:xxx。
		email := identity.NormalizeEmail(strings.TrimPrefix(identifier, EmailOneIDPrefix))
		if email == "" {
			return ""
		}
		if id := s.resolveEmailToOneID(ctx, email); id != "" {
			return id
		}
		return EmailOneIDPrefix + email
	default:
		phone := identity.NormalizePhone(identifier)
		if phone == "" {
			return ""
		}
		if id := s.resolvePhoneToOneID(ctx, phone); id != "" {
			return id
		}
		return PhoneOneIDPrefix + phone
	}
}

// Block 写入全局退订标志位（幂等）并写审计日志
//
// channel 传空串表示全渠道退订；source 记录退订来源便于审计追溯。
func (s *DoNotContactService) Block(ctx context.Context, oneID, channel, source string) error {
	if strings.TrimSpace(oneID) == "" {
		return errors.New("one_id 不能为空")
	}
	if source == "" {
		source = model.DNCSourceManual
	}

	groupCode := ""
	if strings.TrimSpace(channel) != "" {
		groupCode = sourcechannel.GroupCode(channel)
		if groupCode == "" {
			return errors.New("未知渠道不能写入退订")
		}
	}
	record := &model.CustomerDoNotContact{
		OneID:     oneID,
		GroupCode: groupCode,
		Source:    source,
	}
	created, err := s.repo.Create(ctx, record)
	if err != nil {
		logger.Errorf("[DNC] 写入全局退订标志位失败 one_id=%s channel=%q source=%s: %v", oneID, channel, source, err)
		return err
	}

	if created {
		logger.Infof("[DNC][审计] 全局退订标志位已写入 one_id=%s channel=%q source=%s", oneID, channel, source)
	} else {
		logger.Infof("[DNC][审计] 全局退订标志位已存在，幂等跳过 one_id=%s channel=%q source=%s", oneID, channel, source)
	}
	return nil
}

// BlockFromPhone 按手机号写入全局退订标志位
//
// 优先通过 customer 表反查 one_id；无法反查时降级用 "phone:"+phone 归一键
// （见 PhoneOneIDPrefix 注释），保证号码维度仍被拦截。
func (s *DoNotContactService) BlockFromPhone(ctx context.Context, phone, source string) error {
	phone = identity.NormalizePhone(phone)
	if phone == "" {
		return errors.New("phone 不能为空")
	}
	oneID := s.resolvePhoneToOneID(ctx, phone)
	if oneID == "" {
		oneID = PhoneOneIDPrefix + phone
	}
	return s.Block(ctx, oneID, model.DoNotContactChannelAll, source)
}

// IsBlocked 发送前置检查：oneID 在指定渠道是否被全局退订拦截
//
// 查询顺序：channel 精确行优先，再查全局行(channel="")，任一命中即 blocked。
// DB 异常时返回 false 并记录错误日志（与项目现有 IsUnsubscribed 容错习惯对齐，
// 由调用方的其他合规检查兜底）。主动营销路径应改用 IsBlockedStrict 做故障拒发。
func (s *DoNotContactService) IsBlocked(ctx context.Context, oneID, channel string) bool {
	if strings.TrimSpace(oneID) == "" {
		return false
	}
	if strings.TrimSpace(channel) != "" && sourcechannel.GroupCode(channel) == "" {
		return true
	}
	channels := []string{model.DoNotContactChannelAll}
	if channel != "" {
		channels = append([]string{channel}, channels...)
	}
	exists, err := s.repo.ExistsByOneIDAndChannels(ctx, oneID, channels)
	if err != nil {
		logger.Errorf("[DNC] 查询全局退订状态失败 one_id=%s channel=%s: %v", oneID, channel, err)
		return false
	}
	return exists
}

// IsBlockedStrict 故障显式版（D04）：DB 查询失败原样上抛错误，
// 由调用方决定 fail-closed（主动营销拒发）还是 fail-open（被动客服继续）。
// 查询语义与 IsBlocked 完全一致：channel 精确行优先，再查全局行。
func (s *DoNotContactService) IsBlockedStrict(ctx context.Context, oneID, channel string) (bool, error) {
	if strings.TrimSpace(oneID) == "" {
		return false, nil
	}
	if strings.TrimSpace(channel) != "" && sourcechannel.GroupCode(channel) == "" {
		return false, errors.New("未知渠道不能查询退订")
	}
	channels := []string{model.DoNotContactChannelAll}
	if channel != "" {
		channels = append([]string{channel}, channels...)
	}
	exists, err := s.repo.ExistsByOneIDAndChannels(ctx, oneID, channels)
	if err != nil {
		logger.Errorf("[DNC] 严格查询全局退订状态失败 one_id=%s channel=%s: %v", oneID, channel, err)
		return false, err
	}
	return exists, nil
}

// Unblock 移除全局退订标志位（重新订阅），并写审计日志
func (s *DoNotContactService) Unblock(ctx context.Context, oneID, channel string) error {
	if strings.TrimSpace(oneID) == "" {
		return errors.New("one_id 不能为空")
	}
	if strings.TrimSpace(channel) != "" && sourcechannel.GroupCode(channel) == "" {
		return errors.New("未知渠道不能解除退订")
	}
	if err := s.repo.DeleteByOneIDAndChannel(ctx, oneID, channel); err != nil {
		logger.Errorf("[DNC] 移除全局退订标志位失败 one_id=%s channel=%q: %v", oneID, channel, err)
		return err
	}
	logger.Infof("[DNC][审计] 全局退订标志位已移除 one_id=%s channel=%q", oneID, channel)
	return nil
}

// BackfillFromSMSUnsubscribe 存量回填：读取 sms_unsubscribes 全表，
// 逐条转换写入全局退订表（幂等：唯一索引冲突跳过）。
//
// 返回值 added：本次实际新写入的行数。
// 手动触发即可，不做 cron。
func (s *DoNotContactService) BackfillFromSMSUnsubscribe(ctx context.Context) (int, error) {
	repo := s.smsUnsubRepo
	if repo == nil {
		repo = repository.NewSmsUnsubscribeRepository(nil)
	}
	records, err := repo.ListAll(ctx)
	if err != nil {
		return 0, fmt.Errorf("读取存量短信退订名单失败: %w", err)
	}

	added := 0
	for _, r := range records {
		if r == nil || r.Phone == "" {
			continue
		}
		created, berr := s.blockFromPhoneCounted(ctx, r.Phone, model.DNCSourceSMSKeyword)
		if berr != nil {

			logger.Errorf("[DNC] 回填单条失败 phone=%s: %v", r.Phone, berr)
			continue
		}
		if created {
			added++
		}
	}
	logger.Infof("[DNC][审计] 存量回填完成 总数=%d 新增=%d", len(records), added)
	return added, nil
}

func (s *DoNotContactService) blockFromPhoneCounted(ctx context.Context, phone, source string) (bool, error) {
	phone = identity.NormalizePhone(phone)
	if phone == "" {
		return false, errors.New("phone 不能为空")
	}
	oneID := s.resolvePhoneToOneID(ctx, phone)
	if oneID == "" {
		oneID = PhoneOneIDPrefix + phone
	}
	record := &model.CustomerDoNotContact{
		OneID:     oneID,
		GroupCode: model.DoNotContactChannelAll,
		Source:    source,
	}
	created, err := s.repo.Create(ctx, record)
	if err != nil {
		return false, err
	}
	if created {
		logger.Infof("[DNC][审计] 回填写入全局退订标志位 one_id=%s channel=%q source=%s", oneID, model.DoNotContactChannelAll, source)
	}
	return created, nil
}

func (s *DoNotContactService) resolvePhoneToOneID(ctx context.Context, phone string) string {
	if s.resolveOneID != nil {
		return s.resolveOneID(ctx, phone)
	}
	return s.defaultPhoneResolver()(ctx, phone)
}

func (s *DoNotContactService) resolveEmailToOneID(ctx context.Context, email string) string {
	if s.resolveEmailOneID != nil {
		return s.resolveEmailOneID(ctx, email)
	}
	return s.defaultEmailResolver()(ctx, email)
}

// ListBlocks 查询 one_id 的全部退订标志位（管理端排查用）
func (s *DoNotContactService) ListBlocks(ctx context.Context, oneID string) ([]*model.CustomerDoNotContact, error) {
	return s.repo.ListByOneID(ctx, oneID)
}
