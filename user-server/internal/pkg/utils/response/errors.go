package response

// 错误消息常量
// 用于统一 API 响应中的错误消息文本
const (
	ErrSuccess          = "操作成功"
	ErrInvalidParams    = "无效的请求参数"
	ErrInvalidIDFormat  = "无效的 ID 格式"
	ErrIDMismatch       = "ID 不一致"
	ErrResourceNotFound = "资源不存在"

	ErrCreateFailed  = "创建失败"
	ErrCreateSuccess = "创建成功"

	ErrUpdateFailed  = "更新失败"
	ErrUpdateSuccess = "更新成功"

	ErrDeleteFailed  = "删除失败"
	ErrDeleteSuccess = "删除成功"

	ErrGetFailed     = "获取失败"
	ErrGetSuccess    = "获取成功"
	ErrGetListFailed = "获取列表失败"

	ErrUnauthorized     = "未授权访问"
	ErrPermissionDenied = "权限不足"

	ErrBusinessError                 = "业务处理失败"
	ErrInferenceFailed               = "推理执行失败，请根据阶段诊断重试"
	ErrInferenceRejected             = "推理结果未通过复核，未发布回复"
	ErrInferenceExecutionUnavailable = "推理执行端口未配置，本次未执行"
	ErrInferenceExecutionForbidden   = "执行模式未由服务端策略开启，本次未执行"
	ErrInferenceExecutionModeInvalid = "不支持的推理执行模式"
	MsgInferenceApprovalPending      = "执行等待审批，本次未调用工具或发布回复"
	MsgInferenceDeliveryPending      = "交付意向已持久受理，外部确认尚未完成"
	ErrInferenceDeliveryKey          = "交付幂等键格式不正确"
	ErrInferenceDeliveryUnavailable  = "交付账本暂不可用，请稍后查询或重试"
	ErrInferenceDeliveryTenant       = "交付查询或重试缺少有效租户身份"
	ErrInferenceDeliveryNotFound     = "未找到当前租户的交付记录"
	ErrInferenceDeliveryConflict     = "交付意向与原始记录冲突"
	ErrInferenceDeliveryRejected     = "交付已被明确拒绝，未确认送达"
)

// 卡片管理相关错误消息

// 短链管理相关错误消息

// 用户管理相关错误消息

// 系统配置相关错误消息
const (
	ErrSystemAlreadyInitialized = "系统已初始化，禁止重复创建超管"
)
