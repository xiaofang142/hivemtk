package model

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type AdapterAccount struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	GroupCode string `gorm:"primaryKey;type:varchar(64);not null" json:"group_code"`
	ID        uint   `gorm:"primaryKey;autoIncrement:false" json:"id"`

	OwnerUserID    uint   `gorm:"default:0;index" json:"owner_user_id"`
	AccountName    string `gorm:"type:varchar(100)" json:"account_name"`
	Status         int    `gorm:"default:1;index" json:"status"`
	WebhookEnabled bool   `gorm:"default:false" json:"webhook_enabled"`
	AIAgentEnabled bool   `gorm:"default:false" json:"ai_agent_enabled"`

	AccessToken    string     `gorm:"type:text" json:"access_token"`
	TokenExpires   *time.Time `gorm:"column:token_expires" json:"token_expires"`
	TokenExpiresAt time.Time  `gorm:"-" json:"-" adapter:"token_expires_at"`

	LoginState    string     `gorm:"type:varchar(32);default:'offline'" json:"login_state"`
	RiskLevel     string     `gorm:"type:varchar(20);default:'normal'" json:"risk_level"`
	RiskMessage   string     `gorm:"-" json:"risk_message" adapter:"risk_message"`
	DailyMsgQuota int        `gorm:"default:500" json:"daily_msg_quota"`
	DailyMsgUsed  int        `gorm:"default:0" json:"daily_msg_used"`
	QuotaResetAt  *time.Time `json:"quota_reset_at"`
	Weight        int        `gorm:"default:100" json:"weight"`
	FriendCount   int        `gorm:"-" json:"friend_count" adapter:"friend_count"`
	GroupCount    int        `gorm:"-" json:"group_count" adapter:"group_count"`

	LastSyncAt    *time.Time `json:"last_sync_at"`
	LastActiveAt  *time.Time `json:"last_active_at"`
	LastErrorAt   *time.Time `json:"last_error_at"`
	LastErrorMsg  string     `gorm:"type:text" json:"last_error_msg"`
	TotalSent     int64      `gorm:"default:0" json:"total_sent"`
	TotalReceived int64      `gorm:"default:0" json:"total_received"`
	ErrorCount    int        `gorm:"default:0" json:"error_count"`

	PollingOwner       string     `gorm:"type:varchar(100);default:''" json:"polling_owner"`
	PollingHeartbeatAt *time.Time `json:"polling_heartbeat_at"`

	SyncCursor    string     `gorm:"type:varchar(512)" json:"sync_cursor"`
	CursorUpdated *time.Time `gorm:"column:cursor_updated_at" json:"cursor_updated_at"`
	LastOnlineAt  *time.Time `json:"last_online_at"`

	Config JSONMap `gorm:"type:jsonb" json:"-"`

	CorpID         string `gorm:"-" json:"corp_id,omitempty" adapter:"corp_id"`
	CorpSecret     string `gorm:"-" json:"corp_secret,omitempty" adapter:"corp_secret"`
	AgentID        int    `gorm:"-" json:"agent_id,omitempty" adapter:"agent_id"`
	AgentSecret    string `gorm:"-" json:"agent_secret,omitempty" adapter:"agent_secret"`
	CallbackToken  string `gorm:"-" json:"callback_token,omitempty" adapter:"callback_token"`
	EncodingAESKey string `gorm:"-" json:"encoding_aes_key,omitempty" adapter:"encoding_aes_key"`
	WebhookPath    string `gorm:"-" json:"webhook_path,omitempty" adapter:"webhook_path"`

	AppID             string `gorm:"-" json:"app_id,omitempty" adapter:"app_id"`
	AppSecret         string `gorm:"-" json:"app_secret,omitempty" adapter:"app_secret"`
	VerificationToken string `gorm:"-" json:"verification_token,omitempty" adapter:"verification_token"`
	EncryptKey        string `gorm:"-" json:"encrypt_key,omitempty" adapter:"encrypt_key"`

	BotToken      string `gorm:"-" json:"bot_token,omitempty" adapter:"bot_token"`
	BotUsername   string `gorm:"-" json:"bot_username,omitempty" adapter:"bot_username"`
	WebhookURL    string `gorm:"-" json:"webhook_url,omitempty" adapter:"webhook_url"`
	WebhookSecret string `gorm:"-" json:"webhook_secret,omitempty" adapter:"webhook_secret"`

	PhoneNumberID      string `gorm:"-" json:"phone_number_id,omitempty" adapter:"phone_number_id"`
	WhatsAppBusinessID string `gorm:"-" json:"whatsapp_business_id,omitempty" adapter:"whatsapp_business_id"`
	VerifyToken        string `gorm:"-" json:"verify_token,omitempty" adapter:"verify_token"`

	AppKey         string `gorm:"-" json:"app_key,omitempty" adapter:"app_key"`
	AgentKey       string `gorm:"-" json:"-" adapter:"agent_key"`
	Token          string `gorm:"-" json:"token,omitempty" adapter:"token"`
	AESKey         string `gorm:"-" json:"aes_key,omitempty" adapter:"aes_key"`
	InboundEnabled bool   `gorm:"-" json:"inbound_enabled,omitempty" adapter:"inbound_enabled"`
	AIAgentID      string `gorm:"-" json:"ai_agent_id,omitempty" adapter:"ai_agent_id"`
	UserID         uint   `gorm:"-" json:"user_id,omitempty" adapter:"user_id"`

	OriginalID      string `gorm:"-" json:"original_id,omitempty" adapter:"original_id"`
	LifecycleStatus string `gorm:"-" json:"-" adapter:"lifecycle_status"`

	Secret   string `gorm:"-" json:"-" adapter:"secret"`
	OpenKfID string `gorm:"-" json:"open_kfid,omitempty" adapter:"open_kfid"`

	SelfID      string `gorm:"-" json:"self_id,omitempty" adapter:"self_id"`
	HTTPBaseURL string `gorm:"-" json:"http_base_url,omitempty" adapter:"http_base_url"`

	TeamID        string `gorm:"-" json:"team_id,omitempty" adapter:"team_id"`
	SigningSecret string `gorm:"-" json:"signing_secret,omitempty" adapter:"signing_secret"`

	ReceiveID   string `gorm:"-" json:"receive_id,omitempty" adapter:"receive_id"`
	CallbackURL string `gorm:"-" json:"callback_url,omitempty" adapter:"callback_url"`

	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (AdapterAccount) TableName() string { return "adapter_accounts" }

