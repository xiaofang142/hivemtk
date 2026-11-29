package service

import (
	"errors"
	"testing"
)

// F-S002-cross 回归：加密失败不得把明文当"降级结果"落库。
func TestEncryptCredentialsFailsClosed(t *testing.T) {
	orig := platformCredentialEncrypt
	t.Cleanup(func() { platformCredentialEncrypt = orig })
	platformCredentialEncrypt = func(string) (string, error) {
		return "", errors.New("encryption key missing")
	}

	got, err := encryptCredentials("platform-secret")
	if err == nil {
		t.Fatal("expected error when encryption fails")
	}
	if got != "" {
		t.Fatalf("encryption failure must not return plaintext, got %q", got)
	}

	platformCredentialEncrypt = func(plain string) (string, error) { return "enc:v1:" + plain, nil }
	enc, err := encryptCredentials("platform-secret")
	if err != nil || enc != "enc:v1:platform-secret" {
		t.Fatalf("success path = (%q,%v)", enc, err)
	}
}
