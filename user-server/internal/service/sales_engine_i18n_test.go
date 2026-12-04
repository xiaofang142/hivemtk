package service

import (
	"context"
	"strings"
	"testing"

	i18npkg "hivemtk-user/internal/pkg/i18n"
)

type stubGlossary struct{ block string }

func (s *stubGlossary) Render(ctx context.Context, lang string) string { return s.block }

type stubCalibrator struct{ out string }

func (s *stubCalibrator) Calibrate(ctx context.Context, text, targetLang string) (string, error) {
	return s.out, nil
}

func TestSalesEngineResolveTargetLang(t *testing.T) {
	e := &SalesEngine{}

	ctx := i18npkg.WithInternalLang(context.Background(), "zh")
	ctx = i18npkg.WithTargetLang(ctx, "zh")
	if got := e.resolveTargetLang(ctx, "こんにちは、商品について教えて"); got != "ja" {
		t.Fatalf("auto-detect want ja, got %q", got)
	}

	ctx2 := i18npkg.WithInternalLang(context.Background(), "zh")
	ctx2 = i18npkg.WithTargetLang(ctx2, "en")
	if got := e.resolveTargetLang(ctx2, "你好"); got != "en" {
		t.Fatalf("config priority want en, got %q", got)
	}

	ctx3 := i18npkg.WithInternalLang(context.Background(), "zh")
	ctx3 = i18npkg.WithTargetLang(ctx3, "zh")
	if got := e.resolveTargetLang(ctx3, "hello there"); got != "zh" {
		t.Fatalf("latin fallback want zh, got %q", got)
	}
}

func TestSalesEnginePersonaWithLang(t *testing.T) {
	e := &SalesEngine{glossary: &stubGlossary{block: "GLOSSARY"}}
	ctx := i18npkg.WithInternalLang(context.Background(), "zh")
	ctx = i18npkg.WithTargetLang(ctx, "ja")

	out := e.personaWithLang(ctx, "你是客服", "ja")
	if out == "你是客服" {
		t.Fatal("expected language block appended for cross-lingual")
	}
	if !strings.Contains(out, "LANGUAGE REQUIREMENT") || !strings.Contains(out, "GLOSSARY") {
		t.Fatalf("missing instruction/glossary: %q", out)
	}

	ctxZ := i18npkg.WithInternalLang(context.Background(), "zh")
	ctxZ = i18npkg.WithTargetLang(ctxZ, "zh")
	if out := e.personaWithLang(ctxZ, "你是客服", "zh"); out != "你是客服" {
		t.Fatalf("same-lang should return unchanged, got %q", out)
	}
}

func TestSalesEngineCalibrate(t *testing.T) {
	e := &SalesEngine{calibrator: &stubCalibrator{out: "CALIBRATED"}}
	if got := e.calibrate(context.Background(), "raw", "en"); got != "CALIBRATED" {
		t.Fatalf("want CALIBRATED, got %q", got)
	}

	e2 := &SalesEngine{}
	if got := e2.calibrate(context.Background(), "raw", "en"); got != "raw" {
		t.Fatalf("no calibrator should return unchanged, got %q", got)
	}
}
