package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/errhttp"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/pagination"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type whatsappGroupAccounts interface {
	WithConfirmedAccount(model.WhatsappAccount) service.WhatsAppTextSender
	ListAccounts(context.Context) ([]*model.WhatsappAccount, error)
	GetAccount(context.Context, uuid.UUID) (*model.WhatsappAccount, error)
	LoginStatus(context.Context, uuid.UUID) (bool, error)
	SendTextMessage(context.Context, uuid.UUID, string, string) (string, error)
}

type whatsappGroupLeads interface {
	GetByIDs(context.Context, []string) ([]*model.Clue, error)
	GetClueAllList(context.Context, int64) ([]*model.Clue, int64, error)
	GetWhatsappClues(context.Context) ([]*model.Clue, int64, error)
}

type whatsappGroupQueue interface {
	AddBatch(context.Context, []model.QueuedMessage) (string, error)
	GetQueue(context.Context, string) []model.QueuedMessage
	UpdateStatus(context.Context, string, string, string)
	GetStatus(context.Context, string) model.QueueStatus
	ListStatuses(context.Context, int, int) ([]model.QueueStatus, int64, error)
}

type whatsappGroupTemplates interface {
	GetTemplate(context.Context, string) (*model.WhatsappMessageTemplate, error)
	GetTemplates(context.Context, string, *bool) ([]*model.WhatsappMessageTemplate, error)
	CreateTemplate(context.Context, *model.WhatsappMessageTemplate) (*model.WhatsappMessageTemplate, error)
	UpdateTemplate(context.Context, *model.WhatsappMessageTemplate) (*model.WhatsappMessageTemplate, error)
	DeleteTemplate(context.Context, string) error
}

type whatsappConfirmationKey struct {
	tenantID uint
	userID   uint
	id       uuid.UUID
}

type GroupMessagingController struct {
	whatsappService whatsappGroupAccounts
	clueSvc         whatsappGroupLeads
	messageQueue    whatsappGroupQueue
	templateService whatsappGroupTemplates
	queueRunning    atomic.Bool
	acceptedUntil   map[whatsappConfirmationKey]time.Time
}

func NewGroupMessagingController(
	whatsappSvc *service.WhatsappService,
	clueSvc *service.ClueService,
	messageQueue *service.MessageQueueService,
	templateService *service.WhatsAppTemplateService,
) *GroupMessagingController {
	return &GroupMessagingController{
		whatsappService: whatsappSvc,
		clueSvc:         clueSvc,
		messageQueue:    messageQueue,
		templateService: templateService,
	}
}

// @Summary 查询可核对的 WhatsApp 发送账号
// @Tags group-messaging
// @Router /api/whatsapp/group-messaging/senders [get]
func (gmc *GroupMessagingController) ListConfirmedSenders(c *gin.Context) {
	ctx := c.Request.Context()
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) || getUserIDFromContext(c) == 0 || c.GetString("role") != "admin" {
		response.Error(c, http.StatusForbidden, "权限不足")
		return
	}
	accounts, err := gmc.whatsappService.ListAccounts(ctx)
	if HandleDBError(c, err, "获取发送账号") {
		return
	}
	senders := make([]service.WhatsAppConfirmedSender, 0, len(accounts))
	for _, account := range accounts {
		if sender, available := service.WhatsAppSenderOption(tenantID, account); available {
			senders = append(senders, sender)
		}
	}
	response.Success(c, senders, "获取发送账号成功")
}

func uniqueWhatsAppFields(decoder *json.Decoder, depth int) bool {
	token, err := decoder.Token()
	if err != nil {
		return false
	}
	if _, ok := token.(string); ok {
		return true
	}
	if depth >= 3 || (token != json.Delim('{') && token != json.Delim('[')) {
		return false
	}
	seen := make(map[string]bool)
	for decoder.More() {
		if token == json.Delim('{') {
			field, err := decoder.Token()
			key, ok := field.(string)
			if err != nil || !ok || key != strings.ToLower(key) || seen[key] {
				return false
			}
			seen[key] = true
		}
		if !uniqueWhatsAppFields(decoder, depth+1) {
			return false
		}
	}
	_, err = decoder.Token()
	return err == nil
}

