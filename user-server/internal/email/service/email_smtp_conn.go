package email

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/mail"
)

const (
	// emailSMTPConnectTimeout TCP 建连上限（与 gomail 原先的 10s 对齐）。
	emailSMTPConnectTimeout = 10 * time.Second

	// emailSMTPIOTimeout 单步读写上限。整段 SMTP 对话每一步都续期；没有它时，
	// 一个"接受 TCP 后不再说话"的中继会把排水协程和 10 个即时发送槽位永久
	// 占住（审计 F-S053-03）。gomail 的 Dialer 只给 connect 设了 10s，握手/
	// STARTTLS/AUTH/DATA 都没有 deadline，ctx 也传不进去。
	emailSMTPIOTimeout = 30 * time.Second
)

// smtpSendCloser 与 gomail.SendCloser 方法集相同。email_send.go 把它直接交给
// gomail.Send，本文件只依赖标准库，gomail 的引用面仍收敛在依赖策略登记的 seam 内。
type smtpSendCloser interface {
	Send(from string, to []string, msg io.WriterTo) error
	Close() error
}

// dialSMTPWithDeadline 建立一条带截止时间、可被 ctx 打断的 SMTP 连接并完成
// 认证，返回可直接交给 gomail.Send 的 SendCloser。
//
// 协议细节与 gomail 的 Dialer 保持一致：465 端口走隐式 TLS，其余端口在服务端
// 通告 STARTTLS 时升级；认证按 CRAM-MD5 → LOGIN → PLAIN 的顺序选择。区别只在于
// 每一次阻塞读/写都有 deadline，且调用方 ctx 取消会立刻打断当前 I/O。
func dialSMTPWithDeadline(ctx context.Context, cfg *model.EmailSmtp) (smtpSendCloser, error) {
	if cfg == nil {
		return nil, errors.New("SMTP 配置为空")
	}
	// SSRF 闸门：目标由租户配置，拨号前校验地址类别（审计 F-S053-04）。
	if err := mail.ValidateSMTPDestination(ctx, cfg.Server, cfg.Port); err != nil {
		return nil, fmt.Errorf("SMTP 目标校验失败: %w", err)
	}

	addr := net.JoinHostPort(cfg.Server, strconv.Itoa(cfg.Port))
	dialer := net.Dialer{Timeout: emailSMTPConnectTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("SMTP 连接失败 %s: %w", addr, err)
	}

	deadline := time.Now().Add(emailSMTPIOTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err := conn.SetDeadline(deadline); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("SMTP 设置超时失败: %w", err)
	}

	// ctx 可能没有 deadline 但会被取消：取消时把当前 deadline 拉到现在，
	// 让正在阻塞的读/写立刻返回。
	stopCancel := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	abort := func() {
		stopCancel()
		_ = conn.Close()
	}

	// 隐式 TLS 的判据与 gomail.NewDialer 一致：465 端口整条连接走 TLS。
	if cfg.Port == mail.ImplicitTLSPort {
		tlsConn := tls.Client(conn, &tls.Config{ServerName: cfg.Server})
		if err := tlsConn.Handshake(); err != nil {
			abort()
			return nil, fmt.Errorf("SMTP TLS 握手失败: %w", err)
		}
		conn = tlsConn
	}

	c, err := smtp.NewClient(conn, cfg.Server)
	if err != nil {
		abort()
		return nil, fmt.Errorf("SMTP 握手失败: %w", err)
	}

	if cfg.Port != mail.ImplicitTLSPort {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(&tls.Config{ServerName: cfg.Server}); err != nil {
				stopCancel()
				_ = c.Close()
				return nil, fmt.Errorf("SMTP STARTTLS 失败: %w", err)
			}
		}
	}

	if auth := smtpAuth(c, cfg); auth != nil {
		if err := c.Auth(auth); err != nil {
			stopCancel()
			_ = c.Close()
			return nil, fmt.Errorf("SMTP 认证失败: %w", err)
		}
	}

	return &deadlineSender{
		conn:       conn,
		client:     c,
		timeout:    emailSMTPIOTimeout,
		stopCancel: stopCancel,
	}, nil
}

// smtpAuth 复刻 gomail 的认证机制选择：服务端通告什么就用什么，
// 未通告 AUTH 时不认证（与 gomail 的宽容行为一致）。
func smtpAuth(c *smtp.Client, cfg *model.EmailSmtp) smtp.Auth {
	if cfg.Username == "" {
		return nil
	}
	ok, auths := c.Extension("AUTH")
	if !ok {
		return nil
	}
	switch {
	case strings.Contains(auths, "CRAM-MD5"):
		return smtp.CRAMMD5Auth(cfg.Username, cfg.Password)
	case strings.Contains(auths, "LOGIN") && !strings.Contains(auths, "PLAIN"):
		return &loginAuth{username: cfg.Username, password: cfg.Password, host: cfg.Server}
	default:
		return smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Server)
	}
}

// deadlineSender 是把"net.Conn + *smtp.Client"接到 gomail.Send 上的适配器。
// gomail 负责解析 From/To 与序列化 MIME，这里只负责带 deadline 的信封与 DATA。
type deadlineSender struct {
	conn       net.Conn
	client     *smtp.Client
	timeout    time.Duration
	stopCancel func() bool
}

func (s *deadlineSender) Send(from string, to []string, msg io.WriterTo) error {
	if err := s.conn.SetDeadline(time.Now().Add(s.timeout)); err != nil {
		return err
	}
	if err := s.client.Mail(from); err != nil {
		return err
	}
	for _, addr := range to {
		if err := s.client.Rcpt(addr); err != nil {
			return err
		}
	}
	w, err := s.client.Data()
	if err != nil {
		return err
	}
	if _, err := msg.WriteTo(w); err != nil {
		_ = w.Close()
		return err
	}
	return w.Close()
}

func (s *deadlineSender) Close() error {
	if s.stopCancel != nil {
		s.stopCancel()
	}
	_ = s.conn.SetDeadline(time.Now().Add(5 * time.Second))
	err := s.client.Quit()
	cerr := s.conn.Close()
	if err != nil {
		return err
	}
	return cerr
}

// loginAuth 是 net/smtp 未内置的 LOGIN 机制（gomail 同实现）。
type loginAuth struct {
	username string
	password string
	host     string
}

func (a *loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS {
		advertised := false
		for _, mechanism := range server.Auth {
			if mechanism == "LOGIN" {
				advertised = true
				break
			}
		}
		if !advertised {
			return "", nil, errors.New("unencrypted connection")
		}
	}
	if server.Name != a.host {
		return "", nil, errors.New("wrong host name")
	}
	return "LOGIN", nil, nil
}

func (a *loginAuth) Next(fromServer []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch {
	case bytes.Equal(fromServer, []byte("Username:")):
		return []byte(a.username), nil
	case bytes.Equal(fromServer, []byte("Password:")):
		return []byte(a.password), nil
	default:
		return nil, fmt.Errorf("unexpected server challenge: %s", fromServer)
	}
}
