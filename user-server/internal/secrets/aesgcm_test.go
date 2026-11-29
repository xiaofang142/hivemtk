package secrets

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"unicode/utf8"
)

func syncOnceReset() sync.Once { return sync.Once{} }

func resetGlobals() {
	gcmOnce = syncOnceReset()
	gcmAEAD = nil
	gcmAEADOld = nil
	gcmKeySource = ""
}

func TestRoundTrip(t *testing.T) {
	resetGlobals()
	os.Setenv(envMasterKey, strings.Repeat("a", keyLen))
	if err := InitFromEnv(); err != nil {
		t.Fatalf("init: %v", err)
	}
	if !Ready() {
		t.Fatalf("expected Ready after init")
	}
	ct, err := EncryptString("hello-world")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if !IsCiphertextFormat(ct) {
		t.Fatalf("ciphertext format check failed: len=%d", len(ct))
	}
	pt, err := DecryptString(ct)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if pt != "hello-world" {
		t.Fatalf("round trip mismatch: %s", pt)
	}
}

func TestInitMissing(t *testing.T) {

	resetGlobals()
	os.Setenv(envMasterKey, "short")
	if err := InitFromEnv(); err == nil {
		t.Fatalf("expected ErrMasterKeyMissing")
	}
	if Ready() {
		t.Fatalf("expected NOT Ready after fail")
	}
	if _, err := EncryptString("x"); err == nil {
		t.Fatalf("Encrypt should fail when not Ready")
	}
	_ = atomic.LoadInt32
}

func TestInitWrongKeyThenRightKey(t *testing.T) {
	resetGlobals()
	os.Setenv(envMasterKey, "short")
	_ = InitFromEnv()
	resetGlobals()
	os.Setenv(envMasterKey, strings.Repeat("z", keyLen))
	if err := InitFromEnv(); err != nil {
		t.Fatalf("init with proper key failed: %v", err)
	}
	ct, err := EncryptString("ok")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if pt, _ := DecryptString(ct); pt != "ok" {
		t.Fatalf("decrypt mismatch")
	}
}

func TestTamperRejected(t *testing.T) {
	resetGlobals()
	os.Setenv(envMasterKey, strings.Repeat("k", keyLen))
	if err := InitFromEnv(); err != nil {
		t.Fatalf("init: %v", err)
	}
	ct, err := EncryptString("xyz")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	// 篡改 base64 **内层**的密文末字节：历史用例翻转的是 `enc:v1:` 字符串本身，
	// 在 nonce/格式校验就失败，GCM tag 根本没参与（假绿，F-S005-24）。
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(ct, stringEncPrefix))
	if err != nil {
		t.Fatalf("decode ciphertext: %v", err)
	}
	raw[len(raw)-1] ^= 0x01
	if _, err := Decrypt(raw); err == nil {
		t.Fatalf("expected tamper rejection at GCM tag")
	}
	if _, err := DecryptString(stringEncPrefix + base64.StdEncoding.EncodeToString(raw)); err == nil {
		t.Fatalf("DecryptString must reject tampered GCM ciphertext")
	}
}

// F-S005-08 回归：两把只在第 32 字节之后不同的 MASTER_KEY 必须派生不同密钥。
// 历史实现 `[]byte(raw)[:32]` 会让这两把密钥完全等价（后 32 字节的熵被丢弃）。
func TestMasterKeyUsesFullEntropy(t *testing.T) {
	base := strings.Repeat("a", keyLen)
	cases := []string{base + strings.Repeat("b", keyLen), base + strings.Repeat("c", keyLen)}
	var cts []string
	for _, secret := range cases {
		resetGlobals()
		os.Setenv(envMasterKey, secret)
		if err := InitFromEnv(); err != nil {
			t.Fatalf("init: %v", err)
		}
		ct, err := EncryptString("same-plaintext")
		if err != nil {
			t.Fatalf("encrypt: %v", err)
		}
		cts = append(cts, ct)
	}
	// 解密交叉验证：密钥 A 的密文用密钥 B 必须解不开。
	resetGlobals()
	os.Setenv(envMasterKey, cases[0])
	if err := InitFromEnv(); err != nil {
		t.Fatal(err)
	}
	if _, err := DecryptString(cts[1]); err == nil {
		t.Fatal("第 32 字节之后的密钥差异被忽略：两把不同 MASTER_KEY 可互相解密")
	}
}

// F-S005-08 兼容回归：HKDF 改造前写下的 enc:v1 行（前 32 字节原样作密钥）必须仍可读。
func TestLegacyTruncatedKeyStillDecrypts(t *testing.T) {
	secret := strings.Repeat("L", keyLen) + "-tail-entropy"
	legacyKey := []byte(secret)[:keyLen]
	block, err := aes.NewCipher(legacyKey)
	if err != nil {
		t.Fatal(err)
	}
	oldAEAD, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, nonceLen)
	if _, err := rand.Read(nonce); err != nil {
		t.Fatal(err)
	}
	raw := append(nonce, oldAEAD.Seal(nil, nonce, []byte("legacy-secret"), nil)...)
	stored := stringEncPrefix + base64.StdEncoding.EncodeToString(raw)

	resetGlobals()
	os.Setenv(envMasterKey, secret)
	if err := InitFromEnv(); err != nil {
		t.Fatalf("init: %v", err)
	}
	pt, err := DecryptString(stored)
	if err != nil || pt != "legacy-secret" {
		t.Fatalf("legacy enc:v1 row must stay readable, got (%q,%v)", pt, err)
	}
}

func TestNonceUniqueness(t *testing.T) {
	resetGlobals()
	os.Setenv(envMasterKey, strings.Repeat("k", keyLen))
	if err := InitFromEnv(); err != nil {
		t.Fatalf("init: %v", err)
	}
	a, _ := EncryptString("repeat")
	b, _ := EncryptString("repeat")
	if bytes.Equal([]byte(a), []byte(b)) {
		t.Fatalf("expected unique ciphertext for same plaintext")
	}
}

// F-S005-09 回归：无前缀的裸密文（nonce‖ciphertext）必须被**解密**，不能当明文返回；
// 解不开时要给出显式错误，而不是把密文交给调用方当凭据用。
func TestDecryptStringLegacyUnprefixedCiphertext(t *testing.T) {
	resetGlobals()
	os.Setenv(envMasterKey, strings.Repeat("u", keyLen))
	if err := InitFromEnv(); err != nil {
		t.Fatal(err)
	}
	raw, err := Encrypt([]byte("legacy-plain"))
	if err != nil {
		t.Fatal(err)
	}
	// 确保样本确实不是合法 UTF-8（随机密文几乎必然如此；这里显式兜底。
	if utf8.Valid(raw) {
		t.Skip("random ciphertext happened to be valid UTF-8")
	}
	pt, err := DecryptString(string(raw))
	if err != nil || pt != "legacy-plain" {
		t.Fatalf("legacy unprefixed ciphertext = (%q,%v), want decrypt", pt, err)
	}

	bad := make([]byte, nonceLen+16)
	for i := range bad {
		bad[i] = 0xFF
	}
	if _, err := DecryptString(string(bad)); !errors.Is(err, ErrLegacyCiphertextInvalid) {
		t.Fatalf("unreadable legacy ciphertext must return ErrLegacyCiphertextInvalid, got %v", err)
	}

	// 普通文本凭据必须原样透传（不能因为长度像密文就报错）。
	if got, err := DecryptString("sk-live-0123456789abcdef0123456789abcdef"); err != nil || got == "" {
		t.Fatalf("plaintext must pass through, got (%q,%v)", got, err)
	}
}
