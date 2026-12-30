package service

import (
	"context"

	"hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/geo/repository"
	"hivemtk-user/internal/pkg/utils/logger"
)

// SeedTermService 关键词种子词条服务：DB 优先，硬编码只做缺省播种包。
//
// DB 是唯一真实来源，可经 /geo/seed-terms 维护；缺省播种包只由显式重播写入。
type SeedTermService struct {
	repo repository.GeoSeedTermRepository
}

func NewSeedTermService(repo repository.GeoSeedTermRepository) *SeedTermService {
	return &SeedTermService{repo: repo}
}

// ListTerms 管理端查看全部启用词条
func (s *SeedTermService) ListTerms(ctx context.Context) ([]*model.GeoSeedTerm, error) {
	return s.repo.ListActive(ctx)
}

// ReseedDefaults 幂等重播缺省包（新增缺省词会上架，已有词条不删除）
func (s *SeedTermService) ReseedDefaults(ctx context.Context) (int, error) {
	return s.repo.UpsertBatch(ctx, buildDefaultSeedRows())
}

// LoadSeedMatrix 只读取当前租户 DB 种子词条；空表或读取失败返回空矩阵。
func (s *SeedTermService) LoadSeedMatrix(ctx context.Context) ([]string, map[string]string) {
	rows, err := s.repo.ListActive(ctx)
	if err != nil {
		logger.Warnf("[GEO seed_term] 种子词表读取失败，跳过本轮: %v", err)
		return nil, nil
	}
	if len(rows) == 0 {
		return nil, nil
	}

	var techAttrs []string
	coreByLine := map[string][]string{}
	var brandCombos map[string]string
	for _, r := range rows {
		switch r.Category {
		case model.SeedTermCategoryTechAttr:
			techAttrs = append(techAttrs, r.Term)
		case model.SeedTermCategoryCoreTerm:
			coreByLine[r.BusinessLine] = append(coreByLine[r.BusinessLine], r.Term)
		case model.SeedTermCategoryBrandCombo:
			if brandCombos == nil {
				brandCombos = map[string]string{}
			}
			brandCombos[r.Term] = r.BusinessLine
		}
	}
	if len(techAttrs) == 0 {
		techAttrs = TechStackAttrs
	}
	lines := make([]BusinessLine, len(BusinessLines))
	copy(lines, BusinessLines)
	for i := range lines {
		if cores, ok := coreByLine[lines[i].Name]; ok && len(cores) > 0 {
			lines[i].CoreTerms = cores
		}
	}
	return buildSeedMatrix(techAttrs, lines, brandCombos)
}

// buildDefaultSeedRows 缺省播种包（与 buildSeedMatrix 的派生口径一致，sort 保序）
func buildDefaultSeedRows() []*model.GeoSeedTerm {
	rows := make([]*model.GeoSeedTerm, 0, 256)
	sort := 0
	for _, t := range TechStackAttrs {
		rows = append(rows, &model.GeoSeedTerm{
			Term: t, Category: model.SeedTermCategoryTechAttr,
			Source: "builtin:TechStackAttrs", Active: true, Sort: sort,
		})
		sort++
	}
	for _, bl := range BusinessLines {
		for _, core := range bl.CoreTerms {
			rows = append(rows, &model.GeoSeedTerm{
				Term: core, Category: model.SeedTermCategoryCoreTerm,
				BusinessLine: bl.Name, Source: "builtin:BusinessLines",
				Active: true, Sort: sort,
			})
			sort++
		}
	}
	for _, bl := range BusinessLines {
		brandTerm := DefaultBrandName + bl.ShortName
		if bl.ShortName == "GEO" {
			brandTerm = DefaultBrandName + " GEO"
		}
		rows = append(rows, &model.GeoSeedTerm{
			Term: brandTerm, Category: model.SeedTermCategoryBrandCombo,
			BusinessLine: bl.Name, Source: "builtin:brand",
			Active: true, Sort: sort,
		})
		sort++
	}
	if len(BusinessLines) > 1 {
		for _, core := range BusinessLines[1].CoreTerms {
			rows = append(rows, &model.GeoSeedTerm{
				Term: DefaultBrandName + " " + core, Category: model.SeedTermCategoryBrandCombo,
				BusinessLine: BusinessLines[1].Name, Source: "builtin:brand",
				Active: true, Sort: sort,
			})
			sort++
		}
	}
	return rows
}
