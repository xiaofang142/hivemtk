package wecombot

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func TestWeComCSChallengeWith32BytePaddingBlock(t *testing.T) {
	key := base64.RawStdEncoding.EncodeToString(bytes.Repeat([]byte{3}, 32))
	const challenge = "qmdtEox026/stWUtIY0yLF2nSeXrn0pU4AQPdr0cguLzNt8o3qZpUKH1pEPzlynxf1R2VnHczttKQJQqo0mxvw=="
	plain, err := DecryptWithReceiveID(key, "corp", challenge)
	if err != nil || string(plain) != "challenge%42" {
		t.Fatalf("企微 32 字节填充分组的回调解密失败 %v", err)
	}
	if _, err := DecryptWithReceiveID(key, "other", challenge); err == nil {
		t.Fatal("回调企业不匹配")
	}
}
