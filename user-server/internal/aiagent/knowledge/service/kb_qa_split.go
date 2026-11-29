// Package service T4：QA 自动拆分（§5）。
//
// 爬取管道对每篇 indexed 成功且开启 qa_split 的文档投一个异步任务：
// LLM 按 prompt 提取 3~5 个 QA 对（答案锚定原文防编造），落 qa_candidates
// （status=pending_review），进与 T1 共用的审核队列。解析失败重试 1 次（温度降 0），
// 再失败记 failed 不产生候选行——宁可少产出不产生脏候选。
//
// LLM client 走注入接口（LLMClient），生产装配接模型网关；测试用 fake。
package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/aiagent/knowledge/kbcrawler"
	knowledgeRepo "hivemtk-user/internal/aiagent/knowledge/repository"
	internalmodel "hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/async"
	"hivemtk-user/internal/pkg/utils/logger"

	"gorm.io/gorm"
)

// LLMClient QA 拆分的模型调用接口（生产注入模型网关，测试注入 fake）
type LLMClient interface {
	// Complete 单轮补全：prompt → 文本输出
	Complete(ctx context.Context, prompt string) (string, error)
}

// QASplitService QA 拆分服务
//
// AV-04c 批次7 刀3：不再持有 *gorm.DB（kb_documents 读取与 qa_candidates 落库
// 下沉 knowledgeRepo），构造收口为仓储注入/Default。
type QASplitService struct {
	docs   *knowledgeRepo.KBCrawlerRepository // kb_documents 读口（QA 拆分取正文）
	qaRepo *knowledgeRepo.QACandidateRepository
	llm    LLMClient

	mu      sync.Mutex
	pending []qaTask // 简单内存队列：一篇文档一个任务（§5.1，不建任务表）

	// MaxDocTokens 单文档超长分批阈值（§5.1：>8000 token 按 chunk 分批）
	MaxDocTokens int
	// MaxQAPerBatch 每批最多产出 QA 对数
	MaxQAPerBatch int
}

// NewQASplitService 构造（仓储 Default 构造自取全局句柄；与传 GetDB() 同连接同时刻）。
func NewQASplitService(llm LLMClient) *QASplitService {
	return NewQASplitServiceWithRepos(knowledgeRepo.NewKBCrawlerRepositoryDefault(), knowledgeRepo.NewQACandidateRepositoryDefault(), llm)
}

// NewQASplitServiceWithRepos 仓储注入构造（装配方/测试显式注入）。
func NewQASplitServiceWithRepos(docs *knowledgeRepo.KBCrawlerRepository, qaRepo *knowledgeRepo.QACandidateRepository, llm LLMClient) *QASplitService {
	return &QASplitService{docs: docs, qaRepo: qaRepo, llm: llm, MaxDocTokens: 8000, MaxQAPerBatch: 5}
}

type qaTask struct {
	DocID    uint
	KBID     uint
	TenantID uint
}

// qaAsyncRun 异步执行入口（测试注入；生产为 async.RunWithTimeout）。
var qaAsyncRun = async.RunWithTimeout

// EnqueueDocument 投一篇文档进拆分队列（异步执行）。
//
// F-S067-02：后台 goroutine 不能从 context.Background() 起步。TENANT_MODE=on 下
// kb_documents 读取会因缺少租户上下文被隔离 callback fail-closed，drain 只记一条
// Warn 就跳下一项——每篇文档都"入库成功但没有 QA 候选"，用户侧无任何报错。
// 两条路一起走：ctx 交给 async.RunWithTimeout 保留 value（trace 等），同时把入队
// 租户记进任务行，drain 逐任务复绑——队列是进程级共享的，多个 drain goroutine
// 可能取到别的租户投的任务，只靠外层 ctx 会把任务做到别的租户下。
func (s *QASplitService) EnqueueDocument(ctx context.Context, docID, kbID uint) {
	tenantID, _ := tenant.FromContext(ctx)
	s.mu.Lock()
	s.pending = append(s.pending, qaTask{DocID: docID, KBID: kbID, TenantID: tenantID})
	s.mu.Unlock()
	qaAsyncRun(ctx, 5*time.Minute, func(ctx context.Context) {
		s.drain(ctx)
	})
}

// qaTaskContext 把任务绑定到入队时的租户（保留 trace 等其余 value）。
// tenant.WithTenantID 是叠加绑定：外层 drain ctx 的租户会被任务租户覆盖。
func qaTaskContext(ctx context.Context, tenantID uint) context.Context {
	if tenantID == 0 {
		return ctx
	}
	return tenant.WithTenantID(ctx, tenantID)
}

