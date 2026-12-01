package service

// proactive_reach_dnc_key_test.go F-S096-01 回归钉：
// 显式 phone/email 分支必须先把收件人解析成 DNC 生产写入的聚合键，再查退订表。
//
// 生产写入的键形（dnc/service.go）：
//   - customer.unified_id：手机优先客户 phone:<sha256>，邮箱优先客户 email:<normalized>；
//   - BlockFromPhone 给陌生号码的降级键 phone:<normalized>。
//
// 旧实现拿裸收件人查库，上面任何一行都命中不了——本文件的用例在旧实现上必须红。

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

// 手机优先客户：BlockFromPhone（SMS STOP 的写入口）落 phone:<hash>，显式手机号必须被拦。
func TestProactiveReach_ExplicitPhoneBlockedByResolvedOneID(t *testing.T) {
	spy := &reachSendSpy{}
	svc, db := newSpyReachService(t, spy)
	ctx := context.Background()

	phone := "13900002401"
	customer := &model.Customer{Phone: phone, Name: "dnc-hash-phone"}
	if err := db.Create(customer).Error; err != nil {
		t.Fatalf("建客户失败: %v", err)
	}
	if !strings.HasPrefix(customer.UnifiedID, PhoneOneIDPrefix) ||
		customer.UnifiedID == PhoneOneIDPrefix+phone {
		t.Fatalf("手机优先客户的 OneID 应为 phone:<hash>，实际 %q", customer.UnifiedID)
	}

	dncSvc := NewDoNotContactService(repository.NewCustomerDoNotContactRepository(db))
	if err := dncSvc.BlockFromPhone(ctx, phone, model.DNCSourceSMSKeyword); err != nil {
		t.Fatalf("写退订记录失败: %v", err)
	}
	svc.SetDoNotContact(dncSvc)

	var row model.CustomerDoNotContact
	if err := db.Where("one_id = ?", customer.UnifiedID).First(&row).Error; err != nil {
		t.Fatalf("BlockFromPhone 应写真实 OneID 行: %v", err)
	}

	// 旧口径（裸号码）不命中生产行——先把缺陷形状钉住。
	if blocked, err := dncSvc.IsBlockedStrict(ctx, phone, "sms"); err != nil || blocked {
		t.Fatalf("裸号码不应命中 phone:<hash> 行: blocked=%v err=%v", blocked, err)
	}

	// 规范号码与非规范写法都必须解析到同一 OneID。
	for _, input := range []string{phone, "+86 139-0000-2401"} {
		if _, err := svc.ReachByCustomer(ctx, &ProactiveReachRequest{
			Phone: input, Content: "营销内容",
		}); !errors.Is(err, ErrDoNotContact) {
			t.Fatalf("显式手机号 %q 命中生产退订行必须拒发，实际 err=%v", input, err)
		}
	}
	if spy.total() != 0 {
		t.Fatalf("退订客户不得外发，实际 %+v", *spy)
	}
}

// 陌生号码：BlockFromPhone 的 phone:<normalized> 降级键同样必须被拦。
func TestProactiveReach_ExplicitPhoneBlockedByFallbackPhoneKey(t *testing.T) {
	spy := &reachSendSpy{}
	svc, db := newSpyReachService(t, spy)
	ctx := context.Background()

	phone := "13800002402"
	dncSvc := NewDoNotContactService(repository.NewCustomerDoNotContactRepository(db))
	dncSvc.SetPhoneResolver(func(context.Context, string) string { return "" })
	if err := dncSvc.BlockFromPhone(ctx, "+86 138-0000-2402", model.DNCSourceSMSKeyword); err != nil {
		t.Fatalf("写退订记录失败: %v", err)
	}
	svc.SetDoNotContact(dncSvc)

	var row model.CustomerDoNotContact
	if err := db.Where("one_id = ?", PhoneOneIDPrefix+phone).First(&row).Error; err != nil {
		t.Fatalf("降级键 phone:<normalized> 未写入: %v", err)
	}
	if _, err := svc.ReachByCustomer(ctx, &ProactiveReachRequest{
		Phone: phone, Content: "营销内容",
	}); !errors.Is(err, ErrDoNotContact) {
		t.Fatalf("命中 phone:<normalized> 降级键必须拒发，实际 %v", err)
	}
	if spy.total() != 0 {
		t.Fatalf("退订号码不得外发，实际 %+v", *spy)
	}
}

