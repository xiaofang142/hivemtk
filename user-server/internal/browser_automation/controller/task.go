package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"hivemtk-user/internal/browser_automation/dto"
	bamodel "hivemtk-user/internal/browser_automation/model"
	baplat "hivemtk-user/internal/browser_automation/platform"
	basvc "hivemtk-user/internal/browser_automation/service"
	"hivemtk-user/internal/pkg/errhttp"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/response"

	"strings"

	"github.com/gin-gonic/gin"
)

// hostProber 交互式执行前的 Host 在线探针，生产实现是 *service.HostRegistry。
// 只挂在这一条 HTTP 路径上：cron 与自动重试要容忍「Host 暂时不在，会话排队等它」，
// 而在列表页点「执行」的人必须当场拿到「没 Host」的结论。
// 的 C 腿（真机 kill nm-host 后点执行）验证：改造前 /run 回的是 200 + session_id，
// RunTask 全异步，ErrHostOffline 只在执行期产生 → 8001 在请求面永远不出现，
// 前端「离线 → 引导弹窗」形同虚设，用户看到的是「已开始执行」再等一条红色会话失败。
type hostProber interface{ EnsureOnline(userID uint) error }

// TaskController 任务控制器
type TaskController struct {
	svc  *basvc.TaskService
	host hostProber
}

func NewTaskController(svc *basvc.TaskService, host hostProber) *TaskController {
	return &TaskController{svc: svc, host: host}
}

func taskUserID(ctx *gin.Context) uint { return ctx.GetUint("user_id") }

func parseID(ctx *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, "invalid id")
		return 0, false
	}
	return uint(id), true
}

// baErrToResponse 统一域内错误映射（任务/触发器共用一份）。
// 把它抽出来共享的成因：cron 那侧自己写了一遍出口，且写成了「一律 400 + 回显原文」——
// 于是 gorm 的 "record not found" 直接弹给用户、DB 连接失败被记成客户端参数错。
// 一条不变式两份实现，漏的那份就是用户看到的错。notFoundMsg 是 404 的主语（哪样东西找不到）。
func baErrToResponse(ctx *gin.Context, err error, notFoundMsg string) {
	switch {
	case errors.Is(err, basvc.ErrHostOffline):
		// 离线与忙都归 409，但前端必须是两条路——离线要去装扩展/Host，忙只要等。
		// 只给 HTTP 码时 response.Error 会把所有 409 折成 DUPLICATE_ENTRY_3003，
		// 于是「已有任务执行中」也弹安装引导（真机走 UI 实测踩过）。码域见 utils/error_code.go。
		response.Error(ctx, utils.ErrorCodeBrowserHostOffline, err.Error())
	case errors.Is(err, basvc.ErrUserBusy):
		response.Error(ctx, utils.ErrorCodeBrowserTaskBusy, err.Error())
	case errors.Is(err, basvc.ErrTaskRunning):
		response.Error(ctx, http.StatusConflict, err.Error())
	case errors.Is(err, basvc.ErrDependencyNotMet):
		response.Error(ctx, http.StatusConflict, err.Error())
	case errors.Is(err, basvc.ErrInvalidURL):
		response.Error(ctx, http.StatusBadRequest, err.Error())
	case errors.Is(err, basvc.ErrPrivateDestination):
		// 目的地策略（F-S058-02）：语法合法但落在本机/内网/链路本地/云元数据。
		// 文案只带主机与「该由运维怎么放行」，不回显完整目标。
		response.Error(ctx, http.StatusBadRequest, err.Error())
	case errhttp.IsNotFoundError(err):
		// 文本判定先于类型分支，但类型化 NotFoundError 自带更准确的主语
		// （任务/触发器），不能被域级兜底文案盖掉。
		var nf *basvc.NotFoundError
		if errors.As(err, &nf) {
			response.Error(ctx, http.StatusNotFound, nf.Error())
			return
		}
		response.Error(ctx, http.StatusNotFound, notFoundMsg)
	default:
		// 类型分流放在 default 里：这三类是「带动态文案的前置条件/结论」，没有可比对的哨兵值，
		// 只能按类型判。状态不满足=409（和忙/离线同一族：换个时机再来），入参不合法=400
		// （改请求再来），找不到=404（主语由 Msg 带）；三者都把真实文案原样带给前端，不再冒充 500。
		var sc *basvc.StateConflictError
		var ii *basvc.InvalidInputError
		var nf *basvc.NotFoundError
		switch {
		case errors.As(err, &sc):
			response.Error(ctx, utils.ErrorCodeBrowserStateConflict, sc.Error())
		case errors.As(err, &ii):
			response.Error(ctx, http.StatusBadRequest, ii.Error())
		case errors.As(err, &nf):
			response.Error(ctx, http.StatusNotFound, nf.Error())
		default:
			response.Error(ctx, http.StatusInternalServerError, err.Error())
		}
	}
}