func (a *AdapterAccount) adapterConfigFields() map[string]any {
	out := map[string]any{}
	if a == nil {
		return out
	}
	value := reflect.ValueOf(a).Elem()
	typ := value.Type()
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if field.PkgPath != "" {
			continue
		}
		gormTag := field.Tag.Get("gorm")
		if !gormTagHasDash(gormTag) {
			continue
		}
		key := field.Tag.Get("adapter")
		if key == "" {
			key = strings.Split(field.Tag.Get("json"), ",")[0]
		}
		if key == "" || key == "-" {
			continue
		}
		raw, err := json.Marshal(value.Field(i).Interface())
		if err != nil {
			continue
		}
		var decoded any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			continue
		}
		out[key] = decoded
	}
	return out
}

func gormTagHasDash(tag string) bool {
	for _, part := range strings.Split(tag, ";") {
		if strings.TrimSpace(part) == "-" {
			return true
		}
	}
	return false
}

func (a *AdapterAccount) packAdapterConfig() {
	if a == nil {
		return
	}
	if a.Config == nil {
		a.Config = JSONMap{}
	}
	for key, value := range a.adapterConfigFields() {
		a.Config[key] = value
	}
}

func (a *AdapterAccount) unpackAdapterConfig() {
	if a == nil || len(a.Config) == 0 {
		return
	}
	value := reflect.ValueOf(a).Elem()
	typ := value.Type()
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if field.PkgPath != "" || !gormTagHasDash(field.Tag.Get("gorm")) {
			continue
		}
		key := field.Tag.Get("adapter")
		if key == "" {
			key = strings.Split(field.Tag.Get("json"), ",")[0]
		}
		if key == "" || key == "-" {
			continue
		}
		rawValue, ok := a.Config[key]
		if !ok || rawValue == nil {
			continue
		}
		raw, err := json.Marshal(rawValue)
		if err != nil {
			continue
		}
		fieldValue := value.Field(i)
		if fieldValue.CanAddr() {
			_ = json.Unmarshal(raw, fieldValue.Addr().Interface())
		}
	}
}

