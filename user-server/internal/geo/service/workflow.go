package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/geo/dto"

	"hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/geo/repository"
	"hivemtk-user/internal/pkg/utils/logger"
)

// 单次工作流执行的资源上限（S046-03）：jump 回跳与 LLM 步骤都会放大外部付费
// 调用，必须由引擎兜底，不能依赖工作流作者写对跳转。
const (
	// maxWorkflowIterations 单次执行最多迭代步数（含 jump 回跳轮次）。
	maxWorkflowIterations = 100
	// maxWorkflowLLMCalls 单次执行最多 LLM 调用次数（所有内置执行器合并计数）。
	maxWorkflowLLMCalls = 20
)

// workflowLLMBudget 单次执行的 LLM 调用预算，经 ctx 传给内置执行器。
type workflowLLMBudget struct {
	mu    sync.Mutex
	spent int
}

type workflowLLMBudgetKey struct{}

// takeWorkflowLLMCredit 从本次执行预算中扣减 n 次 LLM 调用。
// ctx 无预算（直接调用执行器的测试/离线路径）时不限制。
func takeWorkflowLLMCredit(ctx context.Context, n int) bool {
	b, _ := ctx.Value(workflowLLMBudgetKey{}).(*workflowLLMBudget)
	if b == nil {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.spent+n > maxWorkflowLLMCalls {
		return false
	}
	b.spent += n
	return true
}

// StepExecutor 工作流步骤执行器类型
type StepExecutor func(ctx context.Context, step map[string]interface{}) (string, error)

// ProgressCallback 进度回调
type ProgressCallback func(workflowID string, stepName string, status string, progress int, message string)

// WorkflowService GEO 工作流自动化服务
type WorkflowService struct {
	wfRepo     repository.GeoWorkflowRepository
	execRepo   repository.GeoWorkflowExecutionRepository
	tplRepo    repository.GeoWorkflowTemplateRepository
	llm        *LLMAdapter
	executors  map[string]StepExecutor
	onProgress ProgressCallback
}

// NewWorkflowService 创建工作流服务
func NewWorkflowService(
	wfRepo repository.GeoWorkflowRepository,
	execRepo repository.GeoWorkflowExecutionRepository,
	tplRepo repository.GeoWorkflowTemplateRepository,
	chainRepo repository.GeoQueryChainRepository,
	taskRepo repository.GeoContentTaskRepository,
	adapter *LLMAdapter,
) *WorkflowService {
	s := &WorkflowService{
		wfRepo:    wfRepo,
		execRepo:  execRepo,
		tplRepo:   tplRepo,
		llm:       adapter,
		executors: make(map[string]StepExecutor),
	}
	s.registerBuiltinExecutors()

	deps := DecisionChainDeps{
		Probe:     NewDefaultSearchProbe(),
		ChainRepo: chainRepo,
		TaskRepo:  taskRepo,
	}
	s.RegisterDecisionChainExecutors(deps)
	return s
}

// RegisterExecutor 注册自定义步骤执行器
func (s *WorkflowService) RegisterExecutor(stepType string, exec StepExecutor) {
	s.executors[stepType] = exec
}

// OnProgressCallback 设置进度回调
func (s *WorkflowService) OnProgressCallback(cb ProgressCallback) {
	s.onProgress = cb
}

func (s *WorkflowService) setSteps(wf *model.GeoWorkflow, steps []dto.WorkflowStep) error {
	b, err := json.Marshal(steps)
	if err != nil {
		return err
	}
	wf.Steps = string(b)
	return nil
}

func (s *WorkflowService) toWorkflowResponse(wf *model.GeoWorkflow) (*dto.WorkflowResponse, error) {
	steps, err := wf.GetSteps()
	if err != nil {
		return nil, err
	}
	conditions, err := wf.GetConditions()
	if err != nil {
		return nil, err
	}
	resp := &dto.WorkflowResponse{
		ID:         wf.ID,
		Name:       wf.Name,
		Schedule:   wf.Schedule,
		Enabled:    wf.Enabled,
		Conditions: conditions,
		CreatedAt:  wf.CreatedAt,
		UpdatedAt:  wf.UpdatedAt,
	}

	stepDTOs := make([]dto.WorkflowStep, 0, len(steps))
	for _, st := range steps {
		b, _ := json.Marshal(st)
		var ws dto.WorkflowStep
		_ = json.Unmarshal(b, &ws)
		stepDTOs = append(stepDTOs, ws)
	}
	resp.Steps = stepDTOs
	return resp, nil
}

// Create 创建工作流
func (s *WorkflowService) Create(ctx context.Context, req *dto.SaveWorkflowRequest) (*dto.WorkflowResponse, error) {
	wf := &model.GeoWorkflow{
		Name:     req.Name,
		Schedule: req.Schedule,
		Enabled:  req.Enabled,
	}
	if err := s.setSteps(wf, req.Steps); err != nil {
		return nil, err
	}
	if err := wf.SetConditions(req.Conditions); err != nil {
		return nil, err
	}
	if err := s.wfRepo.Create(ctx, wf); err != nil {
		return nil, err
	}
	return s.toWorkflowResponse(wf)
}

// Update 更新工作流
func (s *WorkflowService) Update(ctx context.Context, id string, req *dto.SaveWorkflowRequest) (*dto.WorkflowResponse, error) {
	wf, err := s.wfRepo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("工作流不存在: %w", err)
	}
	wf.Name = req.Name
	wf.Schedule = req.Schedule
	wf.Enabled = req.Enabled
	if err := s.setSteps(wf, req.Steps); err != nil {
		return nil, err
	}
	if err := wf.SetConditions(req.Conditions); err != nil {
		return nil, err
	}
	if err := s.wfRepo.Update(ctx, wf); err != nil {
		return nil, err
	}
	// 回写本次更新时间：仓层用 map 直接写 updated_at（绕过 GORM 的 autoUpdateTime），
	// 内存里的 wf 拿不到新值 —— 不回填的话 PUT 响应会回显更新前的旧时间戳，
	// 与随后 GET 的结果不一致（前端拿响应里的 updated_at 做乐观更新会显示陈旧时间）。
	// 与 SiteConfigService.Update / SchemaTemplateService.Update 同一口径。
	wf.UpdatedAt = time.Now()
	return s.toWorkflowResponse(wf)
}

