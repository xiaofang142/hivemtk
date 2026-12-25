package model

import (
	"testing"
	"time"
)

func TestAdapterAccount_TableName(t *testing.T) {
	account := &AdapterAccount{}
	tableName := account.TableName()
	if tableName != "adapter_accounts" {
		t.Errorf("Expected table name 'adapter_accounts', got %s", tableName)
	}
}

func TestAdapterAccount_BasicFields(t *testing.T) {
	now := time.Now()
	expires := now.Add(time.Hour)

	account := &AdapterAccount{
		ID:           1,
		CorpID:       "ww123456",
		CorpSecret:   "secret_abc123",
		AgentID:      100,
		AgentSecret:  "agent_secret",
		AccessToken:  "access_token_123",
		TokenExpires: &expires,
		Status:       1,
		LastSyncAt:   &now,
	}

	if account.ID != 1 {
		t.Errorf("Expected ID 1, got %d", account.ID)
	}
	if account.CorpID != "ww123456" {
		t.Errorf("Expected CorpID 'ww123456', got %s", account.CorpID)
	}
	if account.AgentID != 100 {
		t.Errorf("Expected AgentID 100, got %d", account.AgentID)
	}
	if account.Status != 1 {
		t.Errorf("Expected Status 1, got %d", account.Status)
	}
}

func TestAdapterAccount_StatusValues(t *testing.T) {
	statuses := []int{0, 1}

	for _, status := range statuses {
		account := &AdapterAccount{
			Status: status,
		}
		if account.Status != status {
			t.Errorf("Expected Status %d, got %d", status, account.Status)
		}
	}
}
