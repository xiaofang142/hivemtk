package service

import (
	"strings"

	agentcontext "hivemtk-user/internal/aiagent/context"
)

func validatedLLMSessionRef(view *agentcontext.AgentConversationContext, ref string) string {
	key := strings.TrimSpace(ref)
	if key == "" || view == nil {
		return ""
	}
	identity, err := agentcontext.DeriveScopeIdentity(view.Scope)
	if err != nil {
		return ""
	}
	binding := agentcontext.SessionBinding{
		ScopeHash:       identity.ScopeHash,
		BusLLMSessionID: identity.BusLLMSessionID,
	}
	if err := agentcontext.ValidateSessionBinding(binding, view.Scope, key); err != nil {
		return ""
	}
	return key
}
