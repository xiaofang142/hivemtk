package service

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateCRMCustomerContact(t *testing.T) {
	if err := validateCRMCustomerContact("张三", "13800138000", "zhangsan@example.com"); err != nil {
		t.Fatalf("valid contact rejected: %v", err)
	}
	if err := validateCRMCustomerContact("", "", ""); err != nil {
		t.Fatalf("empty optional fields rejected: %v", err)
	}
	cases := []struct {
		name  string
		cname string
		phone string
		email string
	}{
		{"name too long", strings.Repeat("名", 101), "", ""},
		{"phone too long", "", strings.Repeat("1", 21), ""},
		{"email too long", "", "", strings.Repeat("a", 89) + "@example.com"},
		{"invalid email", "", "", "@example.invalid"},
		{"display name email", "", "", "张三 <zhangsan@example.com>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateCRMCustomerContact(tc.cname, tc.phone, tc.email); !errors.Is(err, ErrCRMResourceInput) {
				t.Fatalf("expected ErrCRMResourceInput, got %v", err)
			}
		})
	}
}
