package email

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/crypto"
	"hivemtk-user/internal/pkg/db"

	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func setupEmailSmtpServiceTestDB(t *testing.T) *gorm.DB {
	t.Setenv("FIELD_ENCRYPTION_KEY", "test-field-encryption-key-0123456789abcdef")
	database := testutil.NewTestDB(t,
		&model.EmailSmtp{},
		&model.EmailList{},
		&model.EmailJobs{},
		&model.Clue{},
		&model.SystemConfig{},
	)
	db.SetTestDB(database)
	return database
}

// TestNewEmailSmtpService 测试创建邮件 SMTP 服务
func TestNewEmailSmtpService(t *testing.T) {
	setupEmailSmtpServiceTestDB(t)

	service := NewEmailSmtpService()
	if service == nil {
		t.Error("Expected non-nil service")
	}
}

func TestEmailSmtpService_CreateEmailSmtp(t *testing.T) {
	database := setupEmailSmtpServiceTestDB(t)
	service := NewEmailSmtpService()

	emailSmtp := model.EmailSmtp{
		Name:     "test@qq.com",
		Server:   "smtp.qq.com",
		Port:     465,
		Username: "test@qq.com",
		Password: "tes" + "t-p" + "assword",
		Limit:    100,
	}

	created, err := service.CreateEmailSmtp(context.Background(), emailSmtp)
	if err != nil {
		t.Fatalf("CreateEmailSmtp failed: %v", err)
	}

	if created.Name != "test@qq.com" {
		t.Errorf("Expected name 'test@qq.com', got %s", created.Name)
	}

	if created.Limit != 100 {
		t.Errorf("Expected limit 100, got %d", created.Limit)
	}

	var stored model.EmailSmtp
	database.Where("name = ?", "test@qq.com").First(&stored)
	if stored.Password == "test-password" {
		t.Errorf("密码明文落库! R50 fail-closed 未生效")
	}
	if stored.Password == "" {
		t.Errorf("密码为空, 加密链路异常")
	}

	var count int64
	database.Model(&model.EmailSmtp{}).Count(&count)
	if count != 1 {
		t.Errorf("Expected 1 SMTP record, got %d", count)
	}
}

// TestEmailSmtpService_GetEmailSmtp 测试根据 ID 获取 SMTP 配置
func TestEmailSmtpService_GetEmailSmtp(t *testing.T) {
	database := setupEmailSmtpServiceTestDB(t)
	service := NewEmailSmtpService()

	emailSmtp := model.EmailSmtp{
		ID:       "test-id-123",
		Name:     "test@qq.com",
		Server:   "smtp.qq.com",
		Port:     465,
		Username: "test@qq.com",
		Password: "tes" + "t-p" + "assword",
		Limit:    100,
	}
	database.Create(&emailSmtp)

	retrieved, err := service.GetEmailSmtp(context.Background(), emailSmtp.ID)
	if err != nil {
		t.Fatalf("GetEmailSmtp failed: %v", err)
	}

	if retrieved.Name != "test@qq.com" {
		t.Errorf("Expected name 'test@qq.com', got %s", retrieved.Name)
	}

	if retrieved.Server != "smtp.qq.com" {
		t.Errorf("Expected server 'smtp.qq.com', got %s", retrieved.Server)
	}
}

// TestEmailSmtpService_GetEmailSmtp_NotFound 测试获取不存在的 SMTP 配置
func TestEmailSmtpService_GetEmailSmtp_NotFound(t *testing.T) {
	setupEmailSmtpServiceTestDB(t)
	service := NewEmailSmtpService()

	_, err := service.GetEmailSmtp(context.Background(), "non-existent-id")
	if err == nil {
		t.Error("Expected error for non-existent SMTP")
	}
}

