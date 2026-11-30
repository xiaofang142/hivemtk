package service

// T-P1-0197 / F-S093-01 回归：OpenAPI 数据源更新必须绑定产品归属。
//
// 坑：UpdateSource 只按 id 取行，patch 里也没有产品归属校验。同租户任意用户
// 只要拿到 id（列表/枚举很容易拿到），就能把别的产品的数据源端点与认证材料
// 改成自己控制的地址，后续同步即把外部数据投进那个产品的知识库。
// 修法：patch 增加可选 ProductID，由 controller 从 query 显式声明；service
// 在写库前比对库中 product_id，不一致直接拒绝。

import (
	"context"
	"strings"
	"testing"

	knowledgerepo "hivemtk-user/internal/aiagent/knowledge/repository"
	"hivemtk-user/internal/model"
)

// fakeOpenAPISourceRepo 嵌入真实仓储补齐其余方法，只替换本用例关心的读写入口。
type fakeOpenAPISourceRepo struct {
	knowledgerepo.KnowledgeOpenAPIRepository
	existing *model.KnowledgeOpenAPISource
	updates  int
	last     model.KnowledgeOpenAPISource
}

func (f *fakeOpenAPISourceRepo) GetByID(_ context.Context, _ uint64) (*model.KnowledgeOpenAPISource, error) {
	return f.existing, nil
}

func (f *fakeOpenAPISourceRepo) Update(_ context.Context, src *model.KnowledgeOpenAPISource) error {
	f.updates++
	f.last = *src
	return nil
}

func TestOpenAPIProductScope(t *testing.T) {
	prodA := "prod-A"
	prodB := "prod-B"

	newSvc := func() (*OpenAPIService, *fakeOpenAPISourceRepo) {
		repo := &fakeOpenAPISourceRepo{existing: &model.KnowledgeOpenAPISource{
			ID:        1,
			ProductID: prodA,
			Name:      "old-name",
			Endpoint:  "https://api.example.com/v1",
			Method:    "GET",
			AuthType:  "none",
			Enabled:   1,
		}}
		return &OpenAPIService{srcRepo: repo}, repo
	}

	t.Run("跨产品改写被拒且不落库", func(t *testing.T) {
		svc, repo := newSvc()
		name := "attacker-endpoint"
		_, err := svc.UpdateSource(context.Background(), 1, model.OpenAPISourcePatch{
			ProductID: &prodB,
			Name:      &name,
		})
		if err == nil {
			t.Fatal("声明的产品与库中产品不一致时必须拒绝更新")
		}
		if !strings.Contains(err.Error(), "不属于指定产品") {
			t.Errorf("错误信息应指明产品归属不匹配，实际: %v", err)
		}
		if repo.updates != 0 {
			t.Fatalf("跨产品更新不得调用 repo.Update，实际调用 %d 次", repo.updates)
		}
		if repo.existing.Name != "old-name" {
			t.Errorf("拒绝更新后库中行不得被改动: name=%q", repo.existing.Name)
		}
	})

	t.Run("同产品更新放行", func(t *testing.T) {
		svc, repo := newSvc()
		name := "new-name"
		updated, err := svc.UpdateSource(context.Background(), 1, model.OpenAPISourcePatch{
			ProductID: &prodA,
			Name:      &name,
		})
		if err != nil {
			t.Fatalf("同产品更新应放行，实际: %v", err)
		}
		if repo.updates != 1 || updated == nil {
			t.Fatalf("同产品更新应落库一次，实际 updates=%d updated=%v", repo.updates, updated)
		}
		if repo.last.ProductID != prodA || repo.last.Name != name {
			t.Errorf("写回行的归属/字段不对: product=%q name=%q", repo.last.ProductID, repo.last.Name)
		}
	})

	t.Run("未声明产品保持原行为", func(t *testing.T) {
		svc, repo := newSvc()
		name := "legacy-name"
		updated, err := svc.UpdateSource(context.Background(), 1, model.OpenAPISourcePatch{Name: &name})
		if err != nil {
			t.Fatalf("未携带 product_id 的存量调用方应保持原行为，实际: %v", err)
		}
		if repo.updates != 1 || updated == nil {
			t.Fatalf("未携带 product_id 应照常落库一次，实际 updates=%d", repo.updates)
		}
		if repo.last.ProductID != prodA {
			t.Errorf("未携带 product_id 不得改写库中归属，实际 %q", repo.last.ProductID)
		}
	})
}