// Delete 删除工作流
func (s *WorkflowService) Delete(ctx context.Context, id string) error {
	return s.wfRepo.Delete(ctx, id)
}

// Get 获取工作流
func (s *WorkflowService) Get(ctx context.Context, id string) (*dto.WorkflowResponse, error) {
	wf, err := s.wfRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.toWorkflowResponse(wf)
}

// List 工作流列表
func (s *WorkflowService) List(ctx context.Context) ([]*dto.WorkflowResponse, error) {
	wfs, err := s.wfRepo.GetList(ctx)
	if err != nil {
		return nil, err
	}
	res := make([]*dto.WorkflowResponse, 0, len(wfs))
	for _, wf := range wfs {
		resp, err := s.toWorkflowResponse(wf)
		if err != nil {
			// 步骤 JSON 损坏时跳过该行，但必须留痕：静默丢弃会让列表"少一条"无从追查。
			logger.Warnf("[GEO 工作流] 列表解码失败 id=%s: %v", wf.ID, err)
			continue
		}
		res = append(res, resp)
	}
	return res, nil
}

// ListExecutions 获取执行记录（附 workflow 名称，执行监控页第一列要用）。
func (s *WorkflowService) ListExecutions(ctx context.Context, workflowID string) ([]*model.GeoWorkflowExecution, error) {
	execs, err := s.execRepo.GetByWorkflowID(ctx, workflowID)
	if err != nil {
		return nil, err
	}
	if wf, werr := s.wfRepo.GetByID(ctx, workflowID); werr == nil && wf != nil {
		for _, e := range execs {
			e.WorkflowName = wf.Name
		}
	}
	return execs, nil
}

