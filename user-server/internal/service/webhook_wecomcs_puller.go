package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/channelbot/core"
	"hivemtk-user/internal/channelbot/wecomcs"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
)

const wecomCSPullInterval = 60 * time.Second

type wecomCSMessagePuller struct {
	svc *WebhookService

	mu      sync.Mutex
	clients map[uint]*wecomcs.Client
	pulling map[uint]struct{}

	newClient func() *wecomcs.Client

	ingressFn    func(ctx context.Context, in *core.InboundMessage) (*model.MessageHub, error)
	saveCursorFn func(ctx context.Context, id uint, cursor string) error
}

func (w *wecomCSMessagePuller) ingress(ctx context.Context, in *core.InboundMessage) (*model.MessageHub, error) {
	if w.ingressFn != nil {
		return w.ingressFn(ctx, in)
	}
	return w.svc.ingressPlatformInbound(ctx, in)
}

func (w *wecomCSMessagePuller) saveCursor(ctx context.Context, id uint, cursor string) error {
	if w.saveCursorFn != nil {
		return w.saveCursorFn(ctx, id, cursor)
	}
	if w.svc == nil || w.svc.wecomCSRepo == nil {
		return nil
	}
	return w.svc.wecomCSRepo.UpdateSyncCursor(ctx, id, cursor)
}

func (s *WebhookService) ensureWeComCS() *wecomCSMessagePuller {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.wecomcs == nil {
		s.wecomcs = &wecomCSMessagePuller{
			svc:     s,
			clients: map[uint]*wecomcs.Client{},
			pulling: map[uint]struct{}{},
		}
	}
	return s.wecomcs
}

func (w *wecomCSMessagePuller) clientFor(id uint) *wecomcs.Client {
	w.mu.Lock()
	defer w.mu.Unlock()
	if c, ok := w.clients[id]; ok {
		return c
	}
	c := wecomcs.NewClient()
	if w.newClient != nil {
		c = w.newClient()
	}
	w.clients[id] = c
	return c
}

func (s *WebhookService) dispatchWeComCS(ctx context.Context, accountID string, _ *ParsedPayload, raw []byte) (*model.MessageHub, error) {
	id, err := strconv.ParseUint(accountID, 10, 64)
	if err != nil || id == 0 || len(raw) == 0 {
		return nil, errors.New("invalid wecomcs callback account or body")
	}
	return nil, s.ensureWeComCS().pullUpdates(ctx, uint(id), raw)
}

func (s *WebhookService) SetWeComCSClientFactoryForTest(fn func() *wecomcs.Client) {
	if fn == nil {
		return
	}
	w := s.ensureWeComCS()
	w.mu.Lock()
	w.newClient = fn
	w.mu.Unlock()
}

func (w *wecomCSMessagePuller) pullOnce(ctx context.Context, id uint) error {
	return w.pullUpdates(ctx, id, nil)
}

func (w *wecomCSMessagePuller) pullUpdates(ctx context.Context, id uint, callback []byte) error {
	w.mu.Lock()
	if _, busy := w.pulling[id]; busy {
		w.mu.Unlock()
		if callback != nil {
			return errors.New("wecomcs pull in progress")
		}
		return nil
	}
	w.pulling[id] = struct{}{}
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		delete(w.pulling, id)
		w.mu.Unlock()
	}()

	repo := w.svc.wecomCSRepo
	if repo == nil || w.svc.ingressSvc == nil {
		return errors.New("wecomcs 账号仓储或入站服务未装配")
	}
	acc, err := repo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("读取客服账号 %d: %w", id, err)
	}
	if acc == nil || acc.Status != 1 || acc.OpenKfID == "" || acc.CorpID == "" || acc.Secret == "" {
		return errors.New("微信客服账号未启用或配置不完整")
	}
	var notificationToken string
	if callback != nil {
		notice, err := decryptWeComCSNotice(acc, ParseWeComCSEnvelope(callback).Encrypt)
		if err != nil {
			return err
		}
		if notice.CreateTime == 0 || time.Since(time.Unix(notice.CreateTime, 0)) < 10*time.Minute {
			notificationToken = notice.Token
		}
	}
	return w.pullPages(ctx, acc, w.clientFor(id), notificationToken)
}