func decodeWhatsAppConfirmation(c *gin.Context, request *service.WhatsAppConfirmedRequest) bool {
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20))
	if err != nil || !uniqueWhatsAppFields(json.NewDecoder(bytes.NewReader(body)), 0) {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	return decoder.Decode(request) == nil && decoder.Decode(new(any)) == io.EOF && request.ValidTargets()
}

// @Summary 按已核对的账号和完整收件人名单受理即时群发
// @Tags group-messaging
// @Router /api/whatsapp/group-messaging/send-confirmed [post]
func (gmc *GroupMessagingController) SendConfirmed(c *gin.Context) {
	ctx := c.Request.Context()
	tenantID, ok := tenant.FromContext(ctx)
	userID := getUserIDFromContext(c)
	if !ok || tenant.IsSystemScope(ctx) || userID == 0 || c.GetString("role") != "admin" {
		response.Error(c, http.StatusForbidden, "权限不足")
		return
	}
	var request service.WhatsAppConfirmedRequest
	if !decodeWhatsAppConfirmation(c, &request) {
		response.Error(c, http.StatusBadRequest, "请核对发送账号、模板和完整收件人名单，仅支持立即发送")
		return
	}
	if request.TenantID != fmt.Sprint(tenantID) || request.UserID != fmt.Sprint(userID) {
		response.Error(c, http.StatusForbidden, "当前身份已变化，请重新核对")
		return
	}
	account, err := gmc.whatsappService.GetAccount(ctx, request.AccountID)
	if HandleDBError(c, err, "获取发送账号") {
		return
	}
	messageTemplate, err := gmc.templateService.GetTemplate(ctx, request.TemplateID)
	if gmc.replyTemplateError(c, err, "获取消息模板") {
		return
	}
	ids := make([]string, len(request.Recipients))
	for i, recipient := range request.Recipients {
		ids[i] = recipient.LeadID
	}
	clues, err := gmc.clueSvc.GetByIDs(ctx, ids)
	if HandleDBError(c, err, "获取线索") {
		return
	}
	messages, valid := request.PrepareMessages(tenantID, account, messageTemplate, clues)
	if !valid {
		response.Error(c, http.StatusConflict, "账号、模板或联系人已变化或不可用，请重新核对")
		return
	}
	if !gmc.queueRunning.CompareAndSwap(false, true) {
		response.Error(c, http.StatusConflict, "已有群发队列在处理中，请稍后再试")
		return
	}
	workerStarted := false
	defer func() {
		if !workerStarted {
			gmc.queueRunning.Store(false)
		}
	}()
	now := time.Now()
	key := whatsappConfirmationKey{tenantID: tenantID, userID: userID, id: request.ConfirmationID}
	if gmc.acceptedUntil[key].After(now) {
		response.Error(c, http.StatusConflict, "已受理过这次确认，请查看发送记录")
		return
	}
	for i := range messages {
		messages[i].ID = uuid.NewString()
		messages[i].CreatedAt = now
	}
	queueID, err := gmc.messageQueue.AddBatch(ctx, slices.Clone(messages))
	if err != nil || queueID == "" {
		response.Error(c, http.StatusInternalServerError, "添加到队列失败")
		return
	}
	if gmc.acceptedUntil == nil {
		gmc.acceptedUntil = make(map[whatsappConfirmationKey]time.Time)
	}
	maps.DeleteFunc(gmc.acceptedUntil, func(_ whatsappConfirmationKey, expiry time.Time) bool { return !expiry.After(now) })
	gmc.acceptedUntil[key] = now.Add(24 * time.Hour)
	sender := request.Sender()
	utils.SafeGo(tenant.BackgroundWithTenant(ctx), "whatsapp.confirmed", func(workerCtx context.Context) {
		defer gmc.queueRunning.Store(false)
		gmc.processConfirmedMessages(workerCtx, queueID, sender, messages)
	})
	workerStarted = true
	response.Accepted(c, gin.H{"queue_id": queueID, "count": len(messages)}, "消息已添加到发送队列")
}