// CreateTemplate 创建模板
func (s *WorkflowService) CreateTemplate(ctx context.Context, req *dto.SaveWorkflowTemplateRequest) (*dto.WorkflowTemplateResponse, error) {
	tpl := &model.GeoWorkflowTemplate{
		Name:        req.Name,
		Description: req.Description,
	}
	steps, _ := json.Marshal(req.Steps)
	tpl.Steps = string(steps)
	if err := s.tplRepo.Create(ctx, tpl); err != nil {
		return nil, err
	}
	return s.toTemplateResponse(tpl)
}

// ListTemplates 模板列表
func (s *WorkflowService) ListTemplates(ctx context.Context) ([]*dto.WorkflowTemplateResponse, error) {
	tpls, err := s.tplRepo.GetList(ctx)
	if err != nil {
		return nil, err
	}
	res := make([]*dto.WorkflowTemplateResponse, 0, len(tpls))
	for _, tpl := range tpls {
		resp, err := s.toTemplateResponse(tpl)
		if err != nil {
			logger.Warnf("[GEO 工作流] 模板解码失败 id=%s: %v", tpl.ID, err)
			continue
		}
		res = append(res, resp)
	}
	return res, nil
}

func (s *WorkflowService) toTemplateResponse(tpl *model.GeoWorkflowTemplate) (*dto.WorkflowTemplateResponse, error) {
	steps, err := tpl.GetSteps()
	if err != nil {
		return nil, err
	}
	stepDTOs := make([]dto.WorkflowStep, 0, len(steps))
	for _, st := range steps {
		b, _ := json.Marshal(st)
		var ws dto.WorkflowStep
		_ = json.Unmarshal(b, &ws)
		stepDTOs = append(stepDTOs, ws)
	}
	return &dto.WorkflowTemplateResponse{
		ID:          tpl.ID,
		Name:        tpl.Name,
		Description: tpl.Description,
		Steps:       stepDTOs,
		CreatedAt:   tpl.CreatedAt,
		UpdatedAt:   tpl.UpdatedAt,
	}, nil
}

