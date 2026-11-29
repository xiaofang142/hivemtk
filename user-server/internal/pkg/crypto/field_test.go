package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
)

// TestMain 在测试前设置测试 KEY（CI 环境也安全）
func TestMain(m *testing.M) {
	os.Setenv("FIELD_ENCRYPTION_KEY", "test-encryption-key-must-be-32-chars-min")

	once = sync.Once{}
	gcm = nil
	legacyGCM = nil
	initErr = nil
	m.Run()
}

func TestEncryptDecrypt_RoundTrip(t *testing.T) {
	Init()
	plaintext := "user_secret_13812345678@example.com"
	ciphertext, err := Encrypt(plaintext)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	if ciphertext == plaintext {
		t.Error("ciphertext should differ from plaintext")
	}
	if !strings.Contains(ciphertext, "==") && len(ciphertext) < 20 {
		t.Error("ciphertext should be base64 encoded and sufficiently long")
	}
	decrypted, err := Decrypt(ciphertext)
	if err != nil {
		t.Fatalf("Decrypt failed: %v", err)
	}
	if decrypted != plaintext {
		t.Errorf("round trip failed: got %q want %q", decrypted, plaintext)
	}
}

func TestEncryptEmptyString(t *testing.T) {
	Init()
	ct, err := Encrypt("")
	if err != nil {
		t.Fatalf("Encrypt empty failed: %v", err)
	}
	if ct != "" {
		t.Errorf("Encrypt empty should return empty, got %q", ct)
	}
}

func TestDecryptEmptyString(t *testing.T) {
	Init()
	pt, err := Decrypt("")
	if err != nil {
		t.Fatalf("Decrypt empty failed: %v", err)
	}
	if pt != "" {
		t.Errorf("Decrypt empty should return empty, got %q", pt)
	}
}

func TestDecryptInvalidBase64(t *testing.T) {
	Init()
	_, err := Decrypt("not-base64!@#$")
	if err == nil {
		t.Error("Decrypt invalid base64 should return error")
	}
}

func TestEncryptProducesDifferentCiphertexts(t *testing.T) {

	Init()
	plaintext := "test_plaintext_aaa"
	ct1, _ := Encrypt(plaintext)
	ct2, _ := Encrypt(plaintext)
	if ct1 == ct2 {
		t.Error("two encryptions of same plaintext should differ (nonce random)")
	}
}

func TestMaskPhone(t *testing.T) {
	cases := []struct {
		input    string
		expected string
	}{
		{"13812345678", "138****5678"},
		{"1234567", "123****4567"},
		{"12345", "****"},
		{"", "****"},
		{"12", "****"},
	}
	for _, c := range cases {
		got := MaskPhone(c.input)
		if got != c.expected {
			t.Errorf("MaskPhone(%q) = %q, want %q", c.input, got, c.expected)
		}
	}
}

func TestMaskEmail(t *testing.T) {
	cases := []struct {
		input    string
		expected string
	}{
		{"john.doe@example.com", "j**@example.com"},
		{"test@example.com", "t**@example.com"},
		{"ab@example.com", "**@example.com"},
		{"a@example.com", "**@example.com"},
		{"no-at-sign", "****"},
		{"", ""},
	}
	for _, c := range cases {
		got := MaskEmail(c.input)
		// 断言期望值而不是"与原值不同"：后者无法发现"少遮了几个字符"这类泄漏回归。
		if got != c.expected {
			t.Errorf("MaskEmail(%q) = %q, want %q", c.input, got, c.expected)
		}
	}
}

// TestLegacyCiphertextStillDecrypts F-S002-06：密钥派生改成 HKDF 之后，
// 旧格式（原始密钥前 32 字节）写下的密文必须仍然解得开，否则升级即丢数据。
func TestLegacyCiphertextStillDecrypts(t *testing.T) {
	if err := Init(); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	key := os.Getenv("FIELD_ENCRYPTION_KEY")
	block, err := aes.NewCipher([]byte(key[:32]))
	if err != nil {
		t.Fatalf("旧格式密钥构造失败: %v", err)
	}
	legacy, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("旧格式 GCM 构造失败: %v", err)
	}
	nonce := make([]byte, legacy.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		t.Fatalf("nonce 生成失败: %v", err)
	}
	const want = "legacy-plaintext@example.com"
	legacyCiphertext := base64.StdEncoding.EncodeToString(legacy.Seal(nonce, nonce, []byte(want), nil))

	got, err := Decrypt(legacyCiphertext)
	if err != nil {
		t.Fatalf("旧格式密文解不开（升级会丢存量数据）: %v", err)
	}
	if got != want {
		t.Errorf("旧格式解密 = %q, want %q", got, want)
	}

	// 反向：新写入的密文不得能被旧密钥解开，否则 HKDF 根本没生效。
	ct, err := Encrypt(want)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	raw, err := base64.StdEncoding.DecodeString(ct)
	if err != nil {
		t.Fatalf("解 base64 失败: %v", err)
	}
	if _, err := legacy.Open(nil, raw[:legacy.NonceSize()], raw[legacy.NonceSize():], nil); err == nil {
		t.Error("新密文能被旧密钥解开 ⇒ 仍在用原始密钥前 32 字节，HKDF 派生未生效")
	}
}

// TestConcurrentFirstUseSynchronizes F-S002-05：首个 Encrypt 并发进入时，
// AEAD 只能通过 sync.Once 初始化，不能在 Do 之外裸读守卫变量。
// 没有 -race 时它验证的是"并发首用全部成功"；有 -race 的 CI 会把它变成竞争探针。
func TestConcurrentFirstUseSynchronizes(t *testing.T) {
	// 本用例独占进程（同包测试不并行），重置后由首个 Do 重新初始化。
	once = sync.Once{}
	gcm = nil
	legacyGCM = nil
	initErr = nil

	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ct, err := Encrypt("concurrent-first-use")
			if err != nil {
				errs <- err
				return
			}
			if ct == "" {
				errs <- errors.New("Encrypt 返回空密文")
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("并发首次加密失败: %v", err)
	}
	// 初始化必须真的发生且只发生一次：后续解密仍可用。
	if err := Init(); err != nil {
		t.Fatalf("并发首用后 Init 失败: %v", err)
	}
}
