// Package secrets 提供基于 AES-256-GCM 的对称加密原语，落地 TL-1 决策：
//
//	启动时若未配置 MASTER_KEY（>=32 字节），InitFromEnv 返回 error；
//	cmd/api 装配层在生产环境（config.IsDevelopmentEnv()==false）据此 fail-fast 拒绝启动，
//	仅开发环境允许降级。Ready() 返回 false 时 Encrypt/Decrypt 返回 ErrMasterKeyMissing，
//	调用方需自行判断 Ready()，降级路径为明文读写（WARN 日志）。
//
// 设计要点：
//   - 使用 AEAD (GCM) 而非裸 AES，提供完整性校验。
//   - nonce 12 字节随机，前缀拼接到密文，方便持久化。
//   - 密钥由 MASTER_KEY **全量字节**经 HKDF-SHA256 派生（F-S005-08）：历史实现
//     直接截取前 32 字节，64 位 hex 密钥（`openssl rand -hex 32`）实际只有 128 bit
//     熵，运营方却以为配的是 256 bit，且第 32 字节之后的任何内容都被静默丢弃。
//     解密保留 legacy 密钥兜底（前 32 字节原样），存量 enc:v1 行继续可读。
//   - EncryptString 输出格式 `enc:v1:{base64(nonce|ciphertext)}`；解密同时接受
//     历史上的无前缀裸密文（仅当它不是合法 UTF-8 时按密文处理，见 DecryptString）。
//   - 轮换：更换 MASTER_KEY 后旧行解不开——需先用旧密钥解密再以新密钥重加密。
//     当前格式没有 key-id（`enc:v1` 内的密钥不可区分），所以轮换必须"停机/双写 +
//     全量重加密"完成；后续引入 `enc:v2:<kid>:` 才能在线轮换。这一限制是显式登记的
//     残余风险，不再是"代码悄悄只用前 32 字节"。
//   - 任意路径泄露 MASTER_KEY 即整盘作废；建议通过 secret manager 注入。
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	envMasterKey = "MASTER_KEY"
	keyLen       = 32
	nonceLen     = 12

	stringEncPrefix = "enc:v1:"
)

// ErrMasterKeyMissing 在 AEAD 未初始化时返回。调用方据此降级为明文 + WARN 日志。
var ErrMasterKeyMissing = errors.New("secrets: MASTER_KEY is missing or shorter than 32 bytes")

var (
	gcmOnce      sync.Once
	gcmAEAD      cipher.AEAD
	gcmAEADOld   cipher.AEAD // 兼容存量：MASTER_KEY 前 32 字节原样作 AES 密钥
	gcmKeySource string      // 仅记录长度，便于启动日志（不落密钥内容）
)

// deriveMasterKey 用 HKDF-SHA256 从完整 MASTER_KEY 派生 32 字节 AES 密钥。
// salt/info 做域分离：同一把部署秘密被别的子系统（JWT、文件 URL）复用时，
// 派生结果互不相同。
func deriveMasterKey(raw string) ([]byte, error) {
	key, err := hkdf.Key(sha256.New, []byte(raw), []byte("hivemtk/master-key/salt/v1"), "aes-256-gcm", keyLen)
	if err != nil {
		return nil, fmt.Errorf("secrets: hkdf derive: %w", err)
	}
	return key, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// InitFromEnv 从环境变量读取主密钥并初始化全局 AEAD。
// 空/过短/初始化失败均返回 error 但不阻止进程运行，Ready() 将返回 false。
// 进程内多次调用幂等。
//
// 密钥 = HKDF-SHA256(完整 MASTER_KEY)；同时保留"前 32 字节原样"的 legacy
// AEAD 供解密存量行（F-S005-08）。新写入一律用派生密钥。
func InitFromEnv() error {
	var initErr error
	gcmOnce.Do(func() {
		raw := os.Getenv(envMasterKey)
		if len(raw) < keyLen {
			initErr = fmt.Errorf("%w (got len=%d)", ErrMasterKeyMissing, len(raw))
			return
		}
		key, err := deriveMasterKey(raw)
		if err != nil {
			initErr = err
			return
		}
		aead, err := newGCM(key)
		if err != nil {
			initErr = fmt.Errorf("secrets: aes.NewCipher: %w", err)
			return
		}
		legacy, err := newGCM([]byte(raw)[:keyLen])
		if err != nil {
			initErr = fmt.Errorf("secrets: legacy key init: %w", err)
			return
		}
		gcmAEAD = aead
		gcmAEADOld = legacy
		gcmKeySource = fmt.Sprintf("hkdf-sha256(len=%d)", len(raw))
	})
	return initErr
}

// Ready 报告全局 AEAD 是否已就绪（MASTER_KEY 可用且初始化成功）。
func Ready() bool { return gcmAEAD != nil }

// ResetForTest 重置全局 AEAD 状态和 sync.Once，仅供单测切换不同密钥使用。
// 生产代码禁止调用。
func ResetForTest() {
	gcmOnce = sync.Once{}
	gcmAEAD = nil
	gcmAEADOld = nil
	gcmKeySource = ""
}

// Encrypt 加密任意明文。未初始化时返回 ErrMasterKeyMissing。
func Encrypt(plaintext []byte) ([]byte, error) {
	if gcmAEAD == nil {
		return nil, ErrMasterKeyMissing
	}
	nonce := make([]byte, nonceLen)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("secrets: read nonce: %w", err)
	}
	out := gcmAEAD.Seal(nil, nonce, plaintext, nil)
	full := make([]byte, 0, nonceLen+len(out))
	full = append(full, nonce...)
	full = append(full, out...)
	return full, nil
}

