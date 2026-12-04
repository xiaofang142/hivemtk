package service

import "strings"

const BusinessNoteLegacyUnverified = "legacy_unverified"

func NormalizeBusinessNoteAttribute(attribute string) string {
	switch strings.TrimSpace(attribute) {
	case BusinessNoteFact:
		return BusinessNoteFact
	case BusinessNoteSuggestion:
		return BusinessNoteSuggestion
	default:
		return BusinessNoteLegacyUnverified
	}
}

func CanStateBusinessNoteAsFact(note BusinessNote) bool {
	return NormalizeBusinessNoteAttribute(note.Attribute) == BusinessNoteFact
}

func businessNoteAttributeLabel(attribute string) string {
	switch NormalizeBusinessNoteAttribute(attribute) {
	case BusinessNoteFact:
		return "既成事实"
	case BusinessNoteSuggestion:
		return "建议（非已发生事实，不得当作既成事实）"
	default:
		return "待核实历史备注（非既成事实，不得当作已确认事实）"
	}
}
