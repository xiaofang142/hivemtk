package app

import (
	"context"
	"testing"

	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
)

func TestEditionRuntimeFollowsMerchantAfterStartup(t *testing.T) {
	previous, confirmed := edition.Current(), edition.Confirmed()
	t.Cleanup(func() {
		edition.ResetLocalSettingResolverForTest()
		edition.ResetTenantResolverForTest()
		if confirmed {
			edition.ResetForTest(previous)
		} else {
			edition.ResetUnconfirmedForTest()
		}
	})
	obsolete := func(context.Context) (string, bool) { return edition.TypeCustom, true }
	edition.SetTenantResolver(obsolete)
	edition.SetLocalSettingResolver(obsolete)
	InitEditionRuntime()
	ctx := tenant.WithTenantID(context.Background(), 18)
	edition.SetCurrent(edition.TypeOpensource)
	if edition.AllowsContext(ctx, edition.FeatureDomesticChannels) {
		t.Fatal("历史本地版本不应覆盖平台开源版")
	}
	edition.SetCurrent(edition.TypeCustom)
	if !edition.AllowsContext(ctx, edition.FeatureDomesticChannels) {
		t.Fatal("平台修改商户版本后应生效")
	}
}
