package service

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"testing"
)

// 长度不足以容纳「IV + 至少一个密文块」的载荷必须返回错误，不能索引空切片 panic。
func TestDecryptFeishuEvent_ShortCiphertextRejected(t *testing.T) {
	for _, n := range []int{0, 1, 15, 16, 17, 31, 33, 47} {
		encrypted := base64.StdEncoding.EncodeToString(make([]byte, n))
		if _, err := DecryptFeishuEvent("k", encrypted); err == nil {
			t.Fatalf("长度 %d 的载荷应报错", n)
		}
	}
}

// PKCS#7 必须逐字节校验，不能只信最后一个字节。
func TestDecryptFeishuEvent_RejectsBadPKCS7(t *testing.T) {
	sum := sha256.Sum256([]byte("kdf key"))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}
	iv := bytes.Repeat([]byte{0x11}, aes.BlockSize)
	plain := bytes.Repeat([]byte{0x41}, aes.BlockSize)
	plain[aes.BlockSize-1] = 3 // 声明 3 字节填充，但前两个填充字节不是 0x03

	ct := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(ct, plain)
	encrypted := base64.StdEncoding.EncodeToString(append(append([]byte{}, iv...), ct...))

	if _, err := DecryptFeishuEvent("kdf key", encrypted); err == nil {
		t.Fatal("非法 PKCS#7 填充应报错")
	}
}

// 非官方 KDF（base64 解码 / 截断补零）产出的密文不可能被官方实现还原成原文。
func TestDecryptFeishuEvent_RejectsLegacyKDFCiphertext(t *testing.T) {
	legacyKey := []byte("test key")
	legacyKey = append(legacyKey, make([]byte, 32-len(legacyKey))...)
	block, err := aes.NewCipher(legacyKey)
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}
	iv := bytes.Repeat([]byte{0x22}, aes.BlockSize)
	plain := bytes.Repeat([]byte{0x42}, 2*aes.BlockSize)
	ct := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(ct, plain)
	encrypted := base64.StdEncoding.EncodeToString(append(append([]byte{}, iv...), ct...))

	if got, err := DecryptFeishuEvent("test key", encrypted); err == nil && bytes.Equal(got, plain) {
		t.Fatal("旧截断/补零 KDF 的密文不应被官方实现还原")
	}
}
