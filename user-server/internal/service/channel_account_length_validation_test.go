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
	channels := newMemChannelRepo()
	channels.byID[3] = &model.Channel{ID: 3, TenantID: 7, Code: "custom"}
	svc := &channelAccountService{repo: &policyAccountRepository{}, channels: NewChannelMasterServiceWithRepo(channels)}

	_, err := svc.Create(context.Background(), 7, &dto.ChannelAccountSave{ChannelID: 3, Name: strings.Repeat("名", 101)})
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, ErrChannelAccountInvalid) {
		t.Fatalf("expected ErrChannelAccountInvalid, got %v", err)
	}

	_, err = svc.Create(context.Background(), 7, &dto.ChannelAccountSave{ChannelID: 3, Name: "ok", SelfIdentifyName: strings.Repeat("标", 101)})
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, ErrChannelAccountInvalid) {
		t.Fatalf("expected ErrChannelAccountInvalid, got %v", err)
	}
}

func TestChannelAccountUpdateRejectsLongNameAndSelfIdentifyName(t *testing.T) {
	repo := &policyAccountRepository{account: &model.ChannelAccount{ID: 41, TenantID: 7, ChannelID: 3, Name: "old"}}
	channels := newMemChannelRepo()
	channels.byID[3] = &model.Channel{ID: 3, TenantID: 7, Code: "custom"}
	svc := &channelAccountService{repo: repo, channels: NewChannelMasterServiceWithRepo(channels)}

	err := svc.Update(context.Background(), 7, 41, &dto.ChannelAccountSave{ChannelID: 3, Name: strings.Repeat("名", 101)})
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, ErrChannelAccountInvalid) {
		t.Fatalf("expected ErrChannelAccountInvalid, got %v", err)
	}

	err = svc.Update(context.Background(), 7, 41, &dto.ChannelAccountSave{ChannelID: 3, Name: "ok", SelfIdentifyName: strings.Repeat("标", 101)})
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, ErrChannelAccountInvalid) {
		t.Fatalf("expected ErrChannelAccountInvalid, got %v", err)
	}
}