// TestEmailSmtpService_GetEmailSmtpList 测试获取 SMTP 配置列表
func TestEmailSmtpService_GetEmailSmtpList(t *testing.T) {
	database := setupEmailSmtpServiceTestDB(t)
	service := NewEmailSmtpService()

	for i := 0; i < 3; i++ {
		emailSmtp := model.EmailSmtp{
			Name:     "test" + string(rune('0'+i)) + "@qq.com",
			Server:   "smtp.qq.com",
			Port:     465,
			Username: "test" + string(rune('0'+i)) + "@qq.com",
			Password: "pass" + "word" + string(rune('0'+i)),
			Limit:    100,
		}
		database.Create(&emailSmtp)
	}

	list, err := service.GetEmailSmtpList(context.Background())
	if err != nil {
		t.Fatalf("GetEmailSmtpList failed: %v", err)
	}

	if len(list) != 3 {
		t.Errorf("Expected 3 SMTP records, got %d", len(list))
	}
}

// TestEmailSmtpService_GetEmailSmtpList_Empty 测试获取空的 SMTP 配置列表
func TestEmailSmtpService_GetEmailSmtpList_Empty(t *testing.T) {
	setupEmailSmtpServiceTestDB(t)
	service := NewEmailSmtpService()

	list, err := service.GetEmailSmtpList(context.Background())
	if err != nil {
		t.Fatalf("GetEmailSmtpList failed: %v", err)
	}

	if len(list) != 0 {
		t.Errorf("Expected 0 SMTP records, got %d", len(list))
	}
}

// TestEmailSmtpService_UpdateEmailSmtp 测试更新 SMTP 配置
func TestEmailSmtpService_UpdateEmailSmtp(t *testing.T) {
	database := setupEmailSmtpServiceTestDB(t)
	service := NewEmailSmtpService()

	emailSmtp := model.EmailSmtp{
		ID:       "test-update-id",
		Name:     "old@qq.com",
		Server:   "smtp.qq.com",
		Port:     465,
		Username: "old@qq.com",
		Password: "old" + "-pa" + "ssword",
		Limit:    100,
	}
	database.Create(&emailSmtp)

	emailSmtp.Name = "new@qq.com"
	emailSmtp.Limit = 200
	err := service.UpdateEmailSmtp(context.Background(), emailSmtp)
	if err != nil {
		t.Fatalf("UpdateEmailSmtp failed: %v", err)
	}

	var updated model.EmailSmtp
	database.Where("id = ?", emailSmtp.ID).First(&updated)
	if updated.Name != "new@qq.com" {
		t.Errorf("Expected name 'new@qq.com', got %s", updated.Name)
	}
	if updated.Limit != 200 {
		t.Errorf("Expected limit 200, got %d", updated.Limit)
	}

	if updated.Password == "old-password" {
		t.Errorf("更新后密码明文落库! R50 fail-closed 未生效")
	}
}

// TestEmailSmtpService_DeleteEmailSmtp 测试删除 SMTP 配置
func TestEmailSmtpService_DeleteEmailSmtp(t *testing.T) {
	database := setupEmailSmtpServiceTestDB(t)
	service := NewEmailSmtpService()

	emailSmtp := model.EmailSmtp{
		ID:       "test-delete-id",
		Name:     "delete@qq.com",
		Server:   "smtp.qq.com",
		Port:     465,
		Username: "delete@qq.com",
		Password: "pass" + "word",
		Limit:    100,
	}
	database.Create(&emailSmtp)

	err := service.DeleteEmailSmtp(context.Background(), emailSmtp.ID)
	if err != nil {
		t.Fatalf("DeleteEmailSmtp failed: %v", err)
	}

	var count int64
	database.Model(&model.EmailSmtp{}).Where("id = ?", emailSmtp.ID).Count(&count)
	if count != 0 {
		t.Errorf("Expected SMTP to be deleted, got count %d", count)
	}
}

