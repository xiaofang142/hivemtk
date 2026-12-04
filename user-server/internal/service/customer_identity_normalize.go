package service

import (
	"hivemtk-user/internal/identity"
)

func NormalizePhone(raw string) string { return identity.NormalizePhone(raw) }

func NormalizeEmail(raw string) string { return identity.NormalizeEmail(raw) }

func NormalizeOpenID(raw string) string { return identity.NormalizeOpenID(raw) }

func NormalizeIdentifiers(in identity.Identifiers) identity.Identifiers {
	return identity.Normalize(in)
}

func PhoneHash(phone string) string { return identity.PhoneHash(phone) }

func EmailHash(email string) string { return identity.EmailHash(email) }

func HasAnyIdentifier(in identity.Identifiers) bool { return identity.HasAny(in) }
