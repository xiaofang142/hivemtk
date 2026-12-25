package model

import (
	"testing"
)

func TestCustomerAndClueBeforeSaveNormalizeSourceChannel(t *testing.T) {
	customer := &Customer{SourceChannel: " XHS "}
	if err := customer.BeforeSave(nil); err != nil || customer.SourceChannel != "xiaohongshu" {
		t.Fatalf("customer source channel=%q err=%v", customer.SourceChannel, err)
	}
	clue := &Clue{SourceChannel: "wecom_cs"}
	if err := clue.BeforeSave(nil); err != nil || clue.SourceChannel != "wecom" {
		t.Fatalf("clue source channel=%q err=%v", clue.SourceChannel, err)
	}
	var nilCustomer *Customer
	if err := nilCustomer.BeforeSave(nil); err != nil {
		t.Fatalf("nil customer hook: %v", err)
	}
	var nilClue *Clue
	if err := nilClue.BeforeSave(nil); err != nil {
		t.Fatalf("nil clue hook: %v", err)
	}
	empty := &Customer{SourceChannel: ""}
	if err := empty.BeforeSave(nil); err != nil || empty.SourceChannel != "" {
		t.Fatalf("empty source channel must stay empty: %q err=%v", empty.SourceChannel, err)
	}
}
