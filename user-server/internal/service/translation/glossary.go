package translation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	i18npkg "hivemtk-user/internal/pkg/i18n"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

var ErrGlossaryNotFound = errors.New("glossary: not found")

type GlossaryRepo interface {
	ListActive(ctx context.Context) ([]*model.Glossary, error)
	GetByTermID(ctx context.Context, termID string) (*model.Glossary, error)
	Create(ctx context.Context, g *model.Glossary) error
	Update(ctx context.Context, g *model.Glossary) error
	Delete(ctx context.Context, termID string) error
	ListByCategory(ctx context.Context, category string) ([]*model.Glossary, error)
	ListAll(ctx context.Context, category, status, keyword string, page, pageSize int) ([]*model.Glossary, int64, error)
}

type GlossaryView struct {
	Lang     string            `json:"lang"`
	Mappings map[string]string `json:"mappings"`
	Patterns []string          `json:"patterns"`
}

type glossaryTranslation struct {
	Lang string `json:"lang"`
	Text string `json:"text"`
}

const glossaryCacheTTL = time.Hour

const glossaryCacheKeyPrefix = "glossary:"

func glossaryCacheKey(ctx context.Context, lang string) string {
	tid, ok := tenant.FromContext(ctx)
	if !ok {
		tid = tenant.DefaultTenantID
	}
	return fmt.Sprintf("%s%d:lang:%s", glossaryCacheKeyPrefix, tid, lang)
}

func glossaryCacheKeysOfTenant(ctx context.Context) []string {
	keys := make([]string, 0, len(i18npkg.SupportedLanguages)+1)
	for lang := range i18npkg.SupportedLanguages {
		keys = append(keys, glossaryCacheKey(ctx, lang))
	}
	keys = append(keys, glossaryCacheKey(ctx, i18npkg.NormalizeLang("")))
	return keys
}

type GlossaryService struct {
	repo  GlossaryRepo
	cache cache.Cache
}

func NewGlossaryService(repo GlossaryRepo, c cache.Cache) *GlossaryService {
	if c == nil {
		c = cache.GetGlobalCache()
	}
	return &GlossaryService{repo: repo, cache: c}
}

func (s *GlossaryService) LoadByLang(ctx context.Context, lang string) (*GlossaryView, error) {
	lang = i18npkg.NormalizeLang(lang)

	if view, ok := s.loadFromCache(ctx, lang); ok {
		return view, nil
	}

	list, err := s.repo.ListActive(ctx)
	if err != nil {
		return nil, fmt.Errorf("glossary: list active failed: %w", err)
	}

	view := s.buildView(lang, list)

	s.saveToCache(ctx, view)
	return view, nil
}

func (s *GlossaryService) Calibrate(ctx context.Context, text string, targetLang string) (string, error) {
	if text == "" {
		return text, nil
	}
	view, err := s.LoadByLang(ctx, targetLang)
	if err != nil {
		return text, err
	}
	out, _ := NewPostValidator().Validate(text, targetLang, view)
	return out, nil
}

func (s *GlossaryService) Render(ctx context.Context, lang string) string {
	lang = i18npkg.NormalizeLang(lang)
	view, err := s.LoadByLang(ctx, lang)
	if err != nil || view == nil {
		return ""
	}
	if len(view.Mappings) == 0 && len(view.Patterns) == 0 {
		return ""
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Glossary (target=%s)\n\n", view.Lang)

	if len(view.Mappings) > 0 {
		b.WriteString("## 必须使用的目标语言术语（用右侧替换左侧）：\n")
		for src, dst := range view.Mappings {
			fmt.Fprintf(&b, "- %s → %s\n", src, dst)
		}
		b.WriteString("\n")
	}
	if len(view.Patterns) > 0 {
		b.WriteString("## 不可翻译的保护模式（保持原样）：\n")
		for _, p := range view.Patterns {
			fmt.Fprintf(&b, "- %s\n", p)
		}
	}
	return b.String()
}

func (s *GlossaryService) InvalidateCache(ctx context.Context, lang string) {
	lang = i18npkg.NormalizeLang(lang)
	if lang == "" || lang == "*" {
		s.InvalidateAll(ctx)
		return
	}
	key := glossaryCacheKey(ctx, lang)
	if err := s.cache.Delete(ctx, key); err != nil {
		logger.Warnf("glossary: invalidate cache key=%s failed: %v", key, err)
	}
}

func (s *GlossaryService) InvalidateAll(ctx context.Context) {
	for _, key := range glossaryCacheKeysOfTenant(ctx) {
		if err := s.cache.Delete(ctx, key); err != nil {
			logger.Warnf("glossary: invalidate all cache key=%s failed: %v", key, err)
		}
	}
}

func (s *GlossaryService) Create(ctx context.Context, g *model.Glossary) error {
	if g == nil {
		return fmt.Errorf("glossary: nil entity")
	}
	if g.Status == "" {
		g.Status = "active"
	}
	if err := s.repo.Create(ctx, g); err != nil {
		if repository.IsDuplicateKeyErr(err) {
			return &GlossaryDuplicateError{TermID: g.TermID}
		}
		return fmt.Errorf("glossary: create failed: %w", err)
	}
	s.InvalidateAll(ctx)
	return nil
}

func (s *GlossaryService) Update(ctx context.Context, g *model.Glossary) error {
	if g == nil {
		return fmt.Errorf("glossary: nil entity")
	}
	if err := s.repo.Update(ctx, g); err != nil {
		return fmt.Errorf("glossary: update failed: %w", err)
	}
	s.InvalidateAll(ctx)
	return nil
}

func (s *GlossaryService) Delete(ctx context.Context, termID string) error {
	if termID == "" {
		return fmt.Errorf("glossary: empty term_id")
	}
	if err := s.repo.Delete(ctx, termID); err != nil {
		return fmt.Errorf("glossary: delete failed: %w", err)
	}
	s.InvalidateAll(ctx)
	return nil
}

func (s *GlossaryService) GetByTermID(ctx context.Context, termID string) (*model.Glossary, error) {
	if termID == "" {
		return nil, fmt.Errorf("glossary: empty term_id")
	}
	g, err := s.repo.GetByTermID(ctx, termID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrGlossaryNotFound
		}
		return nil, fmt.Errorf("glossary: get by term_id failed: %w", err)
	}
	return g, nil
}