// 邮箱优先客户：email:<normalized> 行必须命中；大小写/空格写法归一后同样命中。
func TestProactiveReach_ExplicitEmailBlockedByEmailOneID(t *testing.T) {
	spy := &reachSendSpy{}
	svc, db := newSpyReachService(t, spy)
	ctx := context.Background()

	email := "optout@example.com"
	customer := &model.Customer{Email: email, Name: "dnc-email"}
	if err := db.Create(customer).Error; err != nil {
		t.Fatalf("建客户失败: %v", err)
	}
	if customer.UnifiedID != "email:"+email {
		t.Fatalf("邮箱优先客户的 OneID 应为 email:<normalized>，实际 %q", customer.UnifiedID)
	}

	dncSvc := NewDoNotContactService(repository.NewCustomerDoNotContactRepository(db))
	if err := dncSvc.Block(ctx, customer.UnifiedID, model.DoNotContactChannelAll, "manual"); err != nil {
		t.Fatalf("写退订记录失败: %v", err)
	}
	svc.SetDoNotContact(dncSvc)

	for _, input := range []string{email, " OptOut@Example.COM "} {
		if _, err := svc.ReachByCustomer(ctx, &ProactiveReachRequest{
			Email: input, Content: "营销内容",
		}); !errors.Is(err, ErrDoNotContact) {
			t.Fatalf("显式邮箱 %q 命中生产退订行必须拒发，实际 err=%v", input, err)
		}
	}
	if spy.total() != 0 {
		t.Fatalf("退订邮箱不得外发，实际 %+v", *spy)
	}
}

// 手机优先客户只给了邮箱：DNC 行是 phone:<hash>，邮箱分支必须反查客户后命中。
// 这是旧实现（只查 email:<addr>）漏拦的典型形态。
func TestProactiveReach_ExplicitEmailBlockedByPhoneFirstCustomerOneID(t *testing.T) {
	spy := &reachSendSpy{}
	svc, db := newSpyReachService(t, spy)
	ctx := context.Background()

	phone := "13700002403"
	email := "phonefirst@example.com"
	customer := &model.Customer{Phone: phone, Email: email, Name: "dnc-phone-first"}
	if err := db.Create(customer).Error; err != nil {
		t.Fatalf("建客户失败: %v", err)
	}
	if !strings.HasPrefix(customer.UnifiedID, PhoneOneIDPrefix) {
		t.Fatalf("手机优先客户的 OneID 应为 phone:<hash>，实际 %q", customer.UnifiedID)
	}

	dncSvc := NewDoNotContactService(repository.NewCustomerDoNotContactRepository(db))
	if err := dncSvc.Block(ctx, customer.UnifiedID, model.DoNotContactChannelAll, "manual"); err != nil {
		t.Fatalf("写退订记录失败: %v", err)
	}
	svc.SetDoNotContact(dncSvc)

	// 旧口径（email:<addr>）不命中 phone:<hash>——钉住缺陷形状。
	if blocked, err := dncSvc.IsBlockedStrict(ctx, "email:"+email, "email"); err != nil || blocked {
		t.Fatalf("email:<addr> 不应命中 phone:<hash> 行: blocked=%v err=%v", blocked, err)
	}

	if _, err := svc.ReachByCustomer(ctx, &ProactiveReachRequest{
		Email: email, Content: "营销内容",
	}); !errors.Is(err, ErrDoNotContact) {
		t.Fatalf("邮箱属于已退订的手机优先客户时必须拒发，实际 %v", err)
	}
	if spy.total() != 0 {
		t.Fatalf("退订客户不得外发，实际 %+v", *spy)
	}
}

// 未预置任何 DNC 行时，显式 phone/email 仍必须正常发送（修复不能变成"一律拒发"）。
func TestProactiveReach_ExplicitRecipientsNotBlockedStillSend(t *testing.T) {
	spy := &reachSendSpy{}
	svc, _ := newSpyReachService(t, spy)
	ctx := context.Background()

	phone := "13600002404"
	if _, err := svc.ReachByCustomer(ctx, &ProactiveReachRequest{
		Phone: phone, Content: "营销内容",
	}); err != nil {
		t.Fatalf("未退订号码应正常发送: %v", err)
	}
	email := "send@example.com"
	if _, err := svc.ReachByCustomer(ctx, &ProactiveReachRequest{
		Email: email, Content: "营销内容",
	}); err != nil {
		t.Fatalf("未退订邮箱应正常发送: %v", err)
	}
	if len(spy.sms) != 1 || spy.sms[0] != phone {
		t.Fatalf("短信应恰好外发一次到 %s: %+v", phone, *spy)
	}
	if len(spy.email) != 1 || spy.email[0] != email {
		t.Fatalf("邮件应恰好外发一次到 %s: %+v", email, *spy)
	}
}

// erroringDoNotContactRepo 模拟退订表查询故障；任何读取都应报错。
type erroringDoNotContactRepo struct{ err error }

