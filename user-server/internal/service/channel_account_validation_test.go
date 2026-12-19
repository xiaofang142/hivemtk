package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestValidateChannelAccountSaveTextLengths(t *testing.T) {
	valid := func() *dto.ChannelAccountSave {
		return &dto.ChannelAccountSave{ChannelID: 51, Name: "主账号", SelfIdentifyName: "客服", Remark: "备注"}
	}
	if err := validateChannelAccountSave(valid()); err != nil {
		t.Fatalf("valid input rejected: %v", err)
	}
	cases := []struct {
		name string
		edit func(*dto.ChannelAccountSave)
	}{
		{"name", func(in *dto.ChannelAccountSave) { in.Name = strings.Repeat("名", 101) }},
		{"self_identify_name", func(in *dto.ChannelAccountSave) { in.SelfIdentifyName = strings.Repeat("称", 101) }},
		{"remark", func(in *dto.ChannelAccountSave) { in.Remark = strings.Repeat("注", 501) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := valid()
			tc.edit(in)
			if err := validateChannelAccountSave(in); !errors.Is(err, ErrChannelAccountInvalid) {
				t.Fatalf("expected ErrChannelAccountInvalid, got %v", err)
			}
		})
	}
}

func TestChannelAccountManageUpdateRejectsOverlongFields(t *testing.T) {
	repo := &policyAccountRepository{account: &model.ChannelAccount{ID: 41, TenantID: 7, ChannelID: 51, Name: "主账号"}}
	svc := &channelAccountManageService{repo: repo}
	ctx := tenant.WithTenantID(context.Background(), 7)
	cases := []struct {
		name string
		in   *ChannelAccountManagedSave
	}{
		{"name", &ChannelAccountManagedSave{Name: validationStrPtr(strings.Repeat("名", 101))}},
		{"self_identify_name", &ChannelAccountManagedSave{SelfIdentifyName: validationStrPtr(strings.Repeat("称", 101))}},
		{"remark", &ChannelAccountManagedSave{Remark: validationStrPtr(strings.Repeat("注", 501))}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := svc.UpdateManaged(ctx, 7, 41, tc.in)
			if !errors.Is(err, ErrChannelAccountInvalid) {
				t.Fatalf("expected ErrChannelAccountInvalid, got %v", err)
			}
		})
	}
}

func validationStrPtr(v string) *string { return &v }