// taskErrToResponse 任务域出口（404 的主语是任务）
func taskErrToResponse(ctx *gin.Context, err error) {
	baErrToResponse(ctx, err, "任务不存在")
}

// Create POST /browser-automation/tasks
func (c *TaskController) Create(ctx *gin.Context) {
	var req dto.CreateBrowserTaskReq
	if err := ctx.ShouldBindJSON(&req); err != nil {
		bindErrToResponse(ctx, err, &req)
		return
	}
	t := &bamodel.BrowserTask{}
	t.Name = req.Name
	t.Description = req.Description
	t.TaskType = req.TaskType
	t.Url = req.Url
	t.Platform = strings.TrimSpace(req.Platform) // 必填（B21：不再缺省 xiaohongshu），空值由 Service.Create/Update 拒绝
	t.BrainMode = req.BrainMode
	t.BrainGoal = req.BrainGoal
	t.CopyText = req.CopyText
	t.LoopCount = req.LoopCount
	t.DelayMs = req.DelayMs
	t.TimeoutSec = req.TimeoutSec
	t.DependsOnTaskID = req.DependsOnTaskID
	t.DependsOnMode = req.DependsOnMode
	t.RetryOnFail = req.RetryOnFail
	t.RetryDelaySec = req.RetryDelaySec
	t.MaxRetryTimes = req.MaxRetryTimes
	t.RequireConfirm = req.RequireConfirm
	t.ConfirmWaitSec = req.ConfirmWaitSec // 0=沿用默认 600s（列 default 与 service 兜底同口径）
	if req.Steps != nil {
		raw, err := json.Marshal(req.Steps)
		if err != nil {
			response.Error(ctx, http.StatusBadRequest, "步骤编排序列化失败")
			return
		}
		t.Steps = raw
	}
	if err := c.svc.Create(ctx.Request.Context(), taskUserID(ctx), t); err != nil {
		taskErrToResponse(ctx, err)
		return
	}
	response.Success(ctx, t, "ok")
}

// List GET /browser-automation/tasks
func (c *TaskController) List(ctx *gin.Context) {
	var req dto.ListTaskReq
	if err := ctx.ShouldBindQuery(&req); err != nil {
		bindErrToResponse(ctx, err, &req)
		return
	}
	list, total, err := c.svc.List(ctx.Request.Context(), taskUserID(ctx), req.Status, req.TaskType, req.Page, req.Limit)
	if err != nil {
		response.Error(ctx, http.StatusInternalServerError, "查询任务失败")
		return
	}
	response.SuccessWithList(ctx, list, total)
}

// Get GET /browser-automation/tasks/:id
func (c *TaskController) Get(ctx *gin.Context) {
	id, ok := parseID(ctx)
	if !ok {
		return
	}
	t, err := c.svc.Get(ctx.Request.Context(), id, taskUserID(ctx))
	if err != nil {
		taskErrToResponse(ctx, err)
		return
	}
	response.Success(ctx, t, "ok")
}