func (r erroringDoNotContactRepo) Create(context.Context, *model.CustomerDoNotContact) (bool, error) {
	return false, r.err
}

func (r erroringDoNotContactRepo) ExistsByOneIDAndChannels(context.Context, string, []string) (bool, error) {
	return false, r.err
}

func (r erroringDoNotContactRepo) DeleteByOneIDAndChannel(context.Context, string, string) error {
	return r.err
}

func (r erroringDoNotContactRepo) ListByOneID(context.Context, string) ([]*model.CustomerDoNotContact, error) {
	return nil, r.err
}

// DNC 查询错误必须 fail-closed（与 IsBlockedStrict 的既有口径一致）。
func TestProactiveReach_ExplicitRecipientsFailClosedOnDNCError(t *testing.T) {
	cases := []struct {
		name string
		req  *ProactiveReachRequest
	}{
		{name: "phone", req: &ProactiveReachRequest{Phone: "13500002405", Content: "营销内容"}},
		{name: "email", req: &ProactiveReachRequest{Email: "failclosed@example.com", Content: "营销内容"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spy := &reachSendSpy{}
			svc := NewProactiveReachService(nil, nil, nil)
			svc.SetSMSRegistry(func() (func(context.Context, string, string, string, map[string]string) (string, error), error) {
				return func(_ context.Context, phone, _, _ string, _ map[string]string) (string, error) {
					spy.sms = append(spy.sms, phone)
					return "sms_spy", nil
				}, nil
			})
			svc.SetEmailRegistry(func(_ context.Context, _ uint, to, _, _ string, _ []string) (string, error) {
				spy.email = append(spy.email, to)
				return "email_spy", nil
			})

			dncSvc := NewDoNotContactService(erroringDoNotContactRepo{err: errors.New("dnc db down")})
			dncSvc.SetPhoneResolver(func(_ context.Context, phone string) string {
				return PhoneOneIDPrefix + phone
			})
			dncSvc.SetEmailResolver(func(_ context.Context, email string) string {
				return EmailOneIDPrefix + email
			})
			svc.SetDoNotContact(dncSvc)

			if _, err := svc.ReachByCustomer(context.Background(), tc.req); !errors.Is(err, ErrDoNotContact) {
				t.Fatalf("DNC 查询失败必须按已退订拒发，实际 %v", err)
			}
			if spy.total() != 0 {
				t.Fatalf("查询失败时不得外发，实际 %+v", *spy)
			}
		})
	}
}

// recordingDoNotContactRepo 记录被查询的 oneID，并按预置集合返回命中（不依赖真实库）。
type recordingDoNotContactRepo struct {
	blocked map[string]bool
	queries []string
	err     error
}

func (r *recordingDoNotContactRepo) Create(context.Context, *model.CustomerDoNotContact) (bool, error) {
	return false, nil
}

func (r *recordingDoNotContactRepo) ExistsByOneIDAndChannels(_ context.Context, oneID string, _ []string) (bool, error) {
	r.queries = append(r.queries, oneID)
	if r.err != nil {
		return false, r.err
	}
	return r.blocked[oneID], nil
}

func (r *recordingDoNotContactRepo) DeleteByOneIDAndChannel(context.Context, string, string) error {
	return nil
}

func (r *recordingDoNotContactRepo) ListByOneID(context.Context, string) ([]*model.CustomerDoNotContact, error) {
	return nil, nil
}

