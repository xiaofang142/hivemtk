package cards

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/bcrypt"
)

// nil/空模型保持原有无密码语义；空密码 hash 不产生占位摘要。
func TestShortLinkAccessPassword_NilAndEmpty(t *testing.T) {
	for _, link := range []*model.ShortLink{nil, {}} {
		if hasShortLinkAccessPassword(link) {
			t.Fatal("nil 或空模型不得被当作已配置密码")
		}
		for _, raw := range []string{"", "arbitrary"} {
			if ok, legacy := verifyShortLinkAccessPassword(link, raw); !ok || legacy {
				t.Fatal("nil 或空密码模型必须保留无密码校验语义")
			}
		}
	}
	if hash, err := hashShortLinkAccessPassword(""); err != nil || hash != "" {
		t.Fatalf("空密码必须返回空摘要: hash=%q err=%v", hash, err)
	}
	if hash, err := hashShortLinkAccessPassword(strings.Repeat("x", 73)); err == nil || hash != "" {
		t.Fatal("超长密码必须保留 bcrypt 错误，不能返回可存储摘要")
	}
}

// bcrypt 三种既有前缀及旧明文都须保留正反例，纯校验不能原地升级或改写。
func TestShortLinkAccessPassword_BcryptAndLegacy(t *testing.T) {
	const raw = "short-link-password-test"
	hash, err := hashShortLinkAccessPassword(raw)
	if err != nil {
		t.Fatal(err)
	}
	if hash == raw || !isBcryptHash(hash) || bcrypt.CheckPassword(hash, raw) != nil {
		t.Fatal("非空密码必须生成可验证的 bcrypt 摘要")
	}
	for _, prefix := range []string{"$2a$", "$2b$", "$2y$"} {
		link := &model.ShortLink{Password: prefix + hash[4:]}
		before := link.Password
		if !hasShortLinkAccessPassword(link) {
			t.Fatal("bcrypt 摘要必须被识别为已配置密码")
		}
		if ok, legacy := verifyShortLinkAccessPassword(link, raw); !ok || legacy {
			t.Fatalf("%s 正确密码必须通过 bcrypt 且不能标为旧明文", prefix)
		}
		if ok, legacy := verifyShortLinkAccessPassword(link, "wrong"); ok || legacy {
			t.Fatalf("%s 错误密码必须拒绝且不能降级成旧明文", prefix)
		}
		if link.Password != before {
			t.Fatal("bcrypt 校验不得修改存储值")
		}
	}
	link := &model.ShortLink{Password: raw}
	for _, candidate := range []string{raw, "wrong", "", strings.Repeat("x", 100)} {
		if ok, legacy := verifyShortLinkAccessPassword(link, candidate); ok != (candidate == raw) || !legacy {
			t.Fatal("旧明文必须准确校验并保留 legacy 标志")
		}
		if link.Password != raw {
			t.Fatal("旧明文校验本身不得修改原模型")
		}
	}
	if ok, legacy := verifyShortLinkAccessPassword(&model.ShortLink{Password: "$2a$invalid"}, raw); ok || legacy {
		t.Fatal("损坏 bcrypt 摘要必须拒绝，不能回落明文比较")
	}
}

// 复用现有短链服务 DB 夹具：失败不升级/不计点击，成功立即回写 bcrypt，后续不重复哈希。
func TestShortLinkAccessPassword_LegacySuccessUpgradesStoredPassword(t *testing.T) {
	database := setupShortLinkServiceTestDB(t)
	svc := newTestShortLinkService(database)
	ctx := tenant.WithTenantID(context.Background(), 1)
	const raw = "legacy-password-test"
	link := &model.ShortLink{ShortCode: "legacy-upgrade-test", OriginalURL: "https://example.com/legacy", Password: raw, Status: 1}
	if err := database.WithContext(ctx).Create(link).Error; err != nil {
		t.Fatal(err)
	}
	req := &dto.AccessShortLinkRequest{ShortCode: link.ShortCode, Password: "wrong", IP: "192.0.2.51"}
	guardKey := shortLinkPasswordGuardKey(req.ShortCode, req.IP)
	t.Cleanup(func() { shortLinkPasswordGuard.clear(guardKey) })
	if _, err := svc.AccessShortLink(ctx, req); !errors.Is(err, ErrShortLinkPasswordWrong) {
		t.Fatalf("错误旧密码必须返回拒绝哨兵: %v", err)
	}
	var stored model.ShortLink
	if err := database.WithContext(ctx).First(&stored, link.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Password != raw || stored.ClickCount != 0 {
		t.Fatal("错误密码不得改写旧密码或增加点击次数")
	}
	req.Password = raw
	if response, err := svc.AccessShortLink(ctx, req); err != nil || response == nil || response.OriginalURL != link.OriginalURL {
		t.Fatalf("正确旧密码必须放行: response=%+v err=%v", response, err)
	}
	if err := database.WithContext(ctx).First(&stored, link.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Password == raw || !isBcryptHash(stored.Password) || bcrypt.CheckPassword(stored.Password, raw) != nil {
		t.Fatal("成功访问必须将旧明文立即回写为有效 bcrypt 摘要")
	}
	upgraded := stored.Password
	if _, err := svc.AccessShortLink(ctx, req); err != nil {
		t.Fatalf("升级后的正确密码必须继续可用: %v", err)
	}
	if err := database.WithContext(ctx).First(&stored, link.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Password != upgraded {
		t.Fatal("已升级 bcrypt 密码不得在每次成功访问时重复哈希")
	}
}
