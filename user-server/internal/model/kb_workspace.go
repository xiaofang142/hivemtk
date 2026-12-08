package model

import (
	"time"
)

// EmbedStatus 文档嵌入状态
type EmbedStatus string

const (
	EmbedStatusPending    EmbedStatus = "pending"
	EmbedStatusProcessing EmbedStatus = "processing"
	EmbedStatusIndexed    EmbedStatus = "indexed"
	EmbedStatusFailed     EmbedStatus = "failed"
)

// SourceType 文档来源类型
type SourceType string

const (
	SourceTypeUpload  SourceType = "upload"
	SourceTypeText    SourceType = "text"
	SourceTypeURL     SourceType = "url"
	SourceTypeBatch   SourceType = "batch"
	SourceTypeOpenAPI SourceType = "openapi"
	// 系统预置：演示/种子数据（scripts/seed 写入），统计与筛选必须能识别，
	// 否则知识库统计的「来源类型分布」会漏掉这部分文档（此前 36 篇里只统计到 11 篇）。
	SourceTypeSystemSeed SourceType = "system_seed"
	// 手动录入：后台手工创建的文档
	SourceTypeManual SourceType = "manual"
)

// KnowledgeDocument 知识库文档(产品维度)
type KnowledgeDocument struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID                uint64      `gorm:"primaryKey;autoIncrement" json:"id"`
	ProductID         string      `gorm:"index;not null;default:''" json:"product_id"`
	SourceType        SourceType  `gorm:"size:16;default:'upload';index" json:"source_type"`
	SourceRef         string      `gorm:"size:512" json:"source_ref"`
	Title             string      `gorm:"size:256;not null" json:"title"`
	FileName          string      `gorm:"size:256" json:"file_name"`
	FilePath          string      `gorm:"size:512" json:"file_path"`
	FileURL           string      `gorm:"size:512" json:"file_url"`
	FileType          string      `gorm:"size:16" json:"file_type"`
	FileSize          int64       `gorm:"default:0" json:"file_size"`
	MimeType          string      `gorm:"size:128" json:"mime_type"`
	ChunkCount        int         `gorm:"default:0" json:"chunk_count"`
	TotalTokens       int         `gorm:"default:0" json:"total_tokens"`
	EmbedStatus       EmbedStatus `gorm:"size:16;default:'pending';index" json:"embed_status"`
	EmbedProgress     int         `gorm:"default:0" json:"embed_progress"`
	ErrorMsg          string      `gorm:"type:text" json:"error_msg"`
	ReindexAttempts   int         `gorm:"not null;default:0" json:"reindex_attempts"`
	ReindexRetryCount int         `gorm:"column:reindex_retry_count;not null;default:0" json:"reindex_retry_count"`
	ReindexLeaseUntil *time.Time  `gorm:"column:reindex_lease_until" json:"-"`
	ReindexOwnerToken string      `gorm:"column:reindex_owner_token;size:128;not null;default:''" json:"-"`
	Tags              string      `gorm:"type:jsonb;default:'[]'" json:"tags"`
	Category          string      `gorm:"size:128;index" json:"category"`
	PublicVisible     bool        `gorm:"default:false;index" json:"public_visible"`
	HCStatus          string      `gorm:"size:20;default:'';index" json:"help_center_status"`
	HCViews           int64       `gorm:"default:0" json:"help_center_views"`
	Priority          int         `gorm:"default:0" json:"priority"`
	Metadata          string      `gorm:"type:jsonb;default:'{}'" json:"metadata"`
	ImportedBy        string      `gorm:"size:128" json:"imported_by"`
	AgentID           *uint       `gorm:"index" json:"agent_id,omitempty"`
	LastIndexAt       *time.Time  `json:"last_index_at"`
	// SearchCount/HitCount 文档级检索计数：全仓无写入路径，恒 0（I31 核实）。
	// 真统计需检索命中时回写文档级计数或从 KnowledgeChunk.HitCount 聚合，
	// 属产品口径决策；当前前端详情/热门文档已诚实化为「未接入」占位。
	SearchCount int64     `gorm:"default:0" json:"search_count"`
	HitCount    int64     `gorm:"default:0" json:"hit_count"`
	Status      int       `gorm:"default:1" json:"status"`
	CreatedAt   time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt   time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName 表名