// drain 消费队列
func (s *QASplitService) drain(ctx context.Context) {
	for {
		s.mu.Lock()
		if len(s.pending) == 0 {
			s.mu.Unlock()
			return
		}
		task := s.pending[0]
		s.pending = s.pending[1:]
		s.mu.Unlock()
		if err := s.ProcessDocument(qaTaskContext(ctx, task.TenantID), task.DocID, task.KBID); err != nil {
			logger.Warnf("[QASplit] 文档 %d 拆分失败: %v", task.DocID, err)
		}
	}
}

// qaPrompt 拆分 prompt（§5.2：多样化问法 + 答案锚定原文 + 不编造）
const qaPromptTpl = `你是一名知识库编辑。下面是来自企业官网的一段内容。
请从中提取 3~5 个"客户最可能这样问"的问题与对应答案：
1. 问题要多样化：同一段内容若有多个独立知识点，每个知识点单独一问；不要改写原文没说的东西。
2. 答案必须锚定原文：只允许改写措辞，不允许新增事实；answer_anchor 字段抄录答案所依据的原文片段。
3. 输出严格为如下 JSON 数组，不要输出任何其他文字：
[{"question":"...","answer":"...","answer_anchor":"..."}]
若内容不含任何可提取的问答信息（如纯导航页），输出 []。

内容如下：
%s`

// qaItem LLM 输出的单个 QA 对
type qaItem struct {
	Question     string `json:"question"`
	Answer       string `json:"answer"`
	AnswerAnchor string `json:"answer_anchor"`
}

// ProcessDocument 对一篇文档执行 QA 拆分：读 kb_documents.content → LLM → 落候选行。
// taskID = qa_<docID>_<unixnano>（一篇文档一个任务，task_id 聚合判断完成度）。
func (s *QASplitService) ProcessDocument(ctx context.Context, docID, kbID uint) error {
	rows, err := s.GenerateCandidates(ctx, docID, kbID)
	if err != nil || len(rows) == 0 {
		return err
	}
	return s.qaRepo.CreateBatch(ctx, &rows)
}

// GenerateCandidates leaves persistence to the caller so a durable job can
// commit its checkpoint and candidates together, including an empty result.
func (s *QASplitService) GenerateCandidates(ctx context.Context, docID, kbID uint) ([]*internalmodel.QACandidate, error) {
	doc, err := s.docs.GetDocumentByID(ctx, docID)
	if err != nil {
		return nil, fmt.Errorf("读文档失败: %w", err)
	}
	if doc.Content == "" {
		return nil, fmt.Errorf("文档 %d 无内容", docID)
	}
	// 文档超长按 chunk 边界分批（简化：按 token 估算切片，每批 ≤ MaxQAPerBatch 由 prompt 限）
	content := doc.Content
	if estimateTokens(content) > s.MaxDocTokens {
		content = content[:len(content)*s.MaxDocTokens/estimateTokens(content)] // 截断到阈值内
	}

	taskID := fmt.Sprintf("qa_%d_%d", docID, time.Now().UnixNano())

	out, err := s.llm.Complete(ctx, fmt.Sprintf(qaPromptTpl, content))
	if err != nil {
		// 重试 1 次（温度降 0 由 client 实现层负责；此处仅重试）
		out, err = s.llm.Complete(ctx, fmt.Sprintf(qaPromptTpl, content))
		if err != nil {
			return nil, fmt.Errorf("LLM 调用失败（重试后）: %w", err)
		}
	}

	items, err := parseQAOutput(out)
	if err != nil {
		// 解析失败重试 1 次，再失败记 failed 不产生候选行（宁缺毋滥）
		out, retryErr := s.llm.Complete(ctx, fmt.Sprintf(qaPromptTpl, content))
		if retryErr != nil {
			return nil, fmt.Errorf("LLM 重试失败: %w", retryErr)
		}
		items, err = parseQAOutput(out)
		if err != nil {
			return nil, fmt.Errorf("LLM 输出解析失败（重试后）: %w", err)
		}
	}
	if len(items) == 0 {
		return nil, nil // 纯导航页：正常无产出
	}

	rows := make([]*internalmodel.QACandidate, 0, len(items))
	// 显式写时间：审核队列按 created_at 展示"候选产生时间"，历史上存在绕过 GORM 时序钩子
	// 写入的行（created_at 为 NULL）导致前端整列显示 "-"，这里不再依赖 autoCreateTime。
	now := time.Now()
	for _, it := range items {
		if strings.TrimSpace(it.Question) == "" || strings.TrimSpace(it.Answer) == "" {
			continue
		}
		rows = append(rows, &internalmodel.QACandidate{
			TenantID:     doc.TenantID,
			SourceType:   internalmodel.QACandidateSourceTypeCrawl,
			SourceRef:    fmt.Sprintf("doc:%d", docID),
			KBID:         kbID,
			Question:     it.Question,
			Answer:       it.Answer,
			AnswerAnchor: it.AnswerAnchor,
			Status:       internalmodel.QACandidateStatusPendingReview,
			TaskID:       taskID,
			CreatedAt:    now,
			UpdatedAt:    now,
		})
	}
	return rows, nil
}

