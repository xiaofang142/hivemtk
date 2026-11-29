package tooluse

// tool_actor.go 工具"执行主体"的唯一可信来源（F-S063-01）。
//
// 背景：browser_* / egolite_run 一度把「以哪个用户本机已登录浏览器执行」的 user_id
// 直接从模型 args 读取。模型（或经提示注入的模型）因此可以选择以**别人**的身份执行
// 点击/填写/上传——OWASP LLM01（提示注入）升级为 LLM06（越权执行）。
//
// 纪律：执行主体只能来自服务端 ToolContext（鉴权层写入），永远不从模型参数取。
// 模型参数里的 user_id 只允许"重复"服务端已确定的主体；不一致即拒绝。
// 没有可信主体时按工具语义 fail-closed（能回落到服务端行归属的才回落）。

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// ActorUserID 返回本次工具调用的可信执行主体（用户 ID）。
//
// 取值顺序：ToolContext.UserID（鉴权层显式写入）→ CallerID 的十进制形式。
// 都取不到或 ≤0 时返回 0，表示"调用链没有可归属的主体"。
func ActorUserID(ctx context.Context) uint {
	tc := GetToolContext(ctx)
	if tc == nil {
		return 0
	}
	if tc.UserID > 0 {
		return tc.UserID
	}
	if id, err := strconv.ParseUint(strings.TrimSpace(tc.CallerID), 10, 64); err == nil && id > 0 {
		return uint(id)
	}
	return 0
}

// ResolveActingUserID 以服务端主体为权威解析本次调用的执行用户。
//
// fallback 仅允许传入**服务端自己查到的归属**（browser_tasks.user_id /
// egolite_flows.user_id），绝不可是模型参数。
//
// 规则：
//   - 可信主体存在：模型给不给 user_id 都不影响结果；给了且不等于主体 ⇒ 拒绝；
//   - 可信主体不存在、服务端归属存在：用归属；模型给了且不等于归属 ⇒ 拒绝；
//   - 两者都没有：模型给的 user_id 一律拒绝（"选身份"本身就是越权入口）；
//   - 都没有且模型也没给：返回 0，由调用方按工具语义决定 fail-closed。
func ResolveActingUserID(ctx context.Context, args map[string]any, fallback uint) (uint, error) {
	actor := ActorUserID(ctx)
	modelID := uint(0)
	if v, err := GetIntArg(args, "user_id"); err == nil && v > 0 {
		modelID = uint(v)
	}

	trusted := actor
	if trusted == 0 {
		trusted = fallback
	}

	if modelID > 0 {
		if trusted == 0 {
			return 0, fmt.Errorf("拒绝模型指定的 user_id=%d：本次调用没有服务端可信执行主体", modelID)
		}
		if modelID != trusted {
			return 0, fmt.Errorf("拒绝模型指定的 user_id=%d 与可信执行主体 user_id=%d 不一致", modelID, trusted)
		}
	}
	return trusted, nil
}

// requireActorUserID 对没有服务端归属可回落的工具（browser_session_*）取主体。
func requireActorUserID(ctx context.Context, args map[string]any, toolName string) (uint, error) {
	userID, err := ResolveActingUserID(ctx, args, 0)
	if err != nil {
		return 0, err
	}
	if userID == 0 {
		return 0, fmt.Errorf("%s 需要服务端可信执行主体（ToolContext.UserID/CallerID），模型参数不构成身份", toolName)
	}
	return userID, nil
}
