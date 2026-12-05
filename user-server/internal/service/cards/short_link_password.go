package cards

import (
	"crypto/sha256"
	"crypto/subtle"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/bcrypt"
)

func hashShortLinkAccessPassword(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	return bcrypt.HashPassword(raw)
}

func hasShortLinkAccessPassword(s *model.ShortLink) bool {
	return s != nil && s.Password != ""
}

func isBcryptHash(s string) bool {
	return strings.HasPrefix(s, "$2a$") || strings.HasPrefix(s, "$2b$") || strings.HasPrefix(s, "$2y$")
}

func verifyShortLinkAccessPassword(s *model.ShortLink, raw string) (ok bool, legacy bool) {
	if s == nil || s.Password == "" {
		return true, false
	}
	if isBcryptHash(s.Password) {
		return bcrypt.CheckPassword(s.Password, raw) == nil, false
	}
	stored := sha256.Sum256([]byte(s.Password))
	given := sha256.Sum256([]byte(raw))
	return subtle.ConstantTimeCompare(stored[:], given[:]) == 1, true
}