func (w *wecomCSMessagePuller) pullNotification(ctx context.Context, id uint, notificationToken string) error {
	if strings.TrimSpace(notificationToken) == "" || len(notificationToken) > 128 {
		return errors.New("invalid wecomcs notification token")
	}
	w.mu.Lock()
	if _, busy := w.pulling[id]; busy {
		w.mu.Unlock()
		return nil
	}
	w.pulling[id] = struct{}{}
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		delete(w.pulling, id)
		w.mu.Unlock()
	}()
	repo := w.svc.wecomCSRepo
	if repo == nil || w.svc.ingressSvc == nil {
		return errors.New("wecomcs 账号仓储或入站服务未装配")
	}
	acc, err := repo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("读取客服账号 %d: %w", id, err)
	}
	if acc == nil || acc.Status != 1 || acc.OpenKfID == "" || acc.CorpID == "" || acc.Secret == "" {
		return errors.New("微信客服账号未启用或配置不完整")
	}
	return w.pullPages(ctx, acc, w.clientFor(id), notificationToken)
}

func (w *wecomCSMessagePuller) pullAccount(ctx context.Context, acc *model.WeComCSAccount, client *wecomcs.Client) error {
	return w.pullPages(ctx, acc, client, "")
}

func (w *wecomCSMessagePuller) pullPages(ctx context.Context, acc *model.WeComCSAccount, client *wecomcs.Client, notificationToken string) error {
	if acc == nil || client == nil {
		return errors.New("wecomcs 账号或客户端为空")
	}
	token, err := client.GetToken(ctx, acc.CorpID, acc.Secret)
	if err != nil {
		return fmt.Errorf("get token: %w", err)
	}
	cursor := acc.SyncCursor
	accountID := strconv.FormatUint(uint64(acc.ID), 10)
	for page := 0; page < 50; page++ {
		resp, err := client.SyncMsg(ctx, token, wecomcs.SyncMsgReq{
			Cursor:   cursor,
			Token:    notificationToken,
			OpenKfID: acc.OpenKfID,
			Limit:    1000,
		})
		if err != nil {
			return err
		}
		pageFailed := false
		for i := range resp.MsgList {
			msg := resp.MsgList[i]
			if msg.Origin == 3 && (msg.MsgID == "" || msg.ExternalUserID == "" || msg.OpenKfID != acc.OpenKfID || msg.SendTime <= 0) {
				return fmt.Errorf("微信客服客户消息身份或时间无效 account=%d page=%d index=%d", acc.ID, page, i)
			}
			in := msg.ToInbound(accountID)
			if in == nil {
				continue
			}
			if _, err := w.ingress(ctx, in); err != nil {
				logger.Warnf("[WeComCS] ingress msg=%s failed: %v", msg.MsgID, err)
				pageFailed = true
			}
		}
		if pageFailed {
			return fmt.Errorf("[WeComCS] account=%d page=%d 消息入站失败", acc.ID, page)
		}
		next := resp.NextCursor
		if next == "" || next == cursor {
			if resp.HasMore != 0 {
				return errors.New("wecomcs 分页游标未推进")
			}
			break
		}
		if err := w.saveCursor(ctx, acc.ID, next); err != nil {
			logger.Warnf("[WeComCS] update cursor account=%d failed: %v", acc.ID, err)
			return fmt.Errorf("[WeComCS] 游标持久化失败 account=%d: %w", acc.ID, err)
		}
		cursor = next
		acc.SyncCursor = cursor
		if resp.HasMore == 0 {
			break
		}
	}
	return nil
}

func (s *WebhookService) startWeComCSSweeper(ctx context.Context) {
	w := s.ensureWeComCS()
	s.wg.Add(1)
	utils.SafeGo(ctx, "wecomcs.sweeper", func(ctx context.Context) {
		defer s.wg.Done()
		ticker := time.NewTicker(wecomCSPullInterval)
		defer ticker.Stop()
		for {
			select {
			case <-s.stopCh:
				return
			case <-ticker.C:
				if s.wecomCSRepo == nil {
					continue
				}
				_, fanErr := tenant.Fanout(ctx, nil, func(tenantCtx context.Context, _ uint) (int64, error) {
					accs, err := s.wecomCSRepo.ListActive(tenantCtx)
					if err != nil {
						return 0, err
					}
					for _, acc := range accs {
						if acc == nil {
							continue
						}
						if err := w.pullOnce(tenantCtx, acc.ID); err != nil {
							logger.Warnf("[WeComCS] sweep account=%d failed: %v", acc.ID, err)
						}
					}
					return int64(len(accs)), nil
				})
				if fanErr != nil {
					logger.Warnf("[WeComCS] list active accounts failed: %v", fanErr)
					continue
				}
			}
		}
	})
}
