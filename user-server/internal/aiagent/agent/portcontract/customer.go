package portcontract

import (
	"context"
	"errors"

	"hivemtk-user/internal/model"
)

// ErrTenantRequired 端口调用缺少租户绑定（S062-01）。
// 多租户模式下所有触达数据的端口方法都必须携带请求 ctx，租户由 ctx 派生；
// 拿不到租户时适配器必须拒绝而不是回落默认租户（那样会把漏配变成静默串库）。
var ErrTenantRequired = errors.New("端口调用缺少租户上下文（多租户模式必须绑定租户）")

// ErrCustomerNotFound 客户不存在错误（sentinel）。
// 工具层依赖此 sentinel 区分"客户不存在"与其他错误，避免 import service 包；
// CustomerPort 实现方在底层返回 service.ErrCustomerNotFound 时应映射为本 sentinel。
var ErrCustomerNotFound = errors.New("客户不存在")

// CustomerIdentity 创建/更新客户的最小可识别身份子集（手机/邮箱/各平台 openID），
// 让工具层无需 import service 包即可传入身份字段。
type CustomerIdentity struct {
	Phone         string
	Email         string
	WechatOpenID  string
	DouyinOpenID  string
	XiaohongshuID string
}

// CustomerProfileView 客户 360° 视图（工具层投影）：
// Customer 为客户主表记录，RecentEvents 为最近客户行为事件（用于上下文），Tags 为长期画像标签。
type CustomerProfileView struct {
	Customer     *model.Customer        `json:"customer"`
	RecentEvents []*model.CustomerEvent `json:"recent_events,omitempty"`
	Tags         []string               `json:"tags,omitempty"`
}

// CustomerPort 客户领域能力端口
// （实现方 service.CustomerService，消费方 tooluse/customer_tools.go 等客户相关工具）
//
// 每个方法都接收请求 ctx：租户、超时与取消都只经 ctx 传递。适配器必须把 ctx
// 原样下传，禁止用 context.Background() 顶替（S062-01：那会丢掉租户，多租户
// 模式下被隔离 callback 拒绝，单租户模式下静默写进默认租户）。
type CustomerPort interface {
	GetCustomerProfile(ctx context.Context, customerID string) (*CustomerProfileView, error)
	CreateOrUpdate(ctx context.Context, identity *CustomerIdentity) (*model.Customer, error)
	MergeCustomers(ctx context.Context, primaryID, secondaryID string) error
	AddTags(ctx context.Context, customerID string, tags []string) error
	RemoveTags(ctx context.Context, customerID string, tags []string) error
}
