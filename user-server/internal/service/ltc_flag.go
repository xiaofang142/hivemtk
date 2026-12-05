package service

import (
	"os"
	"strconv"
	"strings"
)

func envFlagEnabled(name string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
	if v == "" {
		return false
	}
	if ok, err := strconv.ParseBool(v); err == nil {
		return ok
	}
	switch v {
	case "yes", "y", "on":
		return true
	default:
		return false
	}
}
