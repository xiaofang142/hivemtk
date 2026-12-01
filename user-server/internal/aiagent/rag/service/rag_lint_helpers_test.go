package rag_service

import (
	"context"
	rag_core "hivemtk-user/internal/aiagent/rag/core"
)

func (r *RAGService) retrieve(ctx context.Context, kbID, query string, topK int) ([]rag_core.Chunk, string, error) {
	return r.retrieveWithConfig(ctx, kbID, query, topK, nil)
}
