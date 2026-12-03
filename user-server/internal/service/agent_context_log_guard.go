package service

import (
	agentcontext "hivemtk-user/internal/aiagent/context"
)

func redactSharedNotesForLog(notes []string) []string {
	out := make([]string, 0, len(notes))
	for _, note := range notes {
		out = append(out, agentcontext.RedactForLog(note))
	}
	return out
}