// Run 执行工作流（核心引擎：条件判断 + 步骤执行 + jump 跳转）
func (s *WorkflowService) Run(ctx context.Context, id string) (*dto.RunWorkflowResponse, error) {
	wf, err := s.wfRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	steps, err := wf.GetSteps()
	if err != nil {
		return nil, err
	}

	exec := &model.GeoWorkflowExecution{
		WorkflowID: id,
		Status:     "running",
		StartedAt:  time.Now(),
	}
	if err := s.execRepo.Create(ctx, exec); err != nil {
		return nil, err
	}

	// 单次执行的 LLM 预算：内置执行器经 ctx 读取；耗尽即失败，
	// 防止 jump 循环把 3000-token 步骤放大成上千次付费调用。
	ctx = context.WithValue(ctx, workflowLLMBudgetKey{}, &workflowLLMBudget{})

	defer func() {
		if exec.Status == "running" {
			completedAt := time.Now()
			exec.CompletedAt = &completedAt
			exec.Status = "failed"
			if exec.Error == "" {
				exec.Error = "工作流执行异常中断"
			}
		}
		// 终态必须落库：请求方断开时 ctx 会取消，若沿用原 ctx，这里写失败后
		// 执行记录会永远停在 running。WithoutCancel 保留租户等取值、只摘掉取消信号。
		if err := s.execRepo.Update(context.WithoutCancel(ctx), exec); err != nil {
			logger.Errorf("工作流执行记录落库失败 exec_id=%s: %v", exec.ID, err)
		}
	}()

	results := make([]dto.StepResult, 0, len(steps))
	stepResults := map[string]*dto.StepResult{}
	totalSteps := len(steps)
	if totalSteps == 0 {
		totalSteps = 1
	}

	emitProgress := func(stepName, status string, progress int, message string) {
		exec.CurrentStep = stepName
		if progress > exec.Progress {
			exec.Progress = progress
		}
		// 每步落一次进度：执行监控页轮询时能看到当前步骤，而不是只有终态。
		// 失败不影响执行本身（进度是观测数据，不是业务状态）。
		if err := s.execRepo.Update(context.WithoutCancel(ctx), exec); err != nil {
			logger.Warnf("[GEO 工作流] 进度落库失败 exec_id=%s: %v", exec.ID, err)
		}
		if s.onProgress != nil {
			s.onProgress(id, stepName, status, progress, message)
		}
	}

	evalCondition := func(expr string, sr map[string]*dto.StepResult) bool {
		if expr == "" {
			return true
		}
		for _, op := range []string{"==", ">=", "<=", ">", "<"} {
			parts := strings.SplitN(expr, op, 2)
			if len(parts) == 2 {
				lhs := strings.TrimSpace(parts[0])
				rhs := strings.TrimSpace(parts[1])
				if r, ok := sr[lhs]; ok {
					if op == "==" {
						return r.Result == rhs || r.Status == rhs
					}
					val, err1 := strconv.ParseFloat(strings.TrimSpace(r.Result), 64)
					th, err2 := strconv.ParseFloat(rhs, 64)
					if err1 == nil && err2 == nil {
						switch op {
						case ">=":
							return val >= th
						case "<=":
							return val <= th
						case ">":
							return val > th
						case "<":
							return val < th
						}
					}
				}
				return false
			}
		}
		if r, ok := sr[expr]; ok && r.Status == "success" {
			return true
		}
		return false
	}

	jumpMap := map[string]int{}
	for i, step := range steps {
		if name, ok := step["name"].(string); ok && name != "" {
			jumpMap[name] = i
		}
	}

	var anyErr error
	idx := 0

	iterations := 0
	for idx < len(steps) {
		// 请求方断开（客户端超时/取消）后不再进入下一步：jump 循环必须可被取消。
		// 终态落库仍走 WithoutCancel（见 defer），执行记录不会停在 running。
		if cerr := ctx.Err(); cerr != nil {
			anyErr = fmt.Errorf("工作流执行已取消: %w", cerr)
			break
		}
		iterations++
		if iterations > maxWorkflowIterations {
			anyErr = fmt.Errorf("工作流执行超过最大迭代次数 %d（检查 jump_to 是否构成死循环）", maxWorkflowIterations)
			break
		}
		step := steps[idx]
		stepName := stepString(step, "name")
		stepType, _ := step["type"].(string)

		conditionKey, _ := step["condition"].(string)
		if conditionKey != "" && !evalCondition(conditionKey, stepResults) {
			idx++
			continue
		}

		sr := &dto.StepResult{
			StepName:  stepName,
			StepType:  stepType,
			Status:    "running",
			StartedAt: time.Now(),
		}
		stepResults[stepName] = sr

		progress := int(float64(idx+1) / float64(totalSteps) * 100)
		emitProgress(stepName, "running", progress, "执行步骤: "+stepName)

		executor, ok := s.executors[stepType]
		if !ok {
			sr.Status = "failed"
			sr.Error = "no executor for step type: " + stepType
			emitProgress(stepName, "failed", progress, sr.Error)
			results = append(results, *sr)
			anyErr = fmt.Errorf("step %s: %s", stepName, sr.Error)
			break
		}

		stepWithResults := make(map[string]interface{}, len(step)+2)
		for k, v := range step {
			stepWithResults[k] = v
		}

		if params, ok := step["params"].(map[string]interface{}); ok {
			for k, v := range params {
				if _, exists := stepWithResults[k]; !exists {
					stepWithResults[k] = v
				}
			}
		}
		// FA-31：上游结果契约冻结为 map[string]*dto.StepResult（带步骤名/类型/状态/结果），
		// 与真实注册的决策执行器（decision_executors.go upstreamJSON）同一类型——
		// 此前这里压平成 map[string]string，执行器按 StepType 查上游必然查不到。
		// 传前做一层 map 结构浅拷贝：执行器改写键集不影响引擎自己的结果表。
		prevResults := make(map[string]*dto.StepResult, len(stepResults))
		for name, r := range stepResults {
			prevResults[name] = r
		}
		stepWithResults["_step_results"] = prevResults

		// 取消信号透传给执行器：请求方断开后当前 LLM/探针调用也随之终止；
		// 进度与终态落库另有 WithoutCancel（见 emitProgress / defer），不受影响。
		result, err := executor(ctx, stepWithResults)
		now := time.Now()
		sr.CompletedAt = &now
		if err != nil {
			sr.Status = "failed"
			sr.Error = err.Error()
			emitProgress(stepName, "failed", progress, err.Error())
			results = append(results, *sr)
			anyErr = fmt.Errorf("step %s: %w", stepName, err)
			break
		}
		sr.Status = "success"
		sr.Result = result
		emitProgress(stepName, "success", progress, "步骤 "+stepName+" 完成")
		results = append(results, *sr)

		if jumpTarget, ok := step["jump_to"].(string); ok && jumpTarget != "" {
			if targetIdx, exists := jumpMap[jumpTarget]; exists {
				idx = targetIdx
				continue
			}
		}
		idx++
	}

	completedAt := time.Now()
	exec.CompletedAt = &completedAt
	if anyErr != nil {
		exec.Status = "failed"
		exec.Error = anyErr.Error()
	} else {
		exec.Status = "success"
		exec.Progress = 100
	}
	b, _ := json.Marshal(results)
	exec.Result = string(b)

	resp := &dto.RunWorkflowResponse{
		ID:          exec.ID,
		WorkflowID:  id,
		Status:      exec.Status,
		Result:      results,
		Error:       exec.Error,
		StartedAt:   exec.StartedAt,
		CompletedAt: exec.CompletedAt,
	}
	return resp, anyErr
}

