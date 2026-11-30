package ragretrieval

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 本文件钉住 embedding_cache 的 ON CONFLICT 目标必须与真实表结构一致：
// 表只有 UNIQUE (text_hash, model)，没有 tenant_id。此前多写一列会恒报 42P10，
// L2 缓存写入只记日志、实际从没成功过。

func sourcePathFromTest(t *testing.T, rel string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller 失败，无法定位测试源码")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), rel))
}

func readSource(t *testing.T, rel string) string {
	t.Helper()
	buf, err := os.ReadFile(sourcePathFromTest(t, rel))
	if err != nil {
		t.Fatalf("读取源码 %s 失败: %v", rel, err)
	}
	return string(buf)
}

// onConflictColumns 从源码的 clause.OnConflict{...} 中抽出 Columns 里的列名。
func onConflictColumns(t *testing.T, src string) []string {
	t.Helper()
	start := strings.Index(src, "clause.OnConflict{")
	if start < 0 {
		t.Fatal("源码中未找到 clause.OnConflict")
	}
	tail := src[start:]
	end := strings.Index(tail, "DoUpdates:")
	if end < 0 {
		t.Fatal("OnConflict 中未找到 DoUpdates")
	}
	colsAt := strings.Index(tail[:end], "Columns:")
	if colsAt < 0 {
		t.Fatal("OnConflict 中未找到 Columns")
	}
	window := tail[colsAt:end]
	matches := regexp.MustCompile(`Name:\s*"([^"]+)"`).FindAllStringSubmatch(window, -1)
	if len(matches) == 0 {
		t.Fatalf("Columns 中未解析到列名: %q", window)
	}
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		out = append(out, m[1])
	}
	return out
}

func TestCachedEmbeddingUpsert_ConflictColumnsMatchSchema(t *testing.T) {
	cols := onConflictColumns(t, readSource(t, "cached_embedding_client.go"))
	got := make(map[string]bool, len(cols))
	for _, c := range cols {
		got[c] = true
	}
	if got["tenant_id"] {
		t.Errorf("ON CONFLICT 列含 tenant_id，但 embedding_cache 表没有该列（42P10 恒失败）: %v", cols)
	}
	if !got["text_hash"] || !got["model"] {
		t.Errorf("ON CONFLICT 列必须同时含 text_hash 与 model，实际 %v", cols)
	}
	if len(got) != 2 {
		t.Errorf("ON CONFLICT 列应恰为 (text_hash, model)，实际 %v", cols)
	}
}

func TestEmbeddingCacheConflictSchemaFact(t *testing.T) {
	src := readSource(t, "../../../migration/migrations/rag_hybrid_migration.go")
	if !strings.Contains(src, "UNIQUE (text_hash, model)") {
		t.Fatal("迁移事实源中未找到 UNIQUE (text_hash, model)：表结构判据已失效")
	}
	if strings.Contains(src, "CONSTRAINT uk_embedding_cache_hash_model UNIQUE (tenant_id") {
		t.Fatal("表结构已加入 tenant_id 唯一键，本测试的前提不再成立")
	}
}

// fakeUpsertDriver 是一个只返回「表存在」与「执行成功」的内存 driver：
// 让 persistDBCache 走完表存在性探测 + 写入路径，但完全不碰真实数据库。
type fakeUpsertDriver struct{}

func (fakeUpsertDriver) Open(string) (driver.Conn, error) { return &fakeUpsertConn{}, nil }

type fakeUpsertConn struct{}

func (*fakeUpsertConn) Prepare(string) (driver.Stmt, error) {
	return nil, io.ErrUnexpectedEOF
}
func (*fakeUpsertConn) Close() error              { return nil }
func (*fakeUpsertConn) Begin() (driver.Tx, error) { return nil, io.ErrUnexpectedEOF }
func (*fakeUpsertConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return &fakeUpsertRows{}, nil
}
func (*fakeUpsertConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	return driver.RowsAffected(1), nil
}

type fakeUpsertRows struct{ sent bool }

func (*fakeUpsertRows) Columns() []string { return []string{"exists"} }
func (*fakeUpsertRows) Close() error      { return nil }
func (r *fakeUpsertRows) Next(dest []driver.Value) error {
	if r.sent {
		return io.EOF
	}
	r.sent = true
	dest[0] = true
	return nil
}

var registerFakeUpsertDriver sync.Once