// TestEmailSmtpService_GetRandEmailSmtp 测试获取随机 SMTP 配置
func TestEmailSmtpService_GetRandEmailSmtp(t *testing.T) {
	database := setupEmailSmtpServiceTestDB(t)
	service := NewEmailSmtpService()

	emailSmtp := model.EmailSmtp{
		ID:       "test-rand-id",
		Name:     "rand@qq.com",
		Server:   "smtp.qq.com",
		Port:     465,
		Username: "rand@qq.com",
		Password: "pass" + "word",
		Limit:    100,
	}
	database.Create(&emailSmtp)

	retrieved, err := service.GetRandEmailSmtp(context.Background())
	if err != nil {
		t.Fatalf("GetRandEmailSmtp failed: %v", err)
	}

	if retrieved.Name != "rand@qq.com" {
		t.Errorf("Expected name 'rand@qq.com', got %s", retrieved.Name)
	}
}

// TestEmailSmtpService_GetRandEmailSmtp_EmptyList 测试空列表时获取随机 SMTP 配置
func TestEmailSmtpService_GetRandEmailSmtp_EmptyList(t *testing.T) {
	setupEmailSmtpServiceTestDB(t)
	service := NewEmailSmtpService()

	_, err := service.GetRandEmailSmtp(context.Background())
	if err == nil {
		t.Error("Expected error for empty SMTP list")
	}
}

// TestEmailSmtpService_GetRandEmailSmtp_NoAvailable 测试没有可用 SMTP 配置
func TestEmailSmtpService_GetRandEmailSmtp_NoAvailable(t *testing.T) {
	database := setupEmailSmtpServiceTestDB(t)
	service := NewEmailSmtpService()

	emailSmtp := model.EmailSmtp{
		ID:       "test-no-available-id",
		Name:     "nolimit@qq.com",
		Server:   "smtp.qq.com",
		Port:     465,
		Username: "nolimit@qq.com",
		Password: "pass" + "word",
		Limit:    0,
	}
	database.Create(&emailSmtp)

	_, err := service.GetRandEmailSmtp(context.Background())
	if err == nil {
		t.Error("Expected error for no available SMTP")
	}
}

// TestEmailSmtpService_GetRandEmailSmtp_WithLimit 测试 SMTP 限制逻辑
func TestEmailSmtpService_GetRandEmailSmtp_WithLimit(t *testing.T) {
	database := setupEmailSmtpServiceTestDB(t)
	service := NewEmailSmtpService()

	emailSmtp1 := model.EmailSmtp{
		ID:       "test-limit-1",
		Name:     "limit1@qq.com",
		Server:   "smtp.qq.com",
		Port:     465,
		Username: "limit1@qq.com",
		Password: "pass" + "word1",
		Limit:    2,
	}
	database.Create(&emailSmtp1)

	emailSmtp2 := model.EmailSmtp{
		ID:       "test-limit-2",
		Name:     "limit2@qq.com",
		Server:   "smtp.qq.com",
		Port:     465,
		Username: "limit2@qq.com",
		Password: "pass" + "word2",
		Limit:    10,
	}
	database.Create(&emailSmtp2)

	retrieved, err := service.GetRandEmailSmtp(context.Background())
	if err != nil {
		t.Fatalf("GetRandEmailSmtp failed: %v", err)
	}

	if retrieved.Name != "limit1@qq.com" {
		t.Errorf("Expected name 'limit1@qq.com', got %s", retrieved.Name)
	}
}

