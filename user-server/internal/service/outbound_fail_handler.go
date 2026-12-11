package service

// outboundFailHandler 返回一个永不为 nil 的失败回调。
//
// OutboundRequest 有 Fail 与 FailUntracked 两个入口：前者带会话轨迹，后者只记日志。
// 调用方可能只填其中一个（例如无轨迹的直连发送），历史实现直接传 req.Fail 会在
// 失败分支解引用 nil 函数并 panic，把可记账的发送失败变成进程崩溃。
func outboundFailHandler(req *OutboundRequest) func(error) {
	if req == nil {
		return func(error) {}
	}
	switch {
	case req.Fail != nil:
		return req.Fail
	case req.FailUntracked != nil:
		return req.FailUntracked
	default:
		return func(error) {}
	}
}
