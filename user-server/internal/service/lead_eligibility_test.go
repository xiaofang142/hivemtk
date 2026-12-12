package service

import "testing"

func TestLeadEligibility_Gate(t *testing.T) {
	cases := []struct {
		name string
		jd   LeadJudgement
		want bool
	}{
		{"线索放行", LeadJudgement{IsLead: true, IntentScore: 30}, true},
		{"降级阻断", LeadJudgement{IsLead: true, IntentScore: 95, Degraded: true}, false},
		{"React降级阻断", LeadJudgement{IsLead: true, IntentScore: 90, ReactOutcome: &LeadReactOutcome{Degraded: true}}, false},
		{"负例阻断", LeadJudgement{IsLead: false, IntentScore: 90}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := leadSideEffectsEligible(&tc.jd)
			if got != tc.want {
				t.Fatalf("期望 eligible=%v，实际 %v", tc.want, got)
			}
		})
	}
}