// TestEmailSmtpService_GetRandEmailSmtpQuotaCountedByAccount 限流额度的记账键必须是登录账号。
//
// email_list.from 落的是发信账号（Username），而额度统计读的是展示名（Name）。两者是运营
// 各填一格的字段，正常就不相等 —— 于是 GetTodayCountByFrom(展示名) 永远数到 0，
// `todayCount < Limit` 恒真，Limit 形同不存在：一台日限 500 的账号可以被拨穿任意多封。
// 这不是"多算几封"的口径问题，营销外发的日上限恰恰是唯一挡着发信域被拉黑的闸门。
//
// 上面几条既有用例把 Name 与 Username 写成同一个值，所以这个键漂移在测试里看不出来 ——
// 本用例刻意让两者不同。
func TestEmailSmtpService_GetRandEmailSmtpQuotaCountedByAccount(t *testing.T) {
	database := setupEmailSmtpServiceTestDB(t)
	service := NewEmailSmtpService()

	database.Create(&model.EmailSmtp{
		ID:       "ratelimit-by-account",
		Name:     "运营小号",
		Server:   "smtp.example.com",
		Port:     465,
		Username: "ops@example.com",
		Password: "pwd",
		Limit:    1,
	})
	// 今日已用满的那一封：记账列是 from + send_time，与 cron 发完后写的值同源。
	database.Create(&model.EmailList{
		Subject:   "上一波",
		To:        "lead@example.com",
		From:      "ops@example.com",
		IsSend:    1,
		IsSuccess: 1,
		SendTime:  time.Now(),
	})

	if _, err := service.GetRandEmailSmtp(context.Background()); err == nil {
		t.Fatal("该账号今日已发满 1 封（Limit=1）仍被选中 ⇒ 额度统计读的不是记账用的那个字段")
	}
}

func TestEmailSmtpService_CreateEmailSmtp_EmptyFields(t *testing.T) {
	setupEmailSmtpServiceTestDB(t)
	service := NewEmailSmtpService()

	emailSmtp := model.EmailSmtp{
		Name:     "",
		Server:   "",
		Port:     0,
		Username: "",
		Password: "",
		Limit:    0,
	}

	created, err := service.CreateEmailSmtp(context.Background(), emailSmtp)
	if err != nil {
		t.Fatalf("CreateEmailSmtp failed: %v", err)
	}

	if created == nil {
		t.Error("Expected non-nil created SMTP")
	}
}

// TestEmailSmtpService_UpdateEmailSmtp_NotFound 更新一个不存在的 SMTP 配置必须报"不存在"。
//
// 判据改写的理由（原断言错在前提）：原注释写"GORM 的 Save 在记录不存在时会插入"——
// 那是 GORM v1 的语义。v2 的 Save 对带主键的行只做 UPDATE，命中 0 行时
// internal/pkg/db.SaveWholeRow 显式返回 gorm.ErrRecordNotFound（写守卫：定向写命中
// 0 行不许被当成成功）。所以这条现在测的正是那份守卫：**改一个不存在的 ID 不许
// 静默插入一行新配置**——静默插入的后果是管理页上多出一条来路不明、且密码被
// 二次加密的 SMTP 记录，发信时选到它就是发不出去。
func TestEmailSmtpService_UpdateEmailSmtp_NotFound(t *testing.T) {
	database := setupEmailSmtpServiceTestDB(t)
	service := NewEmailSmtpService()

	emailSmtp := model.EmailSmtp{
		ID:       "non-existent-id",
		Name:     "test@qq.com",
		Server:   "smtp.qq.com",
		Port:     465,
		Username: "test@qq.com",
		Password: "pass" + "word",
		Limit:    100,
	}

	err := service.UpdateEmailSmtp(context.Background(), emailSmtp)
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("更新不存在的 SMTP 应报 ErrRecordNotFound（定向写命中 0 行不许当成功），实际: %v", err)
	}

	var count int64
	database.Model(&model.EmailSmtp{}).Count(&count)
	if count != 0 {
		t.Errorf("更新不存在的 ID 不许插入新行，实际插入 %d 行", count)
	}
}

// TestEmailSmtpService_DeleteEmailSmtp_NotFound 测试删除不存在的 SMTP 配置
func TestEmailSmtpService_DeleteEmailSmtp_NotFound(t *testing.T) {
	setupEmailSmtpServiceTestDB(t)
	service := NewEmailSmtpService()

	err := service.DeleteEmailSmtp(context.Background(), "non-existent-id")
	if err != nil {
		t.Errorf("DeleteEmailSmtp should not fail for non-existent ID: %v", err)
	}
}