func hasOriginalWhatsAppTargets(messages []model.QueuedMessage) bool {
	for _, message := range messages {
		if message.ID == "" || message.LeadID == "" || message.TemplateID == "" || message.CreatedAt.IsZero() || message.Status != "" {
			return false
		}
	}
	return len(messages) > 0
}

func (gmc *GroupMessagingController) processConfirmedMessages(ctx context.Context, queueID string, sender service.WhatsAppConfirmedSender, messages []model.QueuedMessage) {
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) || sender.ID == uuid.Nil || queueID == "" || !hasOriginalWhatsAppTargets(messages) {
		return
	}
	for _, message := range messages {
		if message.ScheduleAt != nil {
			return
		}
	}
	for i, message := range messages {
		if i > 0 {
			time.Sleep(time.Second)
		}
		account, err := gmc.whatsappService.GetAccount(ctx, sender.ID)
		outcome := "failed"
		if err == nil && account != nil {
			checkedAccount := *account
			if current, available := service.WhatsAppSenderOption(tenantID, &checkedAccount); available && current == sender {
				boundSender := gmc.whatsappService.WithConfirmedAccount(checkedAccount)
				outcome = service.WhatsAppSendOutcome(boundSender.SendTextMessage(ctx, sender.ID, formatWhatsAppJID(message.PhoneNumber), message.Content))
			}
		}
		gmc.messageQueue.UpdateStatus(ctx, queueID, message.ID, outcome)
	}
}

var whatsappCamelAliases = map[string]string{
	"templateId": "template_id",
	"accountId":  "account_id",
	"leadIds":    "lead_ids",
	"scheduleAt": "schedule_at",
	"isActive":   "is_active",
}

func normalizeWhatsappCamelKeys(body []byte) []byte {
	var raw map[string]json.RawMessage
	if len(body) == 0 || json.Unmarshal(body, &raw) != nil {
		return body
	}
	found := false
	for camel, snake := range whatsappCamelAliases {
		v, ok := raw[camel]
		if !ok {
			continue
		}
		found = true
		if _, exists := raw[snake]; !exists {
			raw[snake] = v
		}
		delete(raw, camel)
	}
	if !found {
		return body
	}
	out, err := json.Marshal(raw)
	if err != nil {
		return body
	}
	return out
}

func (gmc *GroupMessagingController) replyTemplateError(c *gin.Context, err error, operation string) bool {
	if errhttp.IsNotFoundError(err) {
		response.NotFound(c, "模板不存在")
		return true
	}
	return HandleDBError(c, err, operation)
}

func readWhatsappJSON(c *gin.Context) ([]byte, error) {
	body, err := c.GetRawData()
	if err != nil {
		return nil, err
	}
	return normalizeWhatsappCamelKeys(body), nil
}