// 显式分支必须用解析后的生产键查 DNC，而不是裸收件人（无需数据库的回归钉）。
func TestProactiveReach_ExplicitBranchesQueryDNCByResolvedKey(t *testing.T) {
	const (
		phone    = "13900002406"
		email    = "resolved@example.com"
		phoneKey = "phone:resolved-hash"
		emailKey = "phone:phone-first-hash"
	)
	cases := []struct {
		name      string
		req       *ProactiveReachRequest
		blocked   bool
		wantQuery string
		wantSMS   []string
		wantEmail []string
	}{
		{
			name:      "phone_blocked",
			req:       &ProactiveReachRequest{Phone: phone, Content: "营销内容"},
			blocked:   true,
			wantQuery: phoneKey,
		},
		{
			name:      "email_blocked",
			req:       &ProactiveReachRequest{Email: email, Content: "营销内容"},
			blocked:   true,
			wantQuery: emailKey,
		},
		{
			name:      "phone_not_blocked",
			req:       &ProactiveReachRequest{Phone: phone, Content: "营销内容"},
			wantQuery: phoneKey,
			wantSMS:   []string{phone},
		},
		{
			name:      "email_not_blocked",
			req:       &ProactiveReachRequest{Email: email, Content: "营销内容"},
			wantQuery: emailKey,
			wantEmail: []string{email},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spy := &reachSendSpy{}
			repo := &recordingDoNotContactRepo{blocked: map[string]bool{}}
			if tc.blocked {
				repo.blocked[tc.wantQuery] = true
			}
			svc := NewProactiveReachService(nil, nil, nil)
			svc.SetSMSRegistry(func() (func(context.Context, string, string, string, map[string]string) (string, error), error) {
				return func(_ context.Context, phone, _, _ string, _ map[string]string) (string, error) {
					spy.sms = append(spy.sms, phone)
					return "sms_spy", nil
				}, nil
			})
			svc.SetEmailRegistry(func(_ context.Context, _ uint, to, _, _ string, _ []string) (string, error) {
				spy.email = append(spy.email, to)
				return "email_spy", nil
			})
			dncSvc := NewDoNotContactService(repo)
			dncSvc.SetPhoneResolver(func(_ context.Context, got string) string {
				if got == phone {
					return phoneKey
				}
				return ""
			})
			dncSvc.SetEmailResolver(func(_ context.Context, got string) string {
				if got == email {
					return emailKey
				}
				return ""
			})
			svc.SetDoNotContact(dncSvc)

			_, err := svc.ReachByCustomer(context.Background(), tc.req)
			if tc.blocked {
				if !errors.Is(err, ErrDoNotContact) {
					t.Fatalf("命中生产退订键必须拒发，实际 %v", err)
				}
				if spy.total() != 0 {
					t.Fatalf("退订后不得外发，实际 %+v", *spy)
				}
			} else {
				if err != nil {
					t.Fatalf("未命中退订键应正常发送，实际 %v", err)
				}
				if len(spy.sms) != len(tc.wantSMS) || len(spy.email) != len(tc.wantEmail) {
					t.Fatalf("外发次数不符: sms=%v email=%v", spy.sms, spy.email)
				}
				if len(tc.wantSMS) == 1 && spy.sms[0] != tc.wantSMS[0] {
					t.Fatalf("短信收件人不符: %v", spy.sms)
				}
				if len(tc.wantEmail) == 1 && spy.email[0] != tc.wantEmail[0] {
					t.Fatalf("邮件收件人不符: %v", spy.email)
				}
			}
			if len(repo.queries) != 1 || repo.queries[0] != tc.wantQuery {
				t.Fatalf("DNC 查询键应为 %q（裸收件人不可命中），实际 %v", tc.wantQuery, repo.queries)
			}
		})
	}
}

// ResolveOneIDForChannel 的归一化与降级键口径（不依赖库）。
func TestDNCResolveOneIDForChannel_KeyShapes(t *testing.T) {
	svc := NewDoNotContactService(nil)
	svc.SetPhoneResolver(func(context.Context, string) string { return "" })
	svc.SetEmailResolver(func(context.Context, string) string { return "" })

	phoneCases := map[string]string{
		"13800138000":       "phone:13800138000",
		"+86 138-0013-8000": "phone:13800138000",
	}
	for input, want := range phoneCases {
		if got := svc.ResolveOneIDForChannel(context.Background(), "sms", input); got != want {
			t.Errorf("sms %q => %q, want %q", input, got, want)
		}
	}

	emailCases := map[string]string{
		"optout@example.com":       "email:optout@example.com",
		" OptOut@Example.COM ":     "email:optout@example.com",
		"email:optout@example.com": "email:optout@example.com",
	}
	for input, want := range emailCases {
		if got := svc.ResolveOneIDForChannel(context.Background(), "email", input); got != want {
			t.Errorf("email %q => %q, want %q", input, got, want)
		}
	}

	// 反查命中时以真实 OneID 为准（邮箱属于手机优先客户时也应返回 phone:<hash>）。
	svc.SetEmailResolver(func(context.Context, string) string { return "phone:deadbeef" })
	if got := svc.ResolveOneIDForChannel(context.Background(), "email", "x@example.com"); got != "phone:deadbeef" {
		t.Errorf("反查命中应以真实 OneID 为准，实际 %q", got)
	}
	svc.SetPhoneResolver(func(context.Context, string) string { return "phone:deadbeef" })
	if got := svc.ResolveOneIDForChannel(context.Background(), "sms", "13800138000"); got != "phone:deadbeef" {
		t.Errorf("反查命中应以真实 OneID 为准，实际 %q", got)
	}

	if got := svc.ResolveOneIDForChannel(context.Background(), "sms", "   "); got != "" {
		t.Errorf("空标识应返回空键，实际 %q", got)
	}
}