// Update PUT /browser-automation/tasks/:id
func (c *TaskController) Update(ctx *gin.Context) {
	id, ok := parseID(ctx)
	if !ok {
		return
	}
	var req dto.UpdateBrowserTaskReq
	if err := ctx.ShouldBindJSON(&req); err != nil {
		bindErrToResponse(ctx, err, &req)
		return
	}
	t, err := c.svc.Update(ctx.Request.Context(), id, taskUserID(ctx), func(t *bamodel.BrowserTask) error {
		if req.Name != "" {
			t.Name = req.Name
		}
		if req.Description != nil {
			t.Description = *req.Description
		}
		if req.TaskType != "" {
			t.TaskType = req.TaskType
		}
		if req.Url != "" {
			t.Url = req.Url
		}
		if req.Platform != nil && strings.TrimSpace(*req.Platform) != "" {
			if _, err := baplat.Get(strings.TrimSpace(*req.Platform)); err != nil {
				return err
			}
			t.Platform = strings.TrimSpace(*req.Platform)
		}
		if req.BrainMode != nil {
			t.BrainMode = *req.BrainMode
		}
		if req.BrainGoal != nil {
			t.BrainGoal = *req.BrainGoal
		}
		if req.CopyText != nil {
			t.CopyText = *req.CopyText
		}
		if req.Steps != nil {
			raw, err := json.Marshal(req.Steps)
			if err != nil {
				return errors.New("步骤编排序列化失败")
			}
			t.Steps = raw
		}
		if req.LoopCount != nil {
			t.LoopCount = *req.LoopCount
		}
		if req.DelayMs != nil {
			t.DelayMs = *req.DelayMs
		}
		if req.TimeoutSec != nil {
			t.TimeoutSec = *req.TimeoutSec
		}
		if req.RequireConfirm != nil { // D7
			t.RequireConfirm = *req.RequireConfirm
		}
		if req.ConfirmWaitSec != nil { // 指针语义，nil=不改确认等待预算
			t.ConfirmWaitSec = *req.ConfirmWaitSec
		}
		// 重试三件套。缺字段时 gin 对未知 JSON 键默认宽容，于是编辑页那条
		// 「保存成功」toast 之后库里一个字节都没变——承诺了开关却没给落点，比报错更坏。
		if req.RetryOnFail != nil {
			t.RetryOnFail = *req.RetryOnFail
		}
		if req.RetryDelaySec != nil {
			t.RetryDelaySec = *req.RetryDelaySec
		}
		if req.MaxRetryTimes != nil {
			t.MaxRetryTimes = *req.MaxRetryTimes
		}
		return nil
	})
	if err != nil {
		taskErrToResponse(ctx, err)
		return
	}
	response.Success(ctx, t, "ok")
}

// Delete DELETE /browser-automation/tasks/:id
func (c *TaskController) Delete(ctx *gin.Context) {
	id, ok := parseID(ctx)
	if !ok {
		return
	}
	if err := c.svc.Delete(ctx.Request.Context(), id, taskUserID(ctx)); err != nil {
		taskErrToResponse(ctx, err)
		return
	}
	response.Success(ctx, nil, "已删除")
}

// Publish POST /browser-automation/tasks/:id/publish
func (c *TaskController) Publish(ctx *gin.Context) {
	id, ok := parseID(ctx)
	if !ok {
		return
	}
	if err := c.svc.Publish(ctx.Request.Context(), id, taskUserID(ctx)); err != nil {
		taskErrToResponse(ctx, err)
		return
	}
	response.Success(ctx, nil, "已发布")
}

// Run POST /browser-automation/tasks/:id/run（异步：立即返回 session_id）
func (c *TaskController) Run(ctx *gin.Context) {
	id, ok := parseID(ctx)
	if !ok {
		return
	}
	// 交互路径的先验门：Host 不在就当场 409 BROWSER_HOST_OFFLINE_8001，不建会话。
	if err := c.host.EnsureOnline(taskUserID(ctx)); err != nil {
		taskErrToResponse(ctx, err)
		return
	}
	session, err := c.svc.RunTask(ctx.Request.Context(), id, taskUserID(ctx), 0)
	if err != nil {
		taskErrToResponse(ctx, err)
		return
	}
	response.Success(ctx, gin.H{"session_id": session.ID, "status": session.Status}, "已开始执行")
}