// @Summary 获取线索库中的群体
// @Tags      group-messaging
// @Router    /api/whatsapp/lead-groups [get]
func (gmc *GroupMessagingController) GetLeadGroups(c *gin.Context) {
	page, limit, err := pagination.Parse(c)
	if err != nil {
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	clues, total, err := gmc.clueSvc.GetClueAllList(c.Request.Context(), 7)
	if err != nil {
		response.ErrorFromDB(c, err, "获取线索失败")
		return
	}

	startIndex := (page - 1) * limit
	if startIndex >= int(total) {
		startIndex = int(total)
	}
	endIndex := startIndex + limit
	if endIndex > int(total) {
		endIndex = int(total)
	}

	leads := make([]map[string]any, 0)
	for i := startIndex; i < endIndex && i < len(clues); i++ {
		clue := clues[i]
		leads = append(leads, map[string]any{
			"id":      clue.ID,
			"name":    clue.Name,
			"phone":   clue.Account,
			"email":   "",
			"company": clue.Address,
			"source":  "whatsapp",
			"score":   80,
			"status":  "new",
		})
	}

	response.Success(c, gin.H{
		"data":  leads,
		"total": int(total),
		"page":  page,
		"limit": limit,
	}, "获取线索成功")
}

// @Summary      消息已添加到发送队列
// @Tags      group-messaging
// @Router    /api/whatsapp/group-messaging/send [post]
func (gmc *GroupMessagingController) SelectGroupAndSendMessage(c *gin.Context) {
	var req struct {
		LeadIDs    []string          `json:"lead_ids" binding:"required"`
		TemplateID string            `json:"template_id" binding:"required"`
		ScheduleAt *time.Time        `json:"schedule_at"`
		Variables  map[string]string `json:"variables"`
	}

	body, err := readWhatsappJSON(c)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误：无法读取请求体")
		return
	}
	if err := json.Unmarshal(body, &req); err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误：请求体不是合法的 JSON 对象")
		return
	}
	if len(req.LeadIDs) == 0 || req.TemplateID == "" {
		response.Error(c, http.StatusBadRequest, "请求参数错误：lead_ids（线索 ID 列表）与 template_id（模板 ID）均为必填")
		return
	}
	if req.ScheduleAt != nil && req.ScheduleAt.After(time.Now()) {
		response.Error(c, http.StatusBadRequest,
			"暂不支持定时发送：服务端还没有按 schedule_at 投递的调度器/worker，请去掉 schedule_at 立即发送")
		return
	}

	template, err := gmc.templateService.GetTemplate(c.Request.Context(), req.TemplateID)
	if gmc.replyTemplateError(c, err, "获取消息模板") {
		return
	}

	if !template.IsActive {
		response.Error(c, http.StatusBadRequest, "模板未激活", "模板未激活")
		return
	}

	clues, err := gmc.clueSvc.GetByIDs(c.Request.Context(), req.LeadIDs)
	if err != nil {
		response.ErrorFromDB(c, err, "获取线索失败")
		return
	}
	byID := make(map[string]*model.Clue, len(clues))
	for _, clue := range clues {
		byID[clue.ID] = clue
	}

	leads := make([]map[string]any, 0, len(req.LeadIDs))
	skipped := make([]string, 0)
	for _, leadID := range req.LeadIDs {
		clue, ok := byID[leadID]
		if !ok {
			skipped = append(skipped, leadID)
			continue
		}
		phone := strings.TrimSpace(clue.Account)
		if phone == "" {
			skipped = append(skipped, leadID)
			continue
		}
		leads = append(leads, map[string]any{
			"id":      clue.ID,
			"name":    clue.Name,
			"phone":   phone,
			"email":   "",
			"company": clue.Address,
			"source":  "whatsapp",
		})
	}
	if len(leads) == 0 {
		response.Error(c, http.StatusBadRequest, "没有可发送的线索：所选线索不存在或缺少手机号（account）")
		return
	}

	var messages []model.QueuedMessage
	for _, lead := range leads {
		leadMap := map[string]any{
			"name":    lead["name"],
			"phone":   lead["phone"],
			"email":   lead["email"],
			"company": lead["company"],
			"source":  lead["source"],
		}
		personalizedContent := gmc.personalizeMessage(template.Content, leadMap, req.Variables)

		message := model.QueuedMessage{
			ID:          generateMessageID(),
			LeadID:      lead["id"].(string),
			PhoneNumber: lead["phone"].(string),
			Content:     personalizedContent,
			TemplateID:  template.ID,
			ScheduleAt:  req.ScheduleAt,
			CreatedAt:   time.Now(),
		}

		messages = append(messages, message)
	}

	queueID := gmc.enqueueLegacyMessages(c, messages)
	if queueID == "" {
		return
	}

	response.Success(c, gin.H{
		"queue_id": queueID,
		"count":    len(messages),
		"skipped":  len(skipped),
	}, "消息已添加到发送队列")
}

func (gmc *GroupMessagingController) personalizeMessage(templateContent string, lead map[string]any, globalVars map[string]string) string {
	data := map[string]any{
		"name":    lead["name"],
		"phone":   lead["phone"],
		"email":   lead["email"],
		"company": lead["company"],
		"source":  lead["source"],
	}

	for k, v := range globalVars {
		data[k] = v
	}

	tmpl, err := template.New("message").Parse(templateContent)
	if err != nil {
		return templateContent
	}

	var result strings.Builder
	if err := tmpl.Execute(&result, data); err != nil {
		return templateContent
	}

	return result.String()
}

