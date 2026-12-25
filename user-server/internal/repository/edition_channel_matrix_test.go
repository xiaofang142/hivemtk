package repository

import (
	"testing"

	"hivemtk-user/internal/pkg/edition"
)

func TestEditionDomesticChannelCodesReturnsCopy(t *testing.T) {
	codes := edition.DomesticChannelCodes()
	if len(codes) == 0 {
		t.Fatal("国内渠道码集合不得为空")
	}
	original := codes[0]
	codes[0] = "tampered"
	if got := edition.DomesticChannelCodes()[0]; got != original {
		t.Fatalf("DomesticChannelCodes 必须返回副本: got=%q want=%q", got, original)
	}
	if !edition.IsDomesticChannel(original) {
		t.Fatalf("调用方修改副本不得影响单一事实源: %q", original)
	}
}