// parseQAOutput 解析 LLM 输出 JSON 数组（容忍前后多余文字）
func parseQAOutput(out string) ([]qaItem, error) {
	out = strings.TrimSpace(out)
	start := strings.Index(out, "[")
	end := strings.LastIndex(out, "]")
	if start < 0 || end <= start {
		return nil, fmt.Errorf("输出中无 JSON 数组")
	}
	var items []qaItem
	if err := json.Unmarshal([]byte(out[start:end+1]), &items); err != nil {
		return nil, fmt.Errorf("JSON 解析失败: %w", err)
	}
	return items, nil
}

// estimateTokens 粗估 token 数（中文 ≈ 1.5 字/token，英文 ≈ 4 字符/token，取保守值）
func estimateTokens(s string) int {
	runes := len([]rune(s))
	if runes == 0 {
		return 0
	}
	return runes * 2 / 3
}

// —— QA 候选审核（与 T1 共用状态机；approve → publish → indexed）——

// ListQACandidates 候选列表（source_type/status 过滤，T1 前端复用同一接口语义）
func (s *QASplitService) ListQACandidates(ctx context.Context, sourceType, status string, page, pageSize int) ([]internalmodel.QACandidate, int64, error) {
	return s.qaRepo.List(ctx, sourceType, status, page, pageSize)
}

// ReviewQACandidate 裁决候选（approve/reject；走 QACandidateTransitionAllowed）
func (s *QASplitService) ReviewQACandidate(ctx context.Context, id uint64, to, reviewer string) error {
	c, err := s.qaRepo.GetByID(ctx, id)
	if err != nil {
		// D-25：not-found 语义必须保留，controller 依赖 errhttp.IsNotFoundError 映射 404
		return gorm.ErrRecordNotFound
	}
	if !internalmodel.QACandidateTransitionAllowed(c.Status, to) {
		return fmt.Errorf("非法状态跃迁: %s → %s", c.Status, to)
	}
	return s.qaRepo.UpdateReview(ctx, id, map[string]any{"status": to, "reviewer": reviewer})
}

// PublishQACandidate approved → indexed：QA 对转成知识库文档（answer 为正文、
// question 进 metadata 语义上由 title 承载），走 ProcessDocumentByID 同链路。
func (s *QASplitService) PublishQACandidate(ctx context.Context, id uint64, kb *KnowledgeBaseService) error {
	c, err := s.qaRepo.GetByID(ctx, id)
	if err != nil {
		// D-25：not-found 语义必须保留，controller 依赖 errhttp.IsNotFoundError 映射 404
		return gorm.ErrRecordNotFound
	}
	if !internalmodel.QACandidateTransitionAllowed(c.Status, internalmodel.QACandidateStatusIndexed) {
		return fmt.Errorf("非法状态跃迁: %s → indexed（需先 approve）", c.Status)
	}
	doc := &internalmodel.KBDocument{
		TenantID: c.TenantID,
		Title:    c.Question,
		Content:  c.Answer,
		FileType: ".qa",
		FileSize: int64(len(c.Answer)),
		Status:   internalmodel.KBDocumentStatusPending,
	}
	if err := s.docs.CreateDocument(ctx, doc); err != nil {
		return fmt.Errorf("落知识库文档失败: %w", err)
	}
	if err := s.qaRepo.UpdateStatus(ctx, id, internalmodel.QACandidateStatusIndexed); err != nil {
		return err
	}
	// F-S067-02：后台索引必须带租户。context.Background() 在 TENANT_MODE=on 下读
	// kb_documents 会被 fail-closed 拒绝，行永远停在 pending，而 API 已回复"已启动"。
	go qaPublishIndex(kb, tenant.BackgroundWithTenant(ctx), doc.ID)
	return nil
}

// qaPublishIndex 发布后的后台索引入口（测试注入；生产为 kb.ProcessDocumentByID）。
var qaPublishIndex = func(kb *KnowledgeBaseService, ctx context.Context, docID uint) {
	kb.ProcessDocumentByID(ctx, docID)
}

// ensure kbcrawler import kept for ErrEmptyPage doc reference linkage
var _ = kbcrawler.ErrEmptyPage