func (gmc *GroupMessagingController) enqueueLegacyMessages(c *gin.Context, messages []model.QueuedMessage) string {
	if !hasOriginalWhatsAppTargets(messages) {
		response.Error(c, http.StatusBadRequest, "群发对象或模板无效")
		return ""
	}
	if !gmc.queueRunning.CompareAndSwap(false, true) {
		response.Error(c, http.StatusConflict, "已有群发队列在处理中，请稍后再试")
		return ""
	}
	ctx := c.Request.Context()
	queueID, err := gmc.messageQueue.AddBatch(ctx, messages)
	if err != nil || queueID == "" {
		gmc.queueRunning.Store(false)
		response.Error(c, http.StatusInternalServerError, "添加到队列失败")
		return ""
	}
	utils.SafeGo(tenant.BackgroundWithTenant(ctx), "whatsapp.group_messaging", func(workerCtx context.Context) {
		defer gmc.queueRunning.Store(false)
		gmc.processMessageQueue(workerCtx, queueID)
	})
	return queueID
}

func (gmc *GroupMessagingController) processMessageQueue(ctx context.Context, queueID string) {
	messages := gmc.messageQueue.GetQueue(ctx, queueID)
	if !hasOriginalWhatsAppTargets(messages) {
		return
	}

	for i, message := range messages {
		if i > 0 {
			time.Sleep(1 * time.Second)
		}

		gmc.messageQueue.UpdateStatus(ctx, queueID, message.ID, gmc.sendMessageToWhatsApp(ctx, message))
	}
}

func (gmc *GroupMessagingController) sendMessageToWhatsApp(ctx context.Context, message model.QueuedMessage) string {
	if gmc.whatsappService == nil {
		return "failed"
	}

	accounts, err := gmc.whatsappService.ListAccounts(ctx)
	if err != nil || len(accounts) == 0 {
		return "failed"
	}

	var account *model.WhatsappAccount
	for _, a := range accounts {
		if a != nil && (a.Status == model.WhatsappStatusOnline || a.Status == model.WhatsappStatusPending) {
			account = a
			break
		}
	}
	if account == nil {
		account = accounts[0]
	}

	if account == nil {
		return "failed"
	}
	if hasSession, err := gmc.whatsappService.LoginStatus(ctx, account.ID); err != nil || !hasSession {
		return "failed"
	}
	return service.WhatsAppSendOutcome(gmc.whatsappService.SendTextMessage(ctx, account.ID, formatWhatsAppJID(message.PhoneNumber), message.Content))
}

func formatWhatsAppJID(phone string) string {
	phone = strings.TrimSpace(phone)
	phone = strings.ReplaceAll(phone, "+", "")
	phone = strings.ReplaceAll(phone, " ", "")
	return fmt.Sprintf("%s@s.whatsapp.net", phone)
}

// @Summary 获取发送状态
// @Tags      group-messaging
// @Router    /api/whatsapp/group-messaging/status/{queue_id} [get]
func (gmc *GroupMessagingController) GetMessageStatus(c *gin.Context) {
	queueID := c.Param("queue_id")

	status := gmc.messageQueue.GetStatus(c.Request.Context(), queueID)

	response.Success(c, gin.H{
		"queue_id": queueID,
		"status":   status,
	}, "获取状态成功")
}

// @Summary 获取消息模板列表
// @Tags      group-messaging
// @Router    /api/whatsapp/templates [get]
func (gmc *GroupMessagingController) GetTemplates(c *gin.Context) {
	category := c.Query("category")
	isActiveStr := c.Query("is_active")

	var isActive *bool
	if isActiveStr != "" {
		active, err := strconv.ParseBool(isActiveStr)
		if err == nil {
			isActive = &active
		}
	}

	templates, err := gmc.templateService.GetTemplates(c.Request.Context(), category, isActive)
	if err != nil {
		response.ErrorFromDB(c, err, "获取模板失败")
		return
	}

	response.Success(c, gin.H{"data": templates}, "获取模板成功")
}

// @Summary 获取消息模板详情
// @Tags      group-messaging
// @Router    /api/whatsapp/templates/{id} [get]
func (gmc *GroupMessagingController) GetTemplateByID(c *gin.Context) {
	templateID := c.Param("id")
	if templateID == "" {
		response.Error(c, http.StatusBadRequest, "模板ID不能为空")
		return
	}

	template, err := gmc.templateService.GetTemplate(c.Request.Context(), templateID)
	if gmc.replyTemplateError(c, err, "获取消息模板") {
		return
	}

	response.Success(c, template, "获取模板成功")
}

