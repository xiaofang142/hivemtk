package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"sync"
)

// 密钥派生（审计 F-S002-06）：旧实现把 FIELD_ENCRYPTION_KEY 原样截前 32 字节当
// AES 密钥，超过 32 字节的部分被静默丢掉（64 个 hex 字符实际只有前 16 个解码字
// 节参与密钥，看着像 256 位其实 128 位），且任何 ≥32 字节的口令都能直接当密钥。
// 现在对**完整**密钥材料做 HKDF-SHA256 派生；旧密文仍可解 —— 见 legacyGCM。
const (
	hkdfSalt = "hivemtk:field-encryption:v1"
	hkdfInfo = "aes-256-gcm"
)

var (
	// gcm 是现行 AEAD：密钥 = HKDF-SHA256(完整 FIELD_ENCRYPTION_KEY)。
	gcm cipher.AEAD
	// legacyGCM 是旧格式 AEAD：密钥 = FIELD_ENCRYPTION_KEY[:32]。只用于解密
	// 存量密文（新写入一律走 gcm），这样无需一次性重加密全表即可上线。
	legacyGCM cipher.AEAD
	once      sync.Once
	initErr   error
	keySource = "FIELD_ENCRYPTION_KEY"
)

// Init 初始化全局 AEAD（从环境变量读密钥）。
//
// 失败会被 sync.Once 锁存到进程结束（与旧行为一致）：密钥是启动期配置，
// 运行中变更环境变量本就不是受支持的轮换方式。
func Init() error {
	_, err := loadAEAD()
	return err
}

// loadAEAD 返回现行 AEAD。
//
// 关键点（审计 F-S002-05）：对 once 守卫的全局变量只能在 once.Do 返回**之后**
// 读 —— sync.Once 的 happens-before 只对 Do 的调用者成立，`if gcm == nil` 这种
// Do 之外的预检查与首次写入构成数据竞争。这里统一走 loadAEAD，不再有裸读。
func loadAEAD() (cipher.AEAD, error) {
	once.Do(func() {
		key := os.Getenv(keySource)
		if len(key) < 32 {
			initErr = errors.New("FIELD_ENCRYPTION_KEY must be >= 32 bytes")
			return
		}

		derived, err := hkdf.Key(sha256.New, []byte(key), []byte(hkdfSalt), hkdfInfo, 32)
		if err != nil {
			initErr = err
			return
		}
		block, err := aes.NewCipher(derived)
		if err != nil {
			initErr = err
			return
		}
		gcm, err = cipher.NewGCM(block)
		if err != nil {
			initErr = err
			return
		}

		// 旧格式兼容：原实现直接拿原始密钥前 32 字节。只读不写。
		legacyBlock, legacyErr := aes.NewCipher([]byte(key[:32]))
		if legacyErr != nil {
			// 现行密钥可用即可服务；旧密文解密会退化成"解不开"，不影响新写入。
			return
		}
		legacyGCM, _ = cipher.NewGCM(legacyBlock)
	})
	if initErr != nil {
		return nil, initErr
	}
	return gcm, nil
}

// Encrypt 加密明文为 base64 字符串（nonce || ciphertext）
func Encrypt(plaintext string) (string, error) {
	aead, err := loadAEAD()
	if err != nil {
		return "", err
	}
	if plaintext == "" {
		return "", nil
	}

	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}

	ciphertext := aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

// Decrypt 解密 base64 字符串为明文。
//
// 先按现行 HKDF 密钥解；失败再按旧格式密钥试一次（GCM 的认证标签保证
// "试错"不会把错误密钥解出的随机字节当明文返回）。两者都失败才报错。
func Decrypt(ciphertextBase64 string) (string, error) {
	aead, err := loadAEAD()
	if err != nil {
		return "", err
	}
	if ciphertextBase64 == "" {
		return "", nil
	}

	ciphertext, err := base64.StdEncoding.DecodeString(ciphertextBase64)
	if err != nil {
		return "", err
	}

	nonceSize := aead.NonceSize()
	if len(ciphertext) < nonceSize {
		return "", errors.New("ciphertext too short")
	}

	nonce, body := ciphertext[:nonceSize], ciphertext[nonceSize:]
	plaintext, openErr := aead.Open(nil, nonce, body, nil)
	if openErr == nil {
		return string(plaintext), nil
	}
	if legacyGCM != nil && legacyGCM.NonceSize() == nonceSize {
		if plaintext, legacyErr := legacyGCM.Open(nil, nonce, body, nil); legacyErr == nil {
			return string(plaintext), nil
		}
	}
	return "", openErr
}

func MaskPhone(phone string) string {
	if len(phone) < 7 {
		return "****"
	}
	return phone[:3] + "****" + phone[len(phone)-4:]
}

// MaskEmail 脱敏邮箱：保留本地部分首字符与完整域名。
// 例：test@example.com → t**@example.com；john.doe@example.com → j**@example.com
// 本地部分 ≤2 字符时首字符本身也会泄露一半信息，故整体隐去为 **@域名。
func MaskEmail(email string) string {
	if email == "" {
		return ""
	}
	at := -1
	for i, c := range email {
		if c == '@' {
			at = i
			break
		}
	}
	if at < 1 {
		return "****"
	}
	if at <= 2 {
		return "**" + email[at:]
	}
	return email[:1] + "**" + email[at:]
}