// Pause POST /browser-automation/tasks/:id/pause
func (c *TaskController) Pause(ctx *gin.Context) {
	id, ok := parseID(ctx)
	if !ok {
		return
	}
	if err := c.svc.Pause(ctx.Request.Context(), id, taskUserID(ctx)); err != nil {
		taskErrToResponse(ctx, err)
		return
	}
	response.Success(ctx, nil, "已暂停")
}

// Resume POST /browser-automation/tasks/:id/resume
func (c *TaskController) Resume(ctx *gin.Context) {
	id, ok := parseID(ctx)
	if !ok {
		return
	}
	session, err := c.svc.Resume(ctx.Request.Context(), id, taskUserID(ctx))
	if err != nil {
		taskErrToResponse(ctx, err)
		return
	}
	response.Success(ctx, gin.H{"session_id": session.ID, "status": session.Status}, "已恢复执行")
}

// Archive POST /browser-automation/tasks/:id/archive
func (c *TaskController) Archive(ctx *gin.Context) {
	id, ok := parseID(ctx)
	if !ok {
		return
	}
	if err := c.svc.Archive(ctx.Request.Context(), id, taskUserID(ctx)); err != nil {
		taskErrToResponse(ctx, err)
		return
	}
	response.Success(ctx, nil, "已归档")
}

// SetDependency PUT /browser-automation/tasks/:id/dependency（workflow 依赖，DFS 检环）
func (c *TaskController) SetDependency(ctx *gin.Context) {
	id, ok := parseID(ctx)
	if !ok {
		return
	}
	var req struct {
		DependsOnTaskID *uint  `json:"depends_on_task_id"`
		DependsOnMode   string `json:"depends_on_mode" binding:"omitempty,oneof=all_done any_success"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		bindErrToResponse(ctx, err, &req)
		return
	}
	if err := c.svc.SetDependency(ctx.Request.Context(), id, taskUserID(ctx), req.DependsOnTaskID, req.DependsOnMode); err != nil {
		taskErrToResponse(ctx, err)
		return
	}
	response.Success(ctx, nil, "依赖已更新")
}

// RecoverProfile POST /browser-automation/admin/profile/recover（管理端人工恢复，主 Profile 熔断清标记）
// Chunk2：封号熔断的人工出口。平台名必填；行不存在时仓储层幂等（Update 零行不报错）。
func (c *TaskController) RecoverProfile(ctx *gin.Context) {
	var req struct {
		Platform string `json:"platform" binding:"required"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		bindErrToResponse(ctx, err, &req)
		return
	}
	if err := c.svc.RecoverProfile(ctx.Request.Context(), req.Platform); err != nil {
		taskErrToResponse(ctx, err)
		return
	}
	response.Success(ctx, gin.H{"platform": req.Platform}, "熔断标记已清除")
}

// ListReceipts GET /browser-automation/tasks/:id/receipts
// Chunk5：触达回执（验收交付物 = 截图 + 帖子链接 + 文案快照）。
// 挂在任务而不是会话上：验收问的是「这批触达发出去了什么」，而跨 session 的 cron 活动
// 恰好没有单个会话视角。归属校验在 service 层（先过任务再查回执）。
func (c *TaskController) ListReceipts(ctx *gin.Context) {
	id, ok := parseID(ctx)
	if !ok {
		return
	}
	list, err := c.svc.ListOutreachReceipts(ctx.Request.Context(), id, taskUserID(ctx))
	if err != nil {
		taskErrToResponse(ctx, err)
		return
	}
	response.SuccessWithList(ctx, list, int64(len(list)))
}
