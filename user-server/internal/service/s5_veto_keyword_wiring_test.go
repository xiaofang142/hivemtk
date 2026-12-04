package service

import (
	"testing"

	"hivemtk-user/internal/dto"
	confidencesvc "hivemtk-user/internal/service/confidence"
)

func TestVetoExplicit_SingleSourceWiring(t *testing.T) {
	chain := confidencesvc.NewVetoChain()

	signals := &dto.FiveSignals{IntentConf: 0.9, EntityComp: 0.9, CtxRelev: 0.9, RAGQual: 0.9, LLMEntropy: 0.9}

	cases := []struct {
		msg    string
		want   bool
		reason string
	}{
		{"我要转人工", true, "veto_explicit"},
		{"please connect me to a REAL AGENT", true, "veto_explicit"},
		{"帮我找一下你们的人工客服", true, "veto_explicit"},
		{"不用转人工，AI 就可以", false, ""},
		{"这个产品多少钱", false, ""},
	}
	for _, c := range cases {
		triggered, reason := chain.Check(signals, &confidencesvc.VetoContext{CustomerMessage: c.msg})
		if triggered != c.want {
			t.Errorf("msg %q: triggered=%v, want %v", c.msg, triggered, c.want)
			continue
		}
		if c.want && reason != c.reason {
			t.Errorf("msg %q: reason=%v, want %v", c.msg, reason, c.reason)
		}
	}
}

func TestNLPKeywordsIsSingleSource(t *testing.T) {
	union := map[string]bool{}
	for _, kw := range append(NLPKeywords.Transfer, NLPKeywords.Explicit...) {
		union[kw] = true
	}
	for _, kw := range []string{
		"转人工", "人工客服", "找人工", "真人客服", "转接人工", "找客服", "人工服务",
		"real agent", "human agent", "transfer to human",
		"真人", "找人",
	} {
		if !union[kw] {
			t.Errorf("历史 veto 关键词 %q 未被 nlp_keywords 覆盖", kw)
		}
	}
}
