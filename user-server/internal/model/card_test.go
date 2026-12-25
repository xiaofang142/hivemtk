package model

import (
	"errors"
	"testing"

	"gorm.io/gorm"
)

func TestCard_TableNamesAndPlatformFailClosed(t *testing.T) {
	if got := (Card{}).TableName(); got != "cards" {
		t.Fatalf("card table=%q want cards", got)
	}
	if got := (CardActivity{}).TableName(); got != "card_activities" {
		t.Fatalf("card activity table=%q want card_activities", got)
	}
	if err := (&Card{}).BeforeCreate(&gorm.DB{}); !errors.Is(err, ErrCardPlatformRequired) {
		t.Fatalf("card without platform err=%v want ErrCardPlatformRequired", err)
	}
	if err := (&CardActivity{}).BeforeCreate(&gorm.DB{}); !errors.Is(err, ErrCardPlatformRequired) {
		t.Fatalf("activity without platform err=%v want ErrCardPlatformRequired", err)
	}
}