// workflowBrandMentioned 解析 LLM 的“提及/未提及”回答：先判否定词，
// 避免“未被提及”因为包含“提及”而被算成正向。
func workflowBrandMentioned(answer, brand string) bool {
	lower := strings.ToLower(answer)
	for _, neg := range []string{"未提及", "未被提及", "没有提及", "没有提到", "未出现", "not mentioned", "no mention"} {
		if strings.Contains(lower, neg) {
			return false
		}
	}
	if brand != "" && strings.Contains(lower, strings.ToLower(brand)) {
		return true
	}
	return strings.Contains(lower, "提及")
}

// generate 内置执行器的 LLM 入口：先扣本次执行预算，再调用真实适配器。
// 预算耗尽返回显式错误，工作流以 failed 终止而不是继续烧钱。
func (s *WorkflowService) generate(ctx context.Context, systemPrompt, prompt string, temperature float64, maxTokens int) (*LLMResult, error) {
	if !takeWorkflowLLMCredit(ctx, 1) {
		return nil, fmt.Errorf("工作流单次执行的 LLM 调用次数超过上限 %d（检查 jump_to 是否构成循环）", maxWorkflowLLMCalls)
	}
	return s.llm.Generate(ctx, systemPrompt, prompt, temperature, maxTokens)
}

