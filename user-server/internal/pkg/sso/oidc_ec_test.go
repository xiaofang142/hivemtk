package sso

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"testing"
)

// 三条已支持曲线的规范坐标必须往返一致，合法签名通过、篡改消息拒绝。
func TestJWKToEC_CanonicalCoordinates(t *testing.T) {
	for _, name := range []string{"P-256", "P-384", "P-521"} {
		t.Run(name, func(t *testing.T) {
			curve, err := curveFromName(name)
			if err != nil {
				t.Fatalf("准备曲线失败: %v", err)
			}
			priv, err := ecdsa.GenerateKey(curve, rand.Reader)
			if err != nil {
				t.Fatalf("生成密钥失败: %v", err)
			}
			encoded, err := priv.PublicKey.Bytes()
			if err != nil {
				t.Fatalf("编码公钥失败: %v", err)
			}
			size := (len(encoded) - 1) / 2
			jwk := JWK{Kty: "EC", Crv: name,
				X: base64.RawURLEncoding.EncodeToString(encoded[1 : 1+size]),
				Y: base64.RawURLEncoding.EncodeToString(encoded[1+size:]),
			}
			pub, err := jwkToEC(jwk)
			if err != nil {
				t.Fatalf("规范坐标应通过: %v", err)
			}
			got, err := pub.Bytes()
			if err != nil || !bytes.Equal(got, encoded) {
				t.Fatalf("公钥往返不一致: err=%v", err)
			}
			digest := sha256.Sum256([]byte("oidc-boundary"))
			sig, err := ecdsa.SignASN1(rand.Reader, priv, digest[:])
			if err != nil {
				t.Fatalf("生成签名失败: %v", err)
			}
			if !ecdsa.VerifyASN1(pub, digest[:], sig) {
				t.Fatal("合法签名应通过")
			}
			digest[0] ^= 1
			if ecdsa.VerifyASN1(pub, digest[:], sig) {
				t.Fatal("篡改消息不得通过验签")
			}
			cases := []struct {
				name string
				key  JWK
			}{
				{"short-x", JWK{Crv: name, X: base64.RawURLEncoding.EncodeToString(encoded[2 : 1+size]), Y: jwk.Y}},
				{"long-y", JWK{Crv: name, X: jwk.X, Y: base64.RawURLEncoding.EncodeToString(append([]byte{0}, encoded[1+size:]...))}},
				{"off-curve", JWK{Crv: name, X: base64.RawURLEncoding.EncodeToString(make([]byte, size)), Y: base64.RawURLEncoding.EncodeToString(make([]byte, size))}},
				{"out-of-field", JWK{Crv: name, X: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{255}, size)), Y: jwk.Y}},
				{"invalid-x-base64", JWK{Crv: name, X: "!", Y: jwk.Y}},
				{"invalid-y-base64", JWK{Crv: name, X: jwk.X, Y: "!"}},
				{"unsupported-curve", JWK{Crv: "P-224", X: jwk.X, Y: jwk.Y}},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					if key, err := jwkToEC(tc.key); err == nil || key != nil {
						t.Fatalf("畸形坐标必须拒绝: key=%v err=%v", key, err)
					}
				})
			}
		})
	}
}
