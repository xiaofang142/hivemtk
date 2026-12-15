package repository

import (
	"context"
	"slices"
	"strings"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
)

type LeadMiningNotifyRouteRepository struct{}

func NewLeadMiningNotifyRouteRepository() *LeadMiningNotifyRouteRepository {
	return &LeadMiningNotifyRouteRepository{}
}

func (r *LeadMiningNotifyRouteRepository) db(ctx context.Context) *gorm.DB { return dbFromCtx(ctx) }

func (r *LeadMiningNotifyRouteRepository) Create(ctx context.Context, m *model.LeadMiningNotifyRoute) error {
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return err
	}
	if m.TenantID != 0 && m.TenantID != tid {
		return ErrLeadTenantRequired
	}
	m.TenantID = tid
	return r.db(ctx).Create(m).Error
}

func (r *LeadMiningNotifyRouteRepository) List(ctx context.Context, channel, accountID string) ([]model.LeadMiningNotifyRoute, error) {
	q, err := leadNotifyScoped(ctx, r.db(ctx))
	if err != nil {
		return nil, err
	}
	q = q.Model(&model.LeadMiningNotifyRoute{}).Where("deleted_at IS NULL")
	if channel != "" {
		q = q.Where("LOWER(TRIM(channel)) IN ?", leadNotifyRouteChannelValues(channel))
	}
	if accountID != "" {
		q = q.Where("account_id = ?", accountID)
	}
	var items []model.LeadMiningNotifyRoute
	err = q.Order("id desc").Find(&items).Error
	return items, err
}

func (r *LeadMiningNotifyRouteRepository) Delete(ctx context.Context, routeID string) error {
	q, err := leadNotifyScoped(ctx, r.db(ctx))
	if err != nil {
		return err
	}
	return q.Where("route_id = ?", strings.TrimSpace(routeID)).Delete(&model.LeadMiningNotifyRoute{}).Error
}

func (r *LeadMiningNotifyRouteRepository) ListEnabledByAccount(ctx context.Context, channel, accountID string) ([]model.LeadMiningNotifyRoute, error) {
	q, err := leadNotifyScoped(ctx, r.db(ctx))
	if err != nil {
		return nil, err
	}
	q = q.Model(&model.LeadMiningNotifyRoute{}).Where("deleted_at IS NULL AND enabled = true")
	if channel != "" {
		q = q.Where("(LOWER(TRIM(channel)) IN ? OR TRIM(channel) = '')", leadNotifyRouteChannelValues(channel))
	}
	if accountID != "" {
		q = q.Where("(account_id = ? OR account_id = '')", accountID)
	}
	var items []model.LeadMiningNotifyRoute
	err = q.Order("id desc").Find(&items).Error
	return items, err
}

func (r *LeadMiningNotifyRouteRepository) ListByChannelAccount(ctx context.Context, channelAccountID uint, channel string) ([]model.LeadMiningNotifyRoute, error) {
	q, err := leadNotifyScoped(ctx, r.db(ctx))
	if err != nil {
		return nil, err
	}
	q = q.Model(&model.LeadMiningNotifyRoute{}).Where("deleted_at IS NULL AND enabled = true")
	q = q.Where("channel_account_id IN ?", []uint{channelAccountID, 0})
	if channel != "" {
		q = q.Where("(LOWER(TRIM(channel)) IN ? OR TRIM(channel) = '')", leadNotifyRouteChannelValues(channel))
	}
	var items []model.LeadMiningNotifyRoute
	err = q.Order("priority ASC, id ASC").Find(&items).Error
	return items, err
}

var leadNotifyRouteChannelGroups = [][]string{
	{"douyin", "抖音", "douyin_web"},
	{"xiaohongshu", "小红书", "xhs", "xhs_web", "xiaohongshu_web"},
	{"personal_wx", "个人微信", "wx_personal", "wechat_personal", "personal_wechat"},
	{"weixin", "微信公众号", "微信", "wechat", "wx"},
	{"wecom", "企业微信", "企微", "wecom_cs", "work_weixin", "wechat_work", "qywx"},
	{"kuaishou", "快手", "kuaishou_web", "ks"},
	{"xianyu", "闲鱼", "xianyu_web"},
	{"telegram", "tg"},
	{"feishu", "飞书", "lark"},
	{"dingtalk", "钉钉"},
	{"tiktok", "tiktok_web"},
	{"jd", "京东", "jd_web", "jingdong", "jd_chat"},
	{"bilibili", "b站", "bilibili_web", "bili"},
	{"weibo", "微博", "weibo_web", "wb"},
	{"pdd", "拼多多", "pdd_web", "pinduoduo"},
	{"taobao", "淘宝/天猫", "taobao_web", "tmall", "qianniu"},
	{"douyin_shop", "抖店飞鸽", "douyin_shop_web", "jinritemai", "feige"},
	{"kuaishou_shop", "快手小店", "kuaishou_shop_web", "kwaixiaodian", "kuaishouxiao"},
	{"shopee", "shopee_web", "shopee_seller"},
	{"walmart_us", "walmart", "walmart_web"},
	{"sms", "短信"},
	{"email", "邮件", "mail"},
	{"web", "web widget", "网页客服"},
	{"web_embed", "网页"},
	{"card", "卡片"},
}

func leadNotifyRouteChannelValues(raw string) []string {
	channel := strings.ToLower(strings.TrimSpace(raw))
	for _, group := range leadNotifyRouteChannelGroups {
		if slices.Contains(group, channel) {
			return group
		}
	}
	return []string{channel}
}

func LeadNotifySourceChannelCode(raw string) string {
	return leadNotifyRouteChannelValues(raw)[0]
}

func (r *LeadMiningNotifyRouteRepository) GetByRouteID(ctx context.Context, routeID string) (*model.LeadMiningNotifyRoute, error) {
	q, err := leadNotifyScoped(ctx, r.db(ctx))
	if err != nil {
		return nil, err
	}
	var route model.LeadMiningNotifyRoute
	if err := q.Where("route_id = ? AND deleted_at IS NULL", strings.TrimSpace(routeID)).First(&route).Error; err != nil {
		return nil, err
	}
	return &route, nil
}

func (r *LeadMiningNotifyRouteRepository) AppendDeliveryRecords(ctx context.Context, routeID, records string) error {
	q, err := leadNotifyScoped(ctx, r.db(ctx))
	if err != nil {
		return err
	}
	return _db.EnsureAffected(q.Model(&model.LeadMiningNotifyRoute{}).
		Where("route_id = ?", routeID).
		Update("delivery_records", gorm.Expr(
			"CASE WHEN jsonb_typeof(COALESCE(delivery_records, '[]'::jsonb)) = 'array' "+
				"THEN (COALESCE(delivery_records, '[]'::jsonb) || ?::jsonb) "+
				"ELSE ?::jsonb END",
			records, records,
		)))
}

func leadNotifyScoped(ctx context.Context, db *gorm.DB) (*gorm.DB, error) {
	tid, err := leadNotifyTenantID(ctx)
	if err != nil {
		return nil, err
	}
	return db.Where("tenant_id = ?", tid), nil
}