// Decrypt 解密；密文损坏或密钥不匹配会返回 error。
//
// 先按 HKDF 派生密钥解，失败再尝试 legacy（前 32 字节原样）密钥——
// 存量 enc:v1 行是在 HKDF 改造之前写的，必须继续可读（F-S005-08）。
func Decrypt(ciphertext []byte) ([]byte, error) {
	if gcmAEAD == nil {
		return nil, ErrMasterKeyMissing
	}
	if len(ciphertext) < nonceLen {
		return nil, errors.New("secrets: ciphertext too short")
	}
	nonce := ciphertext[:nonceLen]
	body := ciphertext[nonceLen:]
	pt, err := gcmAEAD.Open(nil, nonce, body, nil)
	if err == nil {
		return pt, nil
	}
	if gcmAEADOld != nil {
		if pt, oldErr := gcmAEADOld.Open(nil, nonce, body, nil); oldErr == nil {
			return pt, nil
		}
	}
	return nil, fmt.Errorf("secrets: gcm.Open: %w", err)
}

// EncryptString 加密封装为持久化字符串格式 `enc:v1:{base64(nonce|ciphertext)}`。
// Ready() 为 false 时返回 ("", ErrMasterKeyMissing)。
func EncryptString(s string) (string, error) {
	if !Ready() {
		return "", ErrMasterKeyMissing
	}
	out, err := Encrypt([]byte(s))
	if err != nil {
		return "", err
	}
	return stringEncPrefix + base64.StdEncoding.EncodeToString(out), nil
}

// DecryptString 识别格式并解密（F-S005-09）：
//   - `enc:v1:base64(nonce|ciphertext)`：本模块 EncryptString 的输出
//   - 无前缀、且**不是合法 UTF-8** 的历史裸密文（nonce‖ciphertext 原始字节）：
//     按密文尝试解密；解不开返回 ErrLegacyCiphertextInvalid，绝不把密文原样当明文返回
//   - 其余（合法文本）：视为明文原样返回
//
// 历史实现的 `else if IsCiphertextFormat(s)` 是上方 if 的否定，永不执行——文档
// 承诺的"无前缀双轨兼容"是假的。这里按结构（UTF-8 合法性）真正识别裸密文。
// 无法识别的历史格式：无前缀的 **base64 文本**密文（合法 UTF-8）仍只能按明文
// 透传——这类行必须在上线前用旧版本导出/重加密，属于显式登记的迁移残余。
//
// Ready() 为 false 时返回 ("", ErrMasterKeyMissing)，调用方降级为明文。
func DecryptString(s string) (string, error) {
	if !Ready() {
		return "", ErrMasterKeyMissing
	}
	if strings.HasPrefix(s, stringEncPrefix) {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, stringEncPrefix))
		if err != nil {
			return "", fmt.Errorf("secrets: decode string prefix: %w", err)
		}
		out, err := Decrypt(raw)
		if err != nil {
			return "", err
		}
		return string(out), nil
	}
	if !utf8.ValidString(s) {
		if len(s) < nonceLen+16 {
			return "", ErrLegacyCiphertextInvalid
		}
		out, err := Decrypt([]byte(s))
		if err != nil {
			return "", fmt.Errorf("%w: %v", ErrLegacyCiphertextInvalid, err)
		}
		return string(out), nil
	}
	return s, nil
}

// ErrLegacyCiphertextInvalid 无前缀的历史裸密文无法解密（密钥不符/被截断/损坏）。
// 调用方必须把它当错误处理，不能把值当明文使用。
var ErrLegacyCiphertextInvalid = errors.New("secrets: legacy unprefixed ciphertext cannot be decrypted")

// IsCiphertextFormat 判断字符串是否为本模块的持久化密文格式。
// 仅以前缀判定：无前缀的历史裸密文无法与任意文本可靠区分，必须经
// DecryptString 的结构化识别（见上）。
func IsCiphertextFormat(s string) bool {
	return strings.HasPrefix(s, stringEncPrefix)
}
