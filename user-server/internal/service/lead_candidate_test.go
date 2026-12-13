package service

import (
	"testing"
)

func TestClassifyLeadStatus(t *testing.T) {
	cases := []struct {
		name string
		jd   *LeadJudgement
		want string
	}{
		{"判定为线索", &LeadJudgement{IsLead: true, IntentScore: 80}, "new"},
		{"线索但低分", &LeadJudgement{IsLead: true, IntentScore: 30}, "new"},
		{"线索无证据", &LeadJudgement{IsLead: true, IntentScore: 55, MissingInfo: []string{leadMissingInfoEvidence}}, "new"},
		{"非线索", &LeadJudgement{IsLead: false, IntentScore: 90}, ""},
		{"nil", nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := classifyLeadStatus(c.jd); got != c.want {
				t.Fatalf("%s: 期望 %q，实际 %q", c.name, c.want, got)
			}
		})
	}
}

func TestPromoteStatus_NeverDowngrades(t *testing.T) {
	nonLead := &LeadJudgement{IsLead: false}
	for _, current := range []string{"new", "notified", "following", "qualified", "converted", "won", "ignored", "invalid"} {
		if got := promoteStatus(current, nonLead); got != current {
			t.Fatalf("状态 %s 被降级为 %s", current, got)
		}
	}
	if got := promoteStatus("candidate", &LeadJudgement{IsLead: true}); got != "new" {
		t.Fatalf("candidate 判定为线索后应转正为 new，实际 %s", got)
	}
}