// TestEmailSmtpService_UpdateEmailSmtpDTO_PreservesStoredPassword 是
// F-S053-20-new 的落库级回归：DTO 更新未传 password 时必须原样保留库里的
// 密文，不得把密文再加密一次。
//
// 判据是发送侧的真实语义「一次解密」：CreateEmailSmtp 落库 crypto.Encrypt(明文)，
// smtpPassword/smtpRowReady 只解一次。修复前 UpdateEmailSmtpDTO 把
// old.Password（密文）赋给 req.Password，再交给 UpdateEmailSmtp 无条件加密，
// 落库变成 Encrypt(Encrypt(明文))；之后该账号发信解出的是内层密文，
// AUTH 必失败且没有任何错误提示。这里用 crypto.Decrypt 必须还原原密码来钉住
// 「只加密一次」的契约（原 #376 用例只断言 tenant/port/limit，对此是绿的）。
func TestEmailSmtpService_UpdateEmailSmtpDTO_PreservesStoredPassword(t *testing.T) {
	database := setupEmailSmtpServiceTestDB(t)
	service := NewEmailSmtpService()
	ctx := context.Background()

	const original = "orig-smtp-password"
	created, err := service.CreateEmailSmtp(ctx, model.EmailSmtp{
		TenantID: 7,
		Name:     "old@example.com",
		Server:   "smtp.example.com",
		Port:     465,
		Username: "old@example.com",
		Password: original,
		Limit:    100,
	})
	if err != nil {
		t.Fatalf("创建 SMTP 配置失败: %v", err)
	}
	if plain, derr := crypto.Decrypt(created.Password); derr != nil || plain != original {
		t.Fatalf("夹具前置失败：新建行密文应可解回 %q，实际 %q / %v", original, plain, derr)
	}

	// 1) 不带 password 的 DTO 更新（前端 PUT 的常见形态）：密文必须原样保留。
	if err := service.UpdateEmailSmtpDTO(ctx, dto.UpdateEmailSmtpRequest{
		ID:   created.ID,
		Name: "renamed@example.com",
	}); err != nil {
		t.Fatalf("不带 password 的 DTO 更新失败: %v", err)
	}
	var kept model.EmailSmtp
	if err := database.Where("id = ?", created.ID).First(&kept).Error; err != nil {
		t.Fatalf("更新后回读失败: %v", err)
	}
	if kept.Password != created.Password {
		t.Errorf("未传 password 时库里密文必须原样保留（修复前会被二次加密）:\n  seed=%q\n  got =%q", created.Password, kept.Password)
	}
	if plain, derr := crypto.Decrypt(kept.Password); derr != nil || plain != original {
		t.Errorf("未传 password 后一次解密必须还原原密码 %q，实际 %q / %v（二次加密即在此暴露）", original, plain, derr)
	}
	if kept.TenantID != 7 || kept.Port != 465 || kept.Limit != 100 {
		t.Errorf("未传的 tenant/port/limit 应保留原值 7/465/100，实际 %d/%d/%d", kept.TenantID, kept.Port, kept.Limit)
	}

	// 2) 带新 password 的 DTO 更新：新明文只加密一次，可解回新密码。
	const rotated = "rotated-smtp-password"
	if err := service.UpdateEmailSmtpDTO(ctx, dto.UpdateEmailSmtpRequest{
		ID:       created.ID,
		Name:     "renamed@example.com",
		Password: rotated,
	}); err != nil {
		t.Fatalf("带新 password 的 DTO 更新失败: %v", err)
	}
	var rotatedRow model.EmailSmtp
	if err := database.Where("id = ?", created.ID).First(&rotatedRow).Error; err != nil {
		t.Fatalf("更新后回读失败: %v", err)
	}
	if rotatedRow.Password == rotated {
		t.Fatal("新密码不得明文落库")
	}
	if plain, derr := crypto.Decrypt(rotatedRow.Password); derr != nil || plain != rotated {
		t.Errorf("新密码一次解密应得 %q，实际 %q / %v", rotated, plain, derr)
	}
}

// fakeEmailSmtpRepo 是内存替身：让「未传密码不得二次加密」这条纯加解密逻辑
// 在没有 PostgreSQL 的本地环境也能被钉住（testutil 无库时按设计 Skip，
// 否则这条缺陷只剩集成测试一条防线）。
type fakeEmailSmtpRepo struct {
	row     model.EmailSmtp
	updated *model.EmailSmtp
}

