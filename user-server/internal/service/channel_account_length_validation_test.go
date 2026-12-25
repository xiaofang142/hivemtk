package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
)

func TestChannelAccountCreateRejectsLongNameAndSelfIdentifyName(t *testing.T) {
	svc := &channelAccountService{repo: &policyAccountRepository{}, groups: fixedAccountGroupStub{code: "custom"}}

	_, err := svc.Create(context.Background(), 7, &dto.ChannelAccountSave{GroupCode: "custom", Name: strings.Repeat("名", 101)})
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, ErrChannelAccountInvalid) {
		t.Fatalf("expected ErrChannelAccountInvalid, got %v", err)
	}

	_, err = svc.Create(context.Background(), 7, &dto.ChannelAccountSave{GroupCode: "custom", Name: "ok", SelfIdentifyName: strings.Repeat("标", 101)})
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, ErrChannelAccountInvalid) {
		t.Fatalf("expected ErrChannelAccountInvalid, got %v", err)
	}
}

func TestChannelAccountUpdateRejectsLongNameAndSelfIdentifyName(t *testing.T) {
	repo := &policyAccountRepository{account: &model.ChannelAccount{ID: 41, TenantID: 7, Name: "old"}}
	svc := &channelAccountService{repo: repo, groups: fixedAccountGroupStub{code: "custom"}}

	err := svc.Update(context.Background(), 7, 41, &dto.ChannelAccountSave{GroupCode: "custom", Name: strings.Repeat("名", 101)})
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, ErrChannelAccountInvalid) {
		t.Fatalf("expected ErrChannelAccountInvalid, got %v", err)
	}

	err = svc.Update(context.Background(), 7, 41, &dto.ChannelAccountSave{GroupCode: "custom", Name: "ok", SelfIdentifyName: strings.Repeat("标", 101)})
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, ErrChannelAccountInvalid) {
		t.Fatalf("expected ErrChannelAccountInvalid, got %v", err)
	}
}
