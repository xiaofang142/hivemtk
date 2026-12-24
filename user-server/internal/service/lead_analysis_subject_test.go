package service

import (
	"encoding/json"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
)

func TestLeadAnalysisProcessArchivesCitedAuthorInsteadOfThresholdSender(t *testing.T) {
	service, judge, database, ctx := cycleServiceFixture(t, &model.Customer{}, &model.Clue{}, &model.LeadNotifyOutbox{})
	service.custRepo = repository.NewCustomerRepository()
	service.clueRepo = repository.NewClueRepositoryWithDB(database)
	service.notifier = &cycleDurableNotifier{repo: repository.NewLeadNotifyRepository(database)}
	judge.result = &LeadJudgement{IsLead: true, IntentScore: 90, Summary: "采购设备", Reason: "原文明确采购", LeadRole: "demand",
		EvidenceMsgIDs: model.JSONStrings{"hub:1"}, ScoreRubricVersion: leadTwoLayerRubricVersion}
	first := cycleServiceMessage(t, database, ctx, 1, true)
	second := cycleServiceMessage(t, database, ctx, 2, true)
	require.NoError(t, service.processCycle(ctx, first))
	require.NoError(t, service.processCycle(ctx, second))
	var customer model.Customer
	require.NoError(t, database.WithContext(ctx).First(&customer).Error)
	require.Equal(t, leadMiningUnifiedIDFor(first.GroupCode, "91", first.SenderID), customer.UnifiedID)
	require.Equal(t, first.MsgID, customer.SourceMessageID)
	var clue model.Clue
	require.NoError(t, database.WithContext(ctx).First(&clue).Error)
	require.Equal(t, "1", clue.MessageID)
	require.Equal(t, customer.ID, clue.CustomerID)
	var record model.LeadMiningJudgement
	require.NoError(t, database.WithContext(ctx).First(&record).Error)
	require.Equal(t, first.SenderID, record.SenderID)
	require.Equal(t, first.MsgID, record.MessageID)
	var cycle model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).First(&cycle).Error)
	var frozen leadCycleResult
	require.NoError(t, json.Unmarshal([]byte(cycle.ResultJSON), &frozen))
	require.Equal(t, second.ID, frozen.Hub.ID)
	var notification model.LeadNotifyOutbox
	require.NoError(t, database.WithContext(ctx).First(&notification).Error)
	require.Equal(t, customer.ID, notification.CustomerID)
}

func TestLeadAnalysisProcessDoesNotAssignAmbiguousGroupEvidenceToThresholdSender(t *testing.T) {
	service, judge, database, ctx := cycleServiceFixture(t, &model.Customer{}, &model.Clue{}, &model.LeadNotifyOutbox{})
	service.custRepo = repository.NewCustomerRepository()
	service.clueRepo = repository.NewClueRepositoryWithDB(database)
	service.notifier = &cycleDurableNotifier{repo: repository.NewLeadNotifyRepository(database)}
	judge.result = &LeadJudgement{IsLead: true, IntentScore: 90, Summary: "多人讨论采购设备", Reason: "多人采购需求", LeadRole: "demand",
		EvidenceMsgIDs: model.JSONStrings{"hub:1", "hub:2"}, ScoreRubricVersion: leadTwoLayerRubricVersion}
	require.NoError(t, service.processCycle(ctx, cycleServiceMessage(t, database, ctx, 1, true)))
	require.NoError(t, service.processCycle(ctx, cycleServiceMessage(t, database, ctx, 2, true)))
	for _, entity := range []any{&model.Customer{}, &model.Clue{}, &model.LeadNotifyOutbox{}} {
		var count int64
		require.NoError(t, database.WithContext(ctx).Model(entity).Count(&count).Error)
		require.Zero(t, count)
	}
	var record model.LeadMiningJudgement
	require.NoError(t, database.WithContext(ctx).First(&record).Error)
	require.Empty(t, record.SenderID)
	var result LeadJudgement
	require.NoError(t, json.Unmarshal([]byte(record.ResultJSON), &result))
	require.Contains(t, result.MissingInfo, "subject")
	var cycle model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).First(&cycle).Error)
	require.Equal(t, "completed", cycle.Status)
}

func TestLeadCycleSubjectRequiresOneIncomingEvidenceAuthor(t *testing.T) {
	first := model.MessageHub{ID: 1, MsgID: "source-1", SenderID: "buyer", Direction: "inbound"}
	second := model.MessageHub{ID: 2, MsgID: "source-2", SenderID: "buyer", Direction: "inbound"}
	anchor := model.MessageHub{ID: 3, MsgID: "source-3", SenderID: "observer", Direction: "inbound", IsGroup: true}
	for _, testCase := range []struct {
		name       string
		references model.JSONStrings
		messages   []model.MessageHub
		wantID     uint
	}{
		{name: "latest cited message from one author", references: model.JSONStrings{"hub:2", "source-1"}, messages: []model.MessageHub{first, second}, wantID: 2},
		{name: "missing cited message", references: model.JSONStrings{"hub:9"}, messages: []model.MessageHub{first}},
		{name: "missing evidence", messages: []model.MessageHub{first}},
		{name: "multiple authors", references: model.JSONStrings{"hub:1", "hub:3"}, messages: []model.MessageHub{first, anchor}},
		{name: "outgoing evidence", references: model.JSONStrings{"hub:1"}, messages: []model.MessageHub{{ID: 1, SenderID: "buyer", Direction: "outbound"}}},
		{name: "AI reply evidence", references: model.JSONStrings{"hub:1"}, messages: []model.MessageHub{{ID: 1, SenderID: "buyer", Direction: "inbound", IsAIReply: true}}},
		{name: "unnamed sender", references: model.JSONStrings{"hub:1"}, messages: []model.MessageHub{{ID: 1, Direction: "inbound"}}},
		{name: "ambiguous original message ID", references: model.JSONStrings{"shared"}, messages: []model.MessageHub{{ID: 1, MsgID: "shared", SenderID: "buyer", Direction: "inbound"}, {ID: 2, MsgID: "shared", SenderID: "observer", Direction: "inbound"}}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			result := leadCycleResult{Hub: anchor, Judgement: &LeadJudgement{IsLead: true, ScoreRubricVersion: leadTwoLayerRubricVersion, EvidenceMsgIDs: testCase.references},
				Context: &LeadJudgeContext{Evidence: &LeadEvidenceSnapshot{Messages: testCase.messages}}}
			encoded, err := json.Marshal(result)
			require.NoError(t, err)
			var restored leadCycleResult
			require.NoError(t, json.Unmarshal(encoded, &restored))
			subject := leadCycleSubject(restored)
			if testCase.wantID == 0 {
				require.Nil(t, subject)
			} else {
				require.NotNil(t, subject)
				require.Equal(t, testCase.wantID, subject.ID)
			}
			require.Equal(t, anchor, restored.Hub)
		})
	}
}