func (s *GlossaryService) List(ctx context.Context, filters dto.GlossaryListRequest) ([]*model.Glossary, int64, error) {
	list, total, err := s.repo.ListAll(ctx, filters.Category, filters.Status, strings.TrimSpace(filters.Keyword), filters.Page, filters.PageSize)
	if err != nil {
		return nil, 0, fmt.Errorf("glossary: list failed: %w", err)
	}
	return list, total, nil
}

func (s *GlossaryService) ListByCategory(ctx context.Context, category string) ([]*model.Glossary, error) {
	list, err := s.repo.ListByCategory(ctx, category)
	if err != nil {
		return nil, fmt.Errorf("glossary: list by category failed: %w", err)
	}
	return list, nil
}

func (s *GlossaryService) loadFromCache(ctx context.Context, lang string) (*GlossaryView, bool) {
	key := glossaryCacheKey(ctx, lang)
	var view GlossaryView
	if err := s.cache.GetJSON(ctx, key, &view); err != nil {
		logger.Debugf("glossary: cache get key=%s err=%v", key, err)
		return nil, false
	}
	if view.Lang == "" {
		return nil, false
	}
	return &view, true
}

func (s *GlossaryService) saveToCache(ctx context.Context, view *GlossaryView) {
	if view == nil {
		return
	}
	key := glossaryCacheKey(ctx, view.Lang)
	if err := s.cache.SetJSON(ctx, key, view, glossaryCacheTTL); err != nil {
		logger.Warnf("glossary: cache set key=%s err=%v", key, err)
	}
}

func (s *GlossaryService) buildView(lang string, list []*model.Glossary) *GlossaryView {
	view := &GlossaryView{
		Lang:     lang,
		Mappings: make(map[string]string),
	}
	patternSeen := make(map[string]struct{})

	for _, g := range list {
		if g == nil {
			continue
		}
		if g.Pattern != "" {
			if _, ok := patternSeen[g.Pattern]; !ok {
				view.Patterns = append(view.Patterns, g.Pattern)
				patternSeen[g.Pattern] = struct{}{}
			}
		}
		if g.Preserve {
			continue
		}

		translations := parseTranslations(g.Translations)
		if len(translations) == 0 {
			continue
		}

		dst := pickTextByLang(translations, lang)
		if dst == "" {
			continue
		}

		for _, t := range translations {
			if t.Lang == lang {
				continue
			}
			if t.Text == "" || t.Text == dst {
				continue
			}
			if _, exists := view.Mappings[t.Text]; !exists {
				view.Mappings[t.Text] = dst
			}
		}
	}
	return view
}

func parseTranslations(raw model.JSONMap) []glossaryTranslation {
	if len(raw) == 0 {
		return nil
	}
	out := make([]glossaryTranslation, 0, len(raw))
	for lang, val := range raw {
		if lang == "" {
			continue
		}
		text := toString(val)
		if text == "" {
			continue
		}
		out = append(out, glossaryTranslation{Lang: lang, Text: text})
	}
	return out
}

func toString(val any) string {
	if val == nil {
		return ""
	}
	switch v := val.(type) {
	case string:
		return v
	case []byte:
		return string(v)
	default:
		return fmt.Sprintf("%v", v)
	}
}

func pickTextByLang(translations []glossaryTranslation, lang string) string {
	for _, t := range translations {
		if t.Lang == lang {
			return t.Text
		}
	}
	return ""
}

type GlossaryDuplicateError struct{ TermID string }

func (e *GlossaryDuplicateError) Error() string {
	return fmt.Sprintf("术语 %s 已存在（term_id 需唯一），请修改 term_id 或直接编辑已有术语", e.TermID)
}