func (KnowledgeDocument) TableName() string {
	return "knowledge_documents"
}

// KnowledgeChunk 知识库分段详情
type KnowledgeChunk struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID         uint64 `gorm:"primaryKey;autoIncrement" json:"id"`
	DocumentID uint64 `gorm:"index;not null" json:"document_id"`
	ProductID  string `gorm:"index;not null;default:''" json:"product_id"`
	ChunkIndex int    `gorm:"not null" json:"chunk_index"`
	// ParentChunkID 父块 ID（knowledge_chunk_parents.id；0=无父块）。
	//
	// 父子分段（对标 Dify parent-child chunk）：检索命中子块、送进 prompt 的是父块
	// 上下文。短文档（单块）与历史数据一律为 0——检索侧见 0 就走原行为，
	// 这条零值就是「行为与现状逐字节一致」的判据。
	ParentChunkID   uint64  `gorm:"column:parent_chunk_id;default:0;index" json:"parent_chunk_id,omitempty"`
	Content         string  `gorm:"type:text;not null" json:"content"`
	ContentHash     string  `gorm:"size:128;index" json:"content_hash"`
	TokenCount      int     `gorm:"default:0" json:"token_count"`
	CharCount       int     `gorm:"default:0" json:"char_count"`
	EmbeddingID     string  `gorm:"size:128" json:"embedding_id"`
	SimilarityScore float64 `gorm:"default:0" json:"similarity_score"`
	HitCount        int     `gorm:"default:0" json:"hit_count"`
	Weight          float64 `gorm:"type:double precision;not null;default:1" json:"weight"`
	Metadata        string  `gorm:"type:jsonb;default:'{}'" json:"metadata"`
	SourceLanguage  string  `gorm:"type:varchar(8);default:'zh'" json:"source_language"`
	// D16: 向量来源（'tei'=真实模型 / 'hash'=FNV 兜底）；读路径按 'tei' 过滤
	EmbeddingSource string `gorm:"type:varchar(16);not null;default:'tei'" json:"embedding_source"`
	// T-P9-02 发布制三列。可见性判据只有一处（kbrelease.hiddenPredicate），这里只声明形状。
	//
	// 三列都**不带索引**，两个理由：
	//   - 读路径不按它们过滤单行，而是在已命中的行上做一次相关子查询判定；
	//   - AutoMigrate 给一张有存量的热表建索引会取 SHARE 锁（阻塞写入），而这三列
	//     在升级后的一段时间里全是默认值 0，建了也没人走。
	//
	// 默认 0 的语义是"升级前的存量行"，它保证两件事：启用发布制不会让已上线内容
	// 当场消失（0 > effective 恒假），以及任何忘记打戳的新写入退化成"按存量对待"
	// 而不是"凭空不可见"—— 少打一个戳的表现是多放一条可见，不是少一条，
	// 这个失败方向是刻意选的（同审批闸门"没拿到批准"与"再开一条待办"的分开法）。
	KBVersion          int       `gorm:"column:kb_version;not null;default:0" json:"kb_version"`
	RetiredVersion     int       `gorm:"column:retired_version;not null;default:0" json:"retired_version"`
	ChangeID           string    `gorm:"type:varchar(40);column:change_id;not null;default:''" json:"change_id"`
	TranslatedVersions JSONMap   `gorm:"type:jsonb;column:translated_versions" json:"translated_versions,omitempty"`
	CreatedAt          time.Time `gorm:"autoCreateTime" json:"created_at"`
}