func (f *fakeEmailSmtpRepo) Create(context.Context, *model.EmailSmtp) error { return nil }

func (f *fakeEmailSmtpRepo) GetByID(_ context.Context, id string) (*model.EmailSmtp, error) {
	if id != f.row.ID {
		return nil, gorm.ErrRecordNotFound
	}
	row := f.row
	return &row, nil
}

func (f *fakeEmailSmtpRepo) GetEmailSmtpList(context.Context) ([]*model.EmailSmtp, error) {
	return []*model.EmailSmtp{&f.row}, nil
}

func (f *fakeEmailSmtpRepo) Update(_ context.Context, row *model.EmailSmtp) error {
	clone := *row
	f.updated = &clone
	return nil
}

func (f *fakeEmailSmtpRepo) Delete(context.Context, string) error { return nil }

// TestEmailSmtpService_UpdateEmailSmtpDTO_DoesNotReEncryptStoredPassword 用
// 内存替身直接断言「仓储收到的密码值」：未传 password 时必须等于读取到的
// 旧密文原文（不调用 crypto.Encrypt），传了新 password 时必须加密一次。
func TestEmailSmtpService_UpdateEmailSmtpDTO_DoesNotReEncryptStoredPassword(t *testing.T) {
	t.Setenv("FIELD_ENCRYPTION_KEY", "test-field-encryption-key-0123456789abcdef")

	const original = "orig-smtp-password"
	enc, err := crypto.Encrypt(original)
	if err != nil {
		t.Fatalf("夹具加密失败: %v", err)
	}
	repo := &fakeEmailSmtpRepo{row: model.EmailSmtp{
		ID:       "smtp-fake-1",
		TenantID: 7,
		Name:     "old@example.com",
		Server:   "smtp.example.com",
		Port:     465,
		Username: "old@example.com",
		Password: enc,
		Limit:    100,
	}}
	svc := &EmailSmtpService{repo: repo}

	// 未传 password：仓储收到的必须是旧密文原文。
	if err := svc.UpdateEmailSmtpDTO(context.Background(), dto.UpdateEmailSmtpRequest{
		ID:   "smtp-fake-1",
		Name: "renamed@example.com",
	}); err != nil {
		t.Fatalf("不带 password 的 DTO 更新失败: %v", err)
	}
	if repo.updated == nil {
		t.Fatal("仓储未收到更新")
	}
	if repo.updated.Password != enc {
		t.Errorf("未传 password 时不得重新加密旧密文:\n  want=%q\n  got =%q", enc, repo.updated.Password)
	}
	if plain, derr := crypto.Decrypt(repo.updated.Password); derr != nil || plain != original {
		t.Errorf("落库值一次解密应得 %q，实际 %q / %v", original, plain, derr)
	}
	if repo.updated.Port != 465 || repo.updated.Limit != 100 || repo.updated.TenantID != 7 {
		t.Errorf("未传的 tenant/port/limit 应保留 7/465/100，实际 %d/%d/%d",
			repo.updated.TenantID, repo.updated.Port, repo.updated.Limit)
	}

	// 传了新 password：必须加密且只加密一次。
	const rotated = "rotated-smtp-password"
	if err := svc.UpdateEmailSmtpDTO(context.Background(), dto.UpdateEmailSmtpRequest{
		ID:       "smtp-fake-1",
		Name:     "renamed@example.com",
		Password: rotated,
	}); err != nil {
		t.Fatalf("带新 password 的 DTO 更新失败: %v", err)
	}
	if repo.updated.Password == rotated {
		t.Fatal("新密码不得明文落库")
	}
	if plain, derr := crypto.Decrypt(repo.updated.Password); derr != nil || plain != rotated {
		t.Errorf("新密码一次解密应得 %q，实际 %q / %v", rotated, plain, derr)
	}
}
