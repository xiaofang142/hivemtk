// Package authctx 承载「请求已通过某道授权判定」的跨层标记。
//
// 为什么需要它：Gin 的 c.Set/c.Get 挂在 gin.Context 上，service 层拿到的是
// 标准 context.Context（c.Request.Context()），两者不是同一个对象 —— 中间件
// 在 gin 里存的值不会自动出现在 ctx 里。而「调用者是不是平台运营方」这个判定
// 必须让 service 层看得见，否则直接调用 service 的代码可以绕过路由中间件
// （F-S079-01：UpdatePlatformDefault 曾只校验键是否平台级，不校验调用者身份）。
//
// 约定：
//   - 只有 middleware.PlatformOperatorMiddleware 在所有判定通过后写入本标记；
//   - 只有平台自有、不经 HTTP 的写入口可以显式构造带标记的 ctx，且必须注明理由；
//   - 读侧一律 fail-closed：没有标记就是没有授权，而不是「默认放行」。
package authctx

import "context"

// platformOperatorKey 是私有类型：外部包既造不出同值键，也读不到标记。
type platformOperatorKey struct{}

// WithPlatformOperator 标记 ctx 的调用者已通过平台运营方判定。
func WithPlatformOperator(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, platformOperatorKey{}, true)
}

// IsPlatformOperator 报告 ctx 是否带有平台运营方标记。
//
// 只认显式写入的 true：键存在但值不是 true（例如被篡改成 false）同样按未授权处理。
func IsPlatformOperator(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	ok, _ := ctx.Value(platformOperatorKey{}).(bool)
	return ok
}