func (s *WorkflowService) registerBuiltinExecutors() {
	gen := s.llm

	s.executors["content_generate"] = func(ctx context.Context, step map[string]interface{}) (string, error) {
		topic, _ := step["topic"].(string)
		brand, _ := step["brand"].(string)
		advantages, _ := step["advantages"].(string)
		keyword, _ := step["keyword"].(string)
		platform, _ := step["platform"].(string)
		if topic == "" {
			topic = "general"
		}
		if brand == "" {
			brand = "our brand"
		}
		prompt := fmt.Sprintf("请撰写一篇关于\"%s\"的高质量文章，要求：\n1. 品牌自然融入：%s\n2. 核心优势：%s\n3. 目标平台：%s\n4. 关键词：%s\n5. 字数800-1200字，结构清晰，包含标题、正文、结语\n6. 使用专业但亲切的语调", topic, brand, advantages, platform, keyword)

		prompt = EnhancePromptWithIntent(ctx, prompt, keyword)
		if gen == nil {
			return "", fmt.Errorf("content_generate 需要 LLM：当前未配置 LLM 提供商")
		}
		resp, err := s.generate(ctx, "", prompt, 0.7, 3000)
		if err != nil {
			return "", fmt.Errorf("content_generate LLM 调用失败: %w", err)
		}
		return resp.Content, nil
	}

	s.executors["content_score"] = func(ctx context.Context, step map[string]interface{}) (string, error) {
		content := extractStepContent(step)
		brand, _ := step["brand"].(string)
		minScore := 70.0
		if v, ok := step["min_score"].(float64); ok && v > 0 {
			minScore = v
		}
		if gen == nil {
			return "", fmt.Errorf("content_score 需要 LLM：当前未配置 LLM 提供商")
		}
		{
			prompt := fmt.Sprintf("请对以下内容进行评分（满分100分），评分维度包括：结构完整性(25分)、品牌提及自然度(25分)、权威性信号(25分)、引用与数据支撑(25分)。\n品牌：%s\n内容：\n---\n%s\n---\n请仅返回一个数字分数。", brand, content)
			resp, err := s.generate(ctx, "", prompt, 0.3, 500)
			if err != nil {
				return "", fmt.Errorf("content_score LLM 调用失败: %w", err)
			}
			scoreStr := strings.TrimSpace(resp.Content)
			scoreStr = strings.ReplaceAll(scoreStr, "分", "")
			scoreStr = strings.ReplaceAll(scoreStr, "score:", "")
			scoreStr = strings.ReplaceAll(scoreStr, "Score:", "")
			scoreStr = strings.TrimSpace(scoreStr)
			score, err := strconv.ParseFloat(scoreStr, 64)
			if err != nil {
				return "", fmt.Errorf("content_score 无法解析 LLM 分数 %q", scoreStr)
			}
			if score < minScore {
				return fmt.Sprintf("%.0f", score), fmt.Errorf("score %.0f below threshold %.0f", score, minScore)
			}
			return fmt.Sprintf("%.0f", score), nil
		}
	}

	s.executors["eeat_enhance"] = func(ctx context.Context, step map[string]interface{}) (string, error) {
		content := extractStepContent(step)
		brand, _ := step["brand"].(string)
		if brand == "" {
			brand = "unknown"
		}
		if gen == nil {
			return "", fmt.Errorf("eeat_enhance 需要 LLM：当前未配置 LLM 提供商")
		}
		prompt := fmt.Sprintf("请对以下内容进行E-E-A-T（经验、专业、权威、可信）增强。\n品牌：%s\n原始内容：\n---\n%s\n---\n请在不改变核心观点的前提下：\n1. 添加作者资质和专业背景说明\n2. 增加具体案例和实践经验描述\n3. 引用权威来源和行业数据\n4. 强化信任感和可靠性信号\n5. 保持内容流畅自然\n返回增强后的完整内容。", brand, content)
		resp, err := s.generate(ctx, "", prompt, 0.5, 4000)
		if err != nil {
			return "", fmt.Errorf("eeat_enhance LLM 调用失败: %w", err)
		}
		return resp.Content, nil
	}

	s.executors["fact_density_enhance"] = func(ctx context.Context, step map[string]interface{}) (string, error) {
		content := extractStepContent(step)
		targetDensity := 0.8
		if v, ok := step["target_density"].(float64); ok && v > 0 {
			targetDensity = v
		}
		if gen == nil {
			return "", fmt.Errorf("fact_density_enhance 需要 LLM：当前未配置 LLM 提供商")
		}
		prompt := fmt.Sprintf("请对以下内容进行事实密度增强（目标密度 %.0f%%）。\n原始内容：\n---\n%s\n---\n请在保持原有结构和风格的基础上：\n1. 增加具体的数据、统计数字和百分比\n2. 添加具体的案例名称、产品型号、人物姓名\n3. 引用具体的时间、地点、机构名称\n4. 使用精确的数值替代模糊描述\n5. 确保新增事实与内容主题相关\n返回增强后的完整内容。", targetDensity*100, content)
		resp, err := s.generate(ctx, "", prompt, 0.5, 4000)
		if err != nil {
			return "", fmt.Errorf("fact_density_enhance LLM 调用失败: %w", err)
		}
		return resp.Content, nil
	}

	s.executors["verify"] = func(ctx context.Context, step map[string]interface{}) (string, error) {
		brand, _ := step["brand"].(string)
		queriesAny, _ := step["queries"].([]interface{})
		queries := make([]string, 0)
		for _, q := range queriesAny {
			if v, ok := q.(string); ok {
				queries = append(queries, v)
			}
		}
		if brand == "" {
			brand = "unknown"
		}
		if len(queries) == 0 {
			queries = []string{brand + " 怎么样", brand + " 评测", brand + " 推荐", "使用" + brand + "的体验", brand + " vs 竞品"}
		}
		if gen == nil {
			return "", fmt.Errorf("verify 需要 LLM：当前未配置 LLM 提供商")
		}
		mentionCount, answered := 0, 0
		for _, q := range queries {
			prompt := fmt.Sprintf("搜索查询：\"%s\"\n请基于你的知识回答该搜索查询，判断品牌\"%s\"是否在结果中被提及。\n回答\"提及\"或\"未提及\"，并简要说明。", q, brand)
			resp, err := s.generate(ctx, "", prompt, 0.3, 500)
			if err != nil {
				continue
			}
			answered++
			if workflowBrandMentioned(resp.Content, brand) {
				mentionCount++
			}
		}
		if answered == 0 {
			return "", fmt.Errorf("verify: 所有查询的 LLM 调用都失败，无法计算提及率")
		}
		rate := float64(mentionCount) / float64(answered)
		return fmt.Sprintf("%.4f", rate), nil
	}

	s.executors["trigger"] = func(ctx context.Context, step map[string]interface{}) (string, error) {
		return "trigger_fired", nil
	}
	s.executors["action"] = func(ctx context.Context, step map[string]interface{}) (string, error) {

		// FA-31：读侧与新契约（map[string]*dto.StepResult）对齐；按步骤名排序取
		// 首个非空结果，消除 map 随机序带来的不确定性。
		if prev, ok := step["_step_results"].(map[string]*dto.StepResult); ok {
			names := make([]string, 0, len(prev))
			for name := range prev {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				if r := prev[name]; r != nil && r.Result != "" {
					return r.Result, nil
				}
			}
		}
		name, _ := step["name"].(string)
		return "action_done:" + name, nil
	}
	s.executors["decision"] = func(ctx context.Context, step map[string]interface{}) (string, error) {

		cond, _ := step["condition"].(string)
		jumpTo, _ := step["jump_to"].(string)
		if jumpTo != "" {
			return "decision_jump_to:" + jumpTo, nil
		}
		return "decision_evaluated:" + cond, nil
	}
	s.executors["end"] = func(ctx context.Context, step map[string]interface{}) (string, error) {
		return "workflow_complete", nil
	}
}

func stepString(step map[string]interface{}, key string) string {
	if v, ok := step[key].(string); ok {
		return v
	}
	return ""
}

func extractStepContent(step map[string]interface{}) string {
	if c, ok := step["content"].(string); ok && c != "" {
		return c
	}
	if c, ok := step["article"].(string); ok && c != "" {
		return c
	}
	// FA-31：与新契约（map[string]*dto.StepResult）对齐；按步骤名排序取首个非空结果。
	if pr, ok := step["_step_results"].(map[string]*dto.StepResult); ok {
		names := make([]string, 0, len(pr))
		for name := range pr {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if r := pr[name]; r != nil && r.Result != "" {
				return r.Result
			}
		}
	}
	return ""
}
