package sop

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestNewSOPTemplateService_NilDB_LeavesReposNil(t *testing.T) {
	if repository.DBReady() {
		t.Skip("全局句柄被在途测试占用，无库语义由其余 NilDB 用例覆盖")
	}
	svc := NewSOPTemplateService()
	if svc.repo != nil || svc.bindingRepo != nil {
		t.Fatalf("无库时两仓储应留 nil, got repo=%v binding=%v", svc.repo != nil, svc.bindingRepo != nil)
	}
	tpls, err := svc.MatchByIntent(context.Background(), "议价")
	if err != nil || tpls != nil {
		t.Fatalf("无库 MatchByIntent 应回空: %v %v", tpls, err)
	}
}

func TestNewSOPTemplateService_WithDB_WiresDefaultRepos(t *testing.T) {
	db := testutil.NewTestDB(t, &model.SOPTemplate{}, &model.AgentKBBinding{})
	enabledTrue := true
	if err := db.Create(&model.SOPTemplate{Intent: "议价", Stage: "中期", Template: "让利话术", Enabled: &enabledTrue}).Error; err != nil {
		t.Fatalf("seed sop template: %v", err)
	}
	svc := NewSOPTemplateService()
	if svc.repo == nil || svc.bindingRepo == nil {
		t.Fatalf("有库时两仓储都应装配, got repo=%v binding=%v", svc.repo == nil, svc.bindingRepo == nil)
	}
	tpls, err := svc.MatchByIntent(context.Background(), "议价")
	if err != nil {
		t.Fatalf("MatchByIntent: %v", err)
	}
	if len(tpls) != 1 || tpls[0].Intent != "议价" {
		t.Fatalf("应匹配到测试库模板: %+v", tpls)
	}
}