func (a *AdapterAccount) BeforeSave(*gorm.DB) error {
	if a == nil {
		return nil
	}
	a.GroupCode = strings.ToLower(strings.TrimSpace(a.GroupCode))
	if a.GroupCode == "" {
		a.GroupCode = inferAdapterGroupCode(a)
	}
	if a.LifecycleStatus != "" {
		a.Status = lifecycleStatusToInt(a.LifecycleStatus)
	} else if a.GroupCode == "wechat_official" && a.Status != 0 {
		a.LifecycleStatus = lifecycleStatusFromInt(a.Status)
	}
	a.packAdapterConfig()
	return nil
}

func (a *AdapterAccount) BeforeCreate(tx *gorm.DB) error {
	if a == nil {
		return nil
	}
	if a.GroupCode == "" {
		a.GroupCode = inferAdapterGroupCode(a)
	}
	if a.GroupCode == "" {
		return fmt.Errorf("adapter account group code required")
	}
	a.GroupCode = strings.ToLower(strings.TrimSpace(a.GroupCode))
	if a.GroupCode == "wechat_official" && a.AppID != "" {
		ctx := tx.Statement.Context
		if ctx == nil {
			ctx = context.Background()
		}
		var count int64
		query := tx.WithContext(tenant.WithSystemScope(ctx)).Model(&AdapterAccount{}).
			Where("tenant_id = ? AND group_code = ? AND config ->> 'app_id' = ?", a.TenantID, a.GroupCode, a.AppID)
		if a.ID != 0 {
			query = query.Where("id <> ?", a.ID)
		}
		if err := query.Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return fmt.Errorf("duplicate adapter account app_id")
		}
	}
	if a.ID != 0 {
		return nil
	}
	if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", "adapter_accounts:"+a.GroupCode).Error; err != nil {
		return err
	}
	var nextID uint
	ctx := tx.Statement.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if err := tx.WithContext(tenant.WithSystemScope(ctx)).Model(&AdapterAccount{}).
		Where("group_code = ?", a.GroupCode).
		Select("COALESCE(MAX(id), 0) + 1").Scan(&nextID).Error; err != nil {
		return err
	}
	a.ID = nextID
	return nil
}

func (a *AdapterAccount) AfterFind(*gorm.DB) error {
	a.unpackAdapterConfig()
	return nil
}

func lifecycleStatusToInt(status string) int {
	if strings.EqualFold(strings.TrimSpace(status), "active") {
		return 1
	}
	return 0
}

func lifecycleStatusFromInt(status int) string {
	if status == 1 {
		return "active"
	}
	return "inactive"
}

func inferAdapterGroupCode(a *AdapterAccount) string {
	if a == nil {
		return ""
	}
	switch {
	case a.OpenKfID != "" || a.PollingOwner == "" && a.CorpID != "" && a.Token != "" && a.AESKey != "" && a.Secret != "":
		if a.OpenKfID != "" {
			return "wecomcs"
		}
	case a.CorpID != "" || a.CorpSecret != "" || a.AgentID > 0 || a.AgentSecret != "":
		return "wecom"
	}
	switch {
	case a.BotUsername != "" || (a.BotToken != "" && a.TeamID == ""):
		return "telegram"
	case a.PhoneNumberID != "" || a.WhatsAppBusinessID != "":
		return "whatsapp"
	case a.AppKey != "":
		return "dingtalk"
	case a.SelfID != "" || a.HTTPBaseURL != "":
		return "onebot"
	case a.TeamID != "" || (a.BotToken != "" && a.TeamID != ""):
		return "slack"
	case a.ReceiveID != "":
		return "wecombot"
	case a.CallbackURL != "" || (a.Secret != "" && a.AppID == "" && a.Token == ""):
		return "custom"
	case a.OriginalID != "" || a.EncodingAESKey != "" || a.LifecycleStatus != "" || (a.AgentKey != "" && a.AppID != ""):
		return "wechat_official"
	case a.VerificationToken != "" || a.EncryptKey != "":
		return "feishu"
	case a.AppID != "" && a.AppSecret != "":
		return "feishu"
	case a.Token != "" && a.AESKey != "":
		return "wecombot"
	}
	return ""
}
