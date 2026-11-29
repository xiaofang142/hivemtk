package email

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

// OutboundHubPusher 消息中枢出站台账的最小接缝（接口注入）：
// Send 成功发信后把台账推给根包的 MessageHubService。MessageHubService 属于
// bridge/channel 域（feishu/telegram/qq/wecom 共用），不能跟着 email 走；本子包
// 只认这个接口，由装配侧（根包 email_compat.go 给 *MessageHubService 挂
// PushEmailOutbound 方法）注入，保证拆包依赖单向：root → email，子包不反向依赖根包。
type OutboundHubPusher interface {
	PushEmailOutbound(ctx context.Context, rec EmailOutboundRecord)
}

// EmailOutboundRecord 一次成功出站的台账字段（MessageHubService.Push 入参里
// email 这条腿实际用到的字段子集）。Content 口径与既有 message_hub 台账一致：
// subject + "\n" + body。
type EmailOutboundRecord struct {
	MsgID      string
	AccountID  string
	ReceiverID string
	Content    string
}

// EmailSuppressionChecker 退订/抑制名单读取接缝。
//
// 抽成接口是为了让发送主链路在测试里能注入假实现（不真连库），生产实现是
// *EmailUnsubscribeService。存在性语义必须走 Strict 变体：查询失败要能被
// 调用方感知，绝不能把"查不到"当成"未退订"（F-S108-05）。
type EmailSuppressionChecker interface {
	IsUnsubscribedStrict(ctx context.Context, email string) (bool, error)
}

// ErrRecipientUnsubscribed 收件人在退订/抑制名单中，本次未发送。
var ErrRecipientUnsubscribed = errors.New("email recipient unsubscribed")

// EmailService 邮件发送服务（基于 SMTP，纯协议层，不依赖第三方 SaaS）
type EmailService struct {
	accRepo  *repository.EmailAccountRepository
	hub      OutboundHubPusher
	suppress EmailSuppressionChecker
}

// NewEmailService 创建邮件服务。hub 为出站台账注入位（nil 则只发不记账）。
func NewEmailService(hub OutboundHubPusher) *EmailService {
	return &EmailService{
		accRepo: repository.NewEmailAccountRepository(),
		hub:     hub,
		// 默认就带退订名单读取器：所有构造点都经过这里，漏注入等于退订名单失效。
		// 只存仓储句柄（NewEmailUnsubscribeRepository 构造时不碰 DB），首次查询才用全局 DB。
		suppress: NewEmailUnsubscribeService(nil),
	}
}

// NewEmailServiceAuto 创建邮件服务（无参仓储工厂，对齐 message_hub 先例）
func NewEmailServiceAuto(hub OutboundHubPusher) *EmailService {
	return &EmailService{
		accRepo:  repository.NewEmailAccountRepository(),
		hub:      hub,
		suppress: NewEmailUnsubscribeService(nil),
	}
}

// SetSuppressionChecker 替换退订名单读取器（测试注入用；传 nil = 发送 fail-closed）。
func (s *EmailService) SetSuppressionChecker(c EmailSuppressionChecker) {
	s.suppress = c
}

// Send 发送邮件（通过指定 accountID 或默认账号）
// sanitizeMailHeaderValue 去掉头值里的 CR/LF。
//
// net/smtp 只校验信封地址（From/To 参数），不校验 DATA 段里我们自己拼的头：
// Subject/FromName 一旦带上 "\r\nBcc: ..." 就是 SMTP 头注入。这里统一折叠成
// 空格而不是拒绝，保持既有调用方（标题里带换行只是排版问题）可用。
func sanitizeMailHeaderValue(v string) string {
	v = strings.ReplaceAll(v, "\r", " ")
	v = strings.ReplaceAll(v, "\n", " ")
	return strings.TrimSpace(v)
}

// ensureRecipientContactable 在发送前查退订/抑制名单。
//
// fail-closed 的三条路径：
//   - checker 未装配 → 拒发（无法证明未退订，不能按"未退订"发出）
//   - 查询失败       → 拒发（DB 抖动不等于名单为空）
//   - 命中名单       → 拒发（ErrRecipientUnsubscribed）
func (s *EmailService) ensureRecipientContactable(ctx context.Context, to string) error {
	if s.suppress == nil {
		return errors.New("email suppression checker not configured（拒发：无法校验退订名单）")
	}
	unsubscribed, err := s.suppress.IsUnsubscribedStrict(ctx, to)
	if err != nil {
		logger.Errorf("[email] 退订名单查询失败，拒发 to=%s: %v", to, err)
		return fmt.Errorf("退订名单查询失败，已拒发: %w", err)
	}
	if unsubscribed {
		logger.Infof("[email] 收件人已退订，跳过发送 to=%s", normalizeEmail(to))
		return fmt.Errorf("%w: %s", ErrRecipientUnsubscribed, normalizeEmail(to))
	}
	return nil
}