// @Summary 创建消息模板
// @Tags      group-messaging
// @Router    /api/whatsapp/templates [post]
func (gmc *GroupMessagingController) CreateTemplate(c *gin.Context) {
	var req struct {
		model.WhatsappMessageTemplate
		IsActive *bool `json:"is_active"`
	}
	body, err := readWhatsappJSON(c)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误：无法读取请求体")
		return
	}
	if err := json.Unmarshal(body, &req); err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误：请求体不是合法的 JSON 对象")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		response.Error(c, http.StatusBadRequest, "请求参数错误：模板名称（name）不能为空")
		return
	}
	if strings.TrimSpace(req.Content) == "" {
		response.Error(c, http.StatusBadRequest, "请求参数错误：模板内容（content）不能为空")
		return
	}

	newTemplate := req.WhatsappMessageTemplate
	if req.IsActive != nil {
		newTemplate.IsActive = *req.IsActive
	} else {
		newTemplate.IsActive = true
	}

	template, err := gmc.templateService.CreateTemplate(c.Request.Context(), &newTemplate)
	if HandleDBError(c, err, "创建模板") {
		return
	}

	response.Success(c, template, "创建模板成功")
}

// @Summary 更新消息模板
// @Tags      group-messaging
// @Router    /api/whatsapp/templates/{id} [put]
func (gmc *GroupMessagingController) UpdateTemplate(c *gin.Context) {
	id := c.Param("id")
	rawBody, err := c.GetRawData()
	if err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误：无法读取请求体")
		return
	}
	body := normalizeWhatsappCamelKeys(rawBody)
	var req model.WhatsappMessageTemplate
	if err := json.Unmarshal(body, &req); err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误：请求体不是合法的 JSON 对象")
		return
	}

	existingTemplate, err := gmc.templateService.GetTemplate(c.Request.Context(), id)
	if gmc.replyTemplateError(c, err, "获取模板") {
		return
	}

	var rawKeys map[string]json.RawMessage
	_ = json.Unmarshal(body, &rawKeys)

	if _, ok := rawKeys["name"]; ok {
		existingTemplate.Name = req.Name
	}
	if _, ok := rawKeys["content"]; ok {
		existingTemplate.Content = req.Content
	}
	if _, ok := rawKeys["category"]; ok {
		existingTemplate.Category = req.Category
	}
	if _, ok := rawKeys["is_active"]; ok {
		existingTemplate.IsActive = req.IsActive
	}
	if _, ok := rawKeys["description"]; ok {
		existingTemplate.Description = req.Description
	}

	updated, err := gmc.templateService.UpdateTemplate(c.Request.Context(), existingTemplate)
	if HandleDBError(c, err, "更新模板") {
		return
	}

	response.Success(c, updated, "更新模板成功")
}

// @Summary 删除消息模板
// @Tags      group-messaging
// @Router    /api/whatsapp/templates/{id} [delete]
func (gmc *GroupMessagingController) DeleteTemplate(c *gin.Context) {
	id := c.Param("id")

	if gmc.replyTemplateError(c, gmc.templateService.DeleteTemplate(c.Request.Context(), id), "删除模板") {
		return
	}

	response.Success(c, nil, "删除模板成功")
}

// @Summary 获取发送记录
// @Tags      group-messaging
// @Router    /api/whatsapp/group-messaging/records [get]
func (gmc *GroupMessagingController) GetSendRecords(c *gin.Context) {
	page, limit, err := pagination.Parse(c)
	if err != nil {
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}

	pageStatuses, total, err := gmc.messageQueue.ListStatuses(c.Request.Context(), page, limit)
	if HandleDBError(c, err, "获取发送记录") {
		return
	}

	statuses := make([]map[string]any, 0, len(pageStatuses))
	for _, status := range pageStatuses {
		updatedAt := status.Updated
		if updatedAt.IsZero() {
			updatedAt = status.Created
		}
		statuses = append(statuses, map[string]any{
			"id":           status.QueueID,
			"queue_id":     status.QueueID,
			"templateName": "批量消息",
			"totalCount":   status.Total,
			"sentCount":    status.Sent,
			"failedCount":  status.Failed,
			"status":       status.Status,
			"createdAt":    status.Created.Format("2006-01-02 15:04:05"),
			"updatedAt":    updatedAt.Format("2006-01-02 15:04:05"),
		})
	}

	response.Success(c, gin.H{
		"data":  statuses,
		"total": total,
		"page":  page,
		"limit": limit,
	}, "获取发送记录成功")
}