// newUpsertCaptureDB 用 fake 连接池 + GORM Create 回调捕获真实生成的 SQL，不连库。
func newUpsertCaptureDB(t *testing.T) (*gorm.DB, *[]string) {
	t.Helper()
	registerFakeUpsertDriver.Do(func() {
		sql.Register("hivemtk_embedding_upsert_fake", fakeUpsertDriver{})
	})
	pool, err := sql.Open("hivemtk_embedding_upsert_fake", "")
	if err != nil {
		t.Fatalf("打开 fake 连接池失败: %v", err)
	}
	t.Cleanup(func() { _ = pool.Close() })

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: pool}), &gorm.Config{
		DisableAutomaticPing:   true,
		SkipDefaultTransaction: true,
		Logger:                 logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("打开 GORM DB 失败: %v", err)
	}
	captured := new([]string)
	if err := db.Callback().Create().After("gorm:create").Register(
		"cached_embedding_test:capture_sql", func(tx *gorm.DB) {
			if tx.Statement.Table == "embedding_cache" {
				*captured = append(*captured, tx.Statement.SQL.String())
			}
		}); err != nil {
		t.Fatalf("注册 SQL 捕获回调失败: %v", err)
	}
	return db, captured
}

func TestCachedEmbeddingUpsert_CapturedSQL(t *testing.T) {
	db, captured := newUpsertCaptureDB(t)
	c := &CachedEmbeddingClient{db: db, ttlDB: 30 * 24 * time.Hour}

	ctx := tenant.BackgroundWithTenant(context.Background())
	c.persistDBCache(ctx, "bge-m3", "upsert conflict target", makeFixedVector(1024, 0.25))

	if len(*captured) != 1 {
		t.Fatalf("应捕获 1 条 embedding_cache INSERT，实际 %d 条；"+
			"若为 0，说明表存在性探测回调未生效或写入路径被短路", len(*captured))
	}
	sql := (*captured)[0]
	if !strings.Contains(sql, `ON CONFLICT ("text_hash","model")`) {
		t.Errorf("SQL 的冲突目标不是 (text_hash, model): %s", sql)
	}
	if strings.Contains(sql, "tenant_id") {
		t.Errorf("SQL 中不应出现 tenant_id: %s", sql)
	}
}

func TestCachedEmbeddingUpsert_Integration(t *testing.T) {
	// 缺口令直接 SKIP（不触发 testutil 配置的 Fatal）；有口令但库不可达由 helper SKIP。
	if os.Getenv("POSTGRES_TEST_DSN") == "" &&
		os.Getenv("POSTGRES_TEST_PASSWORD") == "" &&
		os.Getenv("POSTGRES_PASSWORD") == "" {
		t.Skip("未配置 POSTGRES_TEST_PASSWORD / POSTGRES_TEST_DSN，跳过 DB 集成用例")
	}
	db := testutil.NewTestDBOrSkip(t)
	ctx := tenant.BackgroundWithTenant(context.Background())

	// 与 rag_hybrid_migration_test.go 一致：Up 需要 knowledge_chunks 基表。
	if err := db.WithContext(ctx).Exec(`CREATE TABLE IF NOT EXISTS knowledge_chunks (
		id BIGSERIAL PRIMARY KEY,
		document_id BIGINT NOT NULL DEFAULT 0,
		product_id BIGINT NOT NULL DEFAULT 0,
		content TEXT NOT NULL DEFAULT '',
		chunk_index INT DEFAULT 0,
		embedding vector(1024),
		embedding_id VARCHAR(64),
		created_at TIMESTAMP DEFAULT NOW(),
		updated_at TIMESTAMP DEFAULT NOW()
	)`).Error; err != nil {
		t.Fatalf("准备 knowledge_chunks 基表失败: %v", err)
	}
	if err := migrations.NewRagHybridMigration(db).Up(ctx); err != nil {
		t.Fatalf("执行 rag_hybrid migration 失败: %v", err)
	}

	const model = "bge-m3"
	text := "upsert-integration-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	hash := sha256Hex(normalizeQuery(text))
	c := NewCachedEmbeddingClient(&mockEmbeddingService{}, nil, db, nil)
	defer c.Close()

	c.persistDBCache(ctx, model, text, makeFixedVector(1024, 0.25))
	var count int64
	if err := db.WithContext(ctx).Table("embedding_cache").
		Where("text_hash = ? AND model = ?", hash, model).Count(&count).Error; err != nil {
		t.Fatalf("查询缓存行失败: %v", err)
	}
	if count != 1 {
		t.Fatalf("首次写入后行数=%d want=1", count)
	}

	// 同键再次写入必须命中 ON CONFLICT 更新，而不是报错或插出第二行。
	c.persistDBCache(ctx, model, text, makeFixedVector(1024, 0.75))
	if err := db.WithContext(ctx).Table("embedding_cache").
		Where("text_hash = ? AND model = ?", hash, model).Count(&count).Error; err != nil {
		t.Fatalf("复核缓存行失败: %v", err)
	}
	if count != 1 {
		t.Errorf("重复写入后行数=%d want=1（ON CONFLICT 应更新而非新增）", count)
	}
}
