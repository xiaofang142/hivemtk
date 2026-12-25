package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

type OfficeHoursConfig struct {
	Enabled     bool        `json:"enabled"`
	DailyRanges [][2]string `json:"daily_ranges"`
	AwayMessage string      `json:"away_message"`
}

func DefaultOfficeHoursConfig() OfficeHoursConfig {
	return OfficeHoursConfig{
		Enabled:     false,
		DailyRanges: [][2]string{{"09:00", "18:00"}},
		AwayMessage: "您好，当前为非工作时间，我们已在您的消息队列中记录，工作时间内将第一时间回复您。",
	}
}

const officeHoursKVKey = "office.hours"

type OfficeHoursService struct {
	repo *repository.OfficeHoursRepo
}

func NewOfficeHoursService(repo *repository.OfficeHoursRepo) *OfficeHoursService {
	return &OfficeHoursService{repo: repo}
}

func (s *OfficeHoursService) GetConfig(ctx context.Context) OfficeHoursConfig {
	cfg, err := s.GetConfigForEditing(ctx)
	if err != nil {
		return DefaultOfficeHoursConfig()
	}
	return cfg
}

func (s *OfficeHoursService) GetConfigForEditing(ctx context.Context) (OfficeHoursConfig, error) {
	return officeHoursForEditing(repository.NewSystemConfigKVRepository().Get(ctx, officeHoursKVKey))
}

func officeHoursForEditing(raw string, err error) (OfficeHoursConfig, error) {
	if err != nil {
		return OfficeHoursConfig{}, err
	}
	if raw == "" {
		return DefaultOfficeHoursConfig(), nil
	}
	cfg, err := decodeOfficeHours([]byte(raw))
	if err != nil {
		return OfficeHoursConfig{}, err
	}
	defaults := DefaultOfficeHoursConfig()
	if len(cfg.DailyRanges) == 0 {
		cfg.DailyRanges = defaults.DailyRanges
	}
	if strings.TrimSpace(cfg.AwayMessage) == "" {
		cfg.AwayMessage = defaults.AwayMessage
	}
	return cfg, nil
}

func decodeOfficeHours(raw []byte) (OfficeHoursConfig, error) {
	var fields struct {
		Enabled     *bool           `json:"enabled"`
		DailyRanges json.RawMessage `json:"daily_ranges"`
		AwayMessage *string         `json:"away_message"`
	}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return OfficeHoursConfig{}, err
	}
	if fields.Enabled == nil || fields.DailyRanges == nil || fields.AwayMessage == nil {
		return OfficeHoursConfig{}, fmt.Errorf("办公时间配置不完整")
	}
	var periods [][]string
	if err := json.Unmarshal(fields.DailyRanges, &periods); err != nil {
		return OfficeHoursConfig{}, err
	}
	cfg := OfficeHoursConfig{Enabled: *fields.Enabled, AwayMessage: *fields.AwayMessage}
	for _, period := range periods {
		if len(period) != 2 {
			return OfficeHoursConfig{}, fmt.Errorf("办公时段必须包含开始和结束时间")
		}
		cfg.DailyRanges = append(cfg.DailyRanges, [2]string(period))
	}
	return cfg, cfg.validateTimes()
}

func (cfg *OfficeHoursConfig) UnmarshalJSON(raw []byte) error {
	update, err := decodeOfficeHours(raw)
	if err != nil {
		return err
	}
	if err := update.validateUpdate(); err != nil {
		return err
	}
	*cfg = update
	return nil
}

func (cfg OfficeHoursConfig) validateUpdate() error {
	if len(cfg.DailyRanges) == 0 || strings.TrimSpace(cfg.AwayMessage) == "" {
		return fmt.Errorf("请填写离开回复和工作时段")
	}
	for _, period := range cfg.DailyRanges {
		if period[0] > period[1] {
			return fmt.Errorf("工作时段的结束时间不能早于开始时间")
		}
	}
	return nil
}

func (cfg OfficeHoursConfig) validateTimes() error {
	for _, period := range cfg.DailyRanges {
		for _, clock := range period {
			if _, err := time.Parse("15:04", clock); err != nil || len(clock) != 5 {
				return fmt.Errorf("时间格式必须为 HH:MM，收到 %q", clock)
			}
		}
	}
	return nil
}

func (s *OfficeHoursService) SaveConfig(ctx context.Context, cfg *OfficeHoursConfig) error {
	if err := cfg.validateUpdate(); err != nil {
		return err
	}
	if err := cfg.validateTimes(); err != nil {
		return err
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	_, err = repository.NewSystemConfigKVRepository().Upsert(ctx, officeHoursKVKey, string(raw))
	return err
}

func (s *OfficeHoursService) IsWithinOfficeHours(ctx context.Context) bool {
	cfg := s.GetConfig(ctx)
	if !cfg.Enabled || len(cfg.DailyRanges) == 0 {
		return true
	}
	now := time.Now()
	cur := fmt.Sprintf("%02d:%02d", now.Hour(), now.Minute())
	for _, r := range cfg.DailyRanges {
		if cur >= r[0] && cur <= r[1] {
			return true
		}
	}
	return false
}

func (s *OfficeHoursService) AwayMessageFor(ctx context.Context) string {
	if s.IsWithinOfficeHours(ctx) {
		return ""
	}
	cfg := s.GetConfig(ctx)
	return cfg.AwayMessage
}

func (s *OfficeHoursService) SendAwayReplyIfClosed(ctx context.Context, sessionID, conversationID, platform, accountID string) bool {
	msg := s.AwayMessageFor(ctx)
	if msg == "" {
		return false
	}
	cnt, err := s.repo.CountAwayReplyRecent(ctx, conversationID, 2*time.Hour)
	if err != nil || cnt > 0 {
		return false
	}
	now := time.Now()
	rec := &model.MessageHub{
		GroupCode:      normalizeServiceGroupCode(platform),
		MsgID:          fmt.Sprintf("away_%s_%d", sessionID, now.Unix()),
		AccountID:      accountID,
		Direction:      "outbound",
		Status:         "pending",
		MsgType:        "text",
		SenderID:       "system",
		SenderName:     "离开自动回复",
		Content:        msg,
		ConversationID: conversationID,
		TraceID:        "away",
		SentAt:         now,
	}
	return s.repo.CreateMessageHub(ctx, rec) == nil
}