// TableName 表名
func (KnowledgeChunk) TableName() string {
	return "knowledge_chunks"
}

// KnowledgeImportLog 知识库导入审计日志
type KnowledgeImportLog struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID         uint64  `gorm:"primaryKey;autoIncrement" json:"id"`
	ProductID  string  `gorm:"index;not null;default:''" json:"product_id"`
	DocumentID *uint64 `gorm:"index" json:"document_id"`
	SourceType string  `gorm:"size:16" json:"source_type"`
	BatchNo    string  `gorm:"size:32;index" json:"batch_no"`
	Status     string  `gorm:"size:16;default:'success'" json:"status"`
	Operator   string  `gorm:"size:128" json:"operator"`
	IP         string  `gorm:"size:128" json:"ip"`
	UserAgent  string  `gorm:"size:256" json:"user_agent"`
	DurationMs int     `json:"duration_ms"`
	// D-29：error_detail 存的是人读的错误文案（与 kb_merchant 批次表一致），必须用 text。
	// 原为 jsonb，写入 "" 或 "dial tcp ..." 这类非 JSON 文本时 Postgres 直接报
	// invalid input syntax for type json，导入日志一条都落不了库，导入统计恒为 0。
	ErrorDetail string    `gorm:"type:text" json:"error_detail"`
	CreatedAt   time.Time `gorm:"autoCreateTime;index" json:"created_at"`
}

// TableName 表名
func (KnowledgeImportLog) TableName() string {
	return "knowledge_import_logs"
}

// KnowledgeSearchLog 知识库检索统计日志
type KnowledgeSearchLog struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID                  uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	ProductID           string    `gorm:"type:text;index;default:''" json:"product_id"`
	Query               string    `gorm:"type:text" json:"query"`
	QueryHash           string    `gorm:"size:128;index" json:"query_hash"`
	TopK                int       `json:"top_k"`
	SimilarityThreshold float64   `json:"similarity_threshold"`
	ResultCount         int       `json:"result_count"`
	MaxScore            float64   `json:"max_score"`
	MinScore            float64   `json:"min_score"`
	AvgScore            float64   `json:"avg_score"`
	LatencyMs           int       `json:"latency_ms"`
	Hit                 int       `gorm:"default:0" json:"hit"`
	Source              string    `gorm:"size:32" json:"source"`
	SessionID           string    `gorm:"size:120" json:"session_id"`
	CreatedAt           time.Time `gorm:"autoCreateTime;index" json:"created_at"`

	// 旧日志缺测保持空值；CreatedAt 是落库时间，不代替检索操作时间。
	QueryChars         int        `json:"query_chars"`
	TraceID            string     `gorm:"size:128;index" json:"trace_id"`
	TurnID             string     `gorm:"size:128;index" json:"turn_id"`
	Channel            string     `gorm:"size:30" json:"channel"`
	AccountID          string     `gorm:"size:100" json:"account_id"`
	ConversationID     string     `gorm:"size:100" json:"conversation_id"`
	AnswerAttempt      int        `json:"answer_attempt"`
	TimingVersion      int        `gorm:"not null;default:0" json:"timing_version"`
	DurationMeasured   bool       `gorm:"not null;default:false" json:"duration_measured"`
	StartedAt          *time.Time `json:"started_at"`
	CompletedAt        *time.Time `json:"completed_at"`
	EmbeddingLatencyMs *int64     `json:"embedding_latency_ms"`
	VectorLatencyMs    *int64     `json:"vector_latency_ms"`
	BM25LatencyMs      *int64     `gorm:"column:bm25_latency_ms" json:"bm25_latency_ms"`
	RRFLatencyMs       *int64     `gorm:"column:rrf_latency_ms" json:"rrf_latency_ms"`
	RerankLatencyMs    *int64     `json:"rerank_latency_ms"`
	ParentLatencyMs    *int64     `json:"parent_latency_ms"`
	RewriteLatencyMs   *int64     `json:"rewrite_latency_ms"`
	VectorCount        int        `json:"vector_count"`
	BM25Count          int        `gorm:"column:bm25_count" json:"bm25_count"`
	FusedCount         int        `json:"fused_count"`
	RerankCount        int        `json:"rerank_count"`
	EmbeddingFailed    bool       `json:"embedding_failed"`
	VectorFailed       bool       `json:"vector_failed"`
	BM25Failed         bool       `gorm:"column:bm25_failed" json:"bm25_failed"`
	RerankFailed       bool       `json:"rerank_failed"`
}

