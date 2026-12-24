package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
)

type evidenceJudgementStore struct {
	repository.LeadMiningJudgementRepository
	parent *model.LeadMiningJudgement
}

func (store evidenceJudgementStore) GetByID(context.Context, string) (*model.LeadMiningJudgement, error) {
	return store.parent, nil
}

type evidenceHitStore struct {
	repository.LeadMiningHitRepository
	rows []model.LeadMiningHit
	err  error
}

func (store evidenceHitStore) ListByJudgement(context.Context, string) ([]model.LeadMiningHit, error) {
	return store.rows, store.err
}

func TestLeadEvidenceScoped_FrozenHitsFollowParent(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	parent := &model.LeadMiningJudgement{TenantID: 7, JudgementID: "qa", GroupCode: "qq", AccountID: "41", ChannelAccountID: 41}
	snapshot := LeadJudgeContext{JudgementID: "qa", GroupCode: "qq", AccountID: "41", ChannelAccountID: 41,
		Hits: []model.LeadMiningHit{{Type: "keyword", Complete: true, EvidenceMessageIDs: model.JSONStrings{"source"}}, {Type: "semantic", Degraded: true}}}
	encoded, err := json.Marshal(snapshot)
	require.NoError(t, err)
	parent.ContextJSON = string(encoded)
	evidence := LeadEvidenceService{hits: evidenceHitStore{}, judgements: evidenceJudgementStore{parent: parent}}
	allowed := CustomerDataScope{RestrictedAccounts: true, AccountIDs: []string{"41"}}
	for _, scope := range []CustomerDataScope{allowed, {AllAccounts: true}} {
		hits, err := evidence.HitsScoped(ctx, "qa", scope)
		require.NoError(t, err)
		require.Len(t, hits, 2)
		require.Equal(t, uint(7), hits[0].TenantID)
		require.Equal(t, "qa", hits[1].JudgementID)
		require.Equal(t, model.JSONStrings{"source"}, hits[0].EvidenceMessageIDs)
		require.True(t, hits[0].Complete)
		require.True(t, hits[1].Degraded)
	}
	independent := []model.LeadMiningHit{{TenantID: 7, JudgementID: "qa", ID: 42, Type: "rule"}}
	evidence.hits = evidenceHitStore{rows: independent}
	hits, err := evidence.HitsScoped(ctx, "qa", allowed)
	require.NoError(t, err)
	require.Equal(t, independent, hits)
	readErr := errors.New("hit store unavailable")
	evidence.hits = evidenceHitStore{err: readErr}
	hits, err = evidence.HitsScoped(ctx, "qa", allowed)
	require.ErrorIs(t, err, readErr)
	require.Empty(t, hits)
}

func TestLeadEvidenceScoped_RejectsUnrelatedEvidence(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	admin := CustomerDataScope{AllAccounts: true}
	parent := &model.LeadMiningJudgement{TenantID: 7, JudgementID: "qa", GroupCode: "qq", AccountID: "41", ChannelAccountID: 41}
	evidence := LeadEvidenceService{hits: evidenceHitStore{}, judgements: evidenceJudgementStore{parent: parent}}
	for _, wrong := range []string{
		`{"JudgementID":"other","Platform":"qq","AccountID":"41","ChannelAccountID":41,"Hits":[{}]}`,
		`{"JudgementID":"qa","Platform":"qq","AccountID":"42","ChannelAccountID":41,"Hits":[{}]}`,
		`{"JudgementID":"qa","Platform":"qq","AccountID":"41","ChannelAccountID":42,"Hits":[{}]}`,
		`{"JudgementID":"qa","Platform":"qq","AccountID":"41","ChannelAccountID":41,"Hits":[{}, {"tenant_id":9}]}`,
		`{"JudgementID":"qa","Platform":"qq","AccountID":"41","ChannelAccountID":41,"Hits":[{"judgement_id":"other"}]}`,
	} {
		parent.ContextJSON = wrong
		hits, err := evidence.HitsScoped(ctx, "qa", admin)
		require.ErrorIs(t, err, ErrCRMCustomerForbidden)
		require.Empty(t, hits)
	}
	parent.ContextJSON = "{}"
	evidence.hits = evidenceHitStore{rows: []model.LeadMiningHit{{TenantID: 7, JudgementID: "qa"}}}
	for _, request := range []struct {
		ctx   context.Context
		id    string
		scope CustomerDataScope
	}{
		{context.Background(), "qa", admin},
		{tenant.WithTenantID(ctx, 9), "qa", admin},
		{ctx, "other", admin},
		{ctx, "qa", CustomerDataScope{RestrictedAccounts: true}},
		{ctx, "qa", CustomerDataScope{RestrictedAccounts: true, AccountIDs: []string{"42"}}},
	} {
		hits, err := evidence.HitsScoped(request.ctx, request.id, request.scope)
		require.Error(t, err)
		require.Empty(t, hits)
	}
}