// @Summary      批量发送任务已启动
// @Tags      group-messaging
// @Router    /api/whatsapp/bulk-send [post]
func (gmc *GroupMessagingController) BulkSend(c *gin.Context) {
	var req struct {
		TemplateID string `json:"template_id" binding:"required"`
		Audience   struct {
			Type      string `json:"type"`
			SegmentID string `json:"segment_id"`
		} `json:"audience"`
		RatePerMinute int               `json:"rate_per_minute"`
		Variables     map[string]string `json:"variables"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "参数错误", err.Error())
		return
	}

	template, err := gmc.templateService.GetTemplate(c.Request.Context(), req.TemplateID)
	if gmc.replyTemplateError(c, err, "获取消息模板") {
		return
	}
	if !template.IsActive {
		response.Error(c, http.StatusBadRequest, "模板未激活", "模板未激活")
		return
	}

	var leads []map[string]any
	switch req.Audience.Type {
	case "", "all":
		clues, _, err := gmc.clueSvc.GetWhatsappClues(c.Request.Context())
		if err != nil {
			response.ErrorFromDB(c, err, "获取线索失败")
			return
		}
		for _, clue := range clues {
			leads = append(leads, map[string]any{
				"id": clue.ID, "name": clue.Name, "phone": clue.Account,
				"email": "", "company": clue.Address, "source": "whatsapp",
			})
		}
	default:
		response.Error(c, http.StatusBadRequest,
			"暂不支持的目标群体类型："+req.Audience.Type+"（当前仅支持 all=全部 WhatsApp 线索）")
		return
	}
	if len(leads) == 0 {
		response.Error(c, http.StatusBadRequest, "目标群体为空，无可发送对象")
		return
	}

	messages := make([]model.QueuedMessage, 0, len(leads))
	for _, lead := range leads {
		content := gmc.personalizeMessage(template.Content, lead, req.Variables)
		messages = append(messages, model.QueuedMessage{
			ID:          generateMessageID(),
			LeadID:      lead["id"].(string),
			PhoneNumber: lead["phone"].(string),
			Content:     content,
			TemplateID:  template.ID,
			CreatedAt:   time.Now(),
		})
	}

	queueID := gmc.enqueueLegacyMessages(c, messages)
	if queueID == "" {
		return
	}

	response.Success(c, gin.H{
		"id":       queueID,
		"queue_id": queueID,
		"count":    len(messages),
	}, "批量发送任务已启动")
}

// @Summary 批量发送进度（BulkMatrix.vue 轮询依赖）
// @Tags      group-messaging
// @Router    /api/whatsapp/jobs/{id}/progress [get]
func (gmc *GroupMessagingController) GetJobProgress(c *gin.Context) {
	jobID := c.Param("id")
	status := gmc.messageQueue.GetStatus(c.Request.Context(), jobID)

	total := status.Total
	percentage := 0.0
	if total > 0 {
		percentage = float64(status.Sent+status.Failed) * 100 / float64(total)
	}
	progress := "running"
	uncertain := 0
	switch status.Status {
	case "completed":
		progress = "done"
	case "uncertain":
		progress = "uncertain"
		uncertain = max(0, total-status.Sent-status.Failed)
		percentage = 100
	}

	response.Success(c, gin.H{
		"id":         jobID,
		"status":     progress,
		"percentage": percentage,
		"stats": gin.H{
			"sent":      status.Sent,
			"uncertain": uncertain,
			"failed":    status.Failed,
			"total":     status.Total,
		},
		"recent": []any{},
	}, "获取进度成功")
}

func generateMessageID() string {
	return "msg_" + uuid.NewString()
}