// TableName 表名
func (KnowledgeSearchLog) TableName() string {
	return "knowledge_search_logs"
}

// KnowledgeOpenAPISource 知识库 OpenAPI 数据源
type KnowledgeOpenAPISource struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID              uint64     `gorm:"primaryKey;autoIncrement" json:"id"`
	ProductID       string     `gorm:"index;not null;default:''" json:"product_id"`
	Name            string     `gorm:"size:128;not null" json:"name"`
	Type            string     `gorm:"size:16;not null;default:'rest'" json:"type"`
	Endpoint        string     `gorm:"size:512;not null" json:"endpoint"`
	Method          string     `gorm:"size:8;default:'GET'" json:"method"`
	AuthType        string     `gorm:"size:16;default:'none'" json:"auth_type"`
	AuthConfig      string     `gorm:"type:jsonb" json:"auth_config"`
	RequestTemplate string     `gorm:"type:text" json:"request_template"`
	ResponsePath    string     `gorm:"size:256" json:"response_path"`
	FieldMapping    string     `gorm:"type:jsonb;default:'{}'" json:"field_mapping"`
	Schedule        string     `gorm:"size:32" json:"schedule"`
	Enabled         int        `gorm:"default:1" json:"enabled"`
	LastSyncAt      *time.Time `json:"last_sync_at"`
	LastStatus      string     `gorm:"size:16;default:'never'" json:"last_status"`
	LastError       string     `gorm:"type:text" json:"last_error"`
	TotalSynced     int64      `gorm:"default:0" json:"total_synced"`
	CreatedAt       time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt       time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName 表名
func (KnowledgeOpenAPISource) TableName() string {
	return "knowledge_openapi_sources"
}

type HelpCenterTestRecord struct {
	TenantID uint `gorm:"not null;default:1;index" json:"tenant_id"`

	ID        uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	ProductID string    `gorm:"type:varchar(64);index" json:"product_id"`
	Query     string    `gorm:"type:varchar(300);not null" json:"query"`
	TopK      int       `json:"top_k"`
	Hits      int       `json:"hits"`
	Results   string    `gorm:"type:text" json:"results"`
	CreatedAt time.Time `gorm:"autoCreateTime;index" json:"created_at"`
}

func (HelpCenterTestRecord) TableName() string { return "help_center_test_records" }

// OpenAPISourcePatch 知识 OpenAPI 数据源的部分更新补丁。
//
// 指针三态：nil=请求未携带（保留库中值）；非 nil（含空串）=显式赋值（空串即清空）。
// 放在 model 层是为了让 controller 的 port 与 service 共用同一份结构，
// 不必让 controller 反向依赖 service。
type OpenAPISourcePatch struct {
	// ProductID 是显式声明的产品归属（可选）：nil=请求未携带（不做归属校验，
	// 保持既有调用方行为）；非 nil=必须与该数据源库中的 product_id 一致，
	// 否则拒绝更新——避免跨产品改写端点与认证材料（F-S093-01）。
	ProductID       *string `json:"product_id"`
	Name            *string
	Endpoint        *string
	Method          *string
	AuthType        *string
	AuthConfig      *string
	RequestTemplate *string
	ResponsePath    *string
	FieldMapping    *string
	Schedule        *string
	Enabled         *int
}