func (s *EmailService) Send(ctx context.Context, accountID uint, to, subject, content string, attachments []string) (string, error) {
	if s == nil {
		return "", errors.New("email service not initialized")
	}
	if to == "" || subject == "" {
		return "", errors.New("to and subject are required")
	}
	// 合规前置（F-S108-05）：退订名单必须在任何账号选择/配额计数/SMTP 拨号之前查，
	// 且查询失败按拒发处理。以前这条链路完全不查 email_unsubscribes，退订链接
	// 对 EmailService.Send 发出的邮件没有任何约束力。
	if err := s.ensureRecipientContactable(ctx, to); err != nil {
		return "", err
	}

	var acc *model.EmailAccount
	if s.accRepo != nil {
		if accountID > 0 {
			row, err := s.accRepo.GetByID(ctx, accountID)
			if err != nil {
				return "", fmt.Errorf("email account not found: %w", err)
			}
			acc = row
			if acc.ID > 0 && acc.DailyUsed >= acc.DailyQuota {
				return "", errors.New("email account quota exceeded")
			}
		} else {

			candidates, err := s.accRepo.ListActiveBelowQuota(ctx)
			if err != nil {
				return "", fmt.Errorf("查询邮件账号失败: %w", err)
			}
			if len(candidates) > 0 {
				acc = &candidates[0]
			}
		}
	}
	if acc == nil {
		// SaaS 配置面改造（B3，2026-11-17）：SMTP_* 环境变量回退已退役，
		// 邮件账号唯一来源是 email_accounts 表（管理端「邮件账号」页）。
		return "", errors.New("no email account configured (create via 邮件账号管理页)")
	}

	msgID, err := s.smtpSend(ctx, acc, to, subject, content, attachments)
	if err != nil {
		return "", fmt.Errorf("smtp send: %w", err)
	}

	if s.accRepo != nil && acc.ID > 0 {
		// 配额计数自增失败不阻断发信，但必须留痕：静默漂移会导致超额发送
		if err := s.accRepo.IncDailyUsed(ctx, acc.ID); err != nil {
			logger.Warnf("[email] daily_used 自增失败 account=%d（配额计数漂移）: %v", acc.ID, err)
		}
	}

	if s.hub != nil {
		s.hub.PushEmailOutbound(ctx, EmailOutboundRecord{
			MsgID:      msgID,
			AccountID:  strconv.FormatUint(uint64(acc.ID), 10),
			ReceiverID: to,
			Content:    subject + "\n" + content,
		})
	}

	logger.Infof("[Email] sent to=%s subject=%s msg_id=%s", to, subject, msgID)
	return msgID, nil
}

func (s *EmailService) smtpSend(ctx context.Context, acc *model.EmailAccount, to, subject, content string, attachments []string) (string, error) {
	// 附件在这条路径上挂不上：下面是手写的单部件 text/html 报文，没有 multipart 能力。
	// 今天它确实没收到过附件，但这条前提不在看得见的位置，所以在这里把账算清。
	// Send 的非测试调用点共 7 处，其中 6 处传字面 nil（本包的 auth.go、r48_growth.go、
	// system_user.go、password_reset.go，controller/r44_gap_endpoints.go，以及 alert_checker.go
	// 里那个 EmailSender 抽象的调用点，它的实现就是本类型），第 7 处是 proactive reach 的
	// 注册闭包（proactive_reach.go 的 SetEmailRegistry 回调）原样透传形参，
	// 而它唯一的产出方 sendEmail 在同一文件里也传字面 nil。
	// 给 Send 加一个真带附件的调用，附件就会在这里静默丢掉：正解是走
	// email/service.EmailSendService，那条经 pkg/mail 的本站附件解析器会真挂上，
	// 挂不上也会出声（见 attachmentPaths）。
	_ = attachments
	addr := net.JoinHostPort(acc.Host, strconv.Itoa(acc.Port))
	from := acc.FromAddr
	if from == "" {
		from = acc.Username
	}
	header := make(map[string]string)
	header["From"] = fmt.Sprintf("%s <%s>", sanitizeMailHeaderValue(acc.FromName), sanitizeMailHeaderValue(from))
	header["To"] = sanitizeMailHeaderValue(to)
	header["Subject"] = sanitizeMailHeaderValue(subject)
	header["MIME-Version"] = "1.0"
	header["Content-Type"] = "text/html; charset=UTF-8"
	header["Date"] = time.Now().Format(time.RFC1123Z)

	var b strings.Builder
	for k, v := range header {
		b.WriteString(k)
		b.WriteString(": ")
		b.WriteString(v)
		b.WriteString("\r\n")
	}
	b.WriteString("\r\n")
	b.WriteString(content)

	var auth smtp.Auth
	if acc.Username != "" && acc.Password != "" {
		auth = smtp.PlainAuth("", acc.Username, acc.Password, acc.Host)
	}

	msgID := fmt.Sprintf("em_%d", time.Now().UnixNano())

	sendFn := func() error {
		if acc.UseSSL {
			return sendMailSSL(addr, acc.Host, auth, from, []string{to}, []byte(b.String()))
		}
		return smtp.SendMail(addr, auth, from, []string{to}, []byte(b.String()))
	}

	done := make(chan error, 1)

	utils.SafeGo(ctx, "email.send", func(_ context.Context) { done <- sendFn() })
	select {
	case err := <-done:
		return msgID, err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func sendMailSSL(addr, host string, auth smtp.Auth, from string, to []string, msg []byte) error {
	conn, err := tls.Dial("tcp", addr, &tls.Config{ServerName: host})
	if err != nil {
		return err
	}
	// 注册在 smtp.NewClient 之前：NewClient 在"TCP 通但对端不吐 220 问候行"时失败，
	// 那次 return 走在这里原本唯一关闭点（c.Close 的 defer）之前，TLS conn 就没人关。
	// LIFO 顺序是 c.Close() 先、conn.Close() 后，双关同一条底层连接是幂等的。
	defer func() { _ = conn.Close() }()
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	if auth != nil {
		if ok, _ := c.Extension("AUTH"); ok {
			if err := c.Auth(auth); err != nil {
				return err
			}
		}
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	for _, r := range to {
		if err := c.Rcpt(r); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	return w.Close()
}
