package service

import (
	"context"
	"errors"

	"hivemtk-user/internal/aiagent/agent/portcontract"
	"hivemtk-user/internal/model"
)

type AssetBundleWeavePortAdapter struct {
	svc *AssetBundleService
}

func NewAssetBundleWeavePortAdapter(svc *AssetBundleService) *AssetBundleWeavePortAdapter {
	if svc == nil {
		return &AssetBundleWeavePortAdapter{svc: nil}
	}
	return &AssetBundleWeavePortAdapter{svc: svc}
}

func (a *AssetBundleWeavePortAdapter) WeaveForRequest(ctx context.Context, in portcontract.WeaveRequestPort) ([]model.AssetBundleMessage, error) {
	if a == nil || a.svc == nil {
		return nil, errors.New("asset bundle weave port adapter not configured")
	}
	ragDocs := make([]RAGDocument, 0, len(in.RAGDocs))
	for _, d := range in.RAGDocs {
		ragDocs = append(ragDocs, RAGDocument{
			ID:      d.ID,
			Title:   d.Title,
			Content: d.Content,
			Score:   d.Score,
			Source:  d.Source,
		})
	}
	weaveIn := WeaveInput{
		UserQuery:    in.UserQuery,
		RAGDocs:      ragDocs,
		ChatHistory:  in.ChatHistory,
		MerchantVars: in.MerchantVars,
		Options: WeaveOptions{
			RAGPosition:         RAGInsertPosition(in.Options.RAGPosition),
			MaxHistoryMessages:  in.Options.MaxHistoryMessages,
			StripFewShotJSON:    in.Options.StripFewShotJSON,
			IncludeMerchantVars: in.Options.IncludeMerchantVars,
		},
	}
	msgs, err := a.svc.WeaveForRequest(ctx, in.AssetID, in.UserQuery, &weaveIn)
	if err != nil {
		if errors.Is(err, ErrBundleNotHotEnabled) {
			return nil, portcontract.ErrAssetBundleNotEnabled
		}
		return nil, err
	}
	return msgs, nil
}

var _ portcontract.AssetBundleWeavePort = (*AssetBundleWeavePortAdapter)(nil)

type KnowledgeSearchPortAdapter struct {
	svc KnowledgeSearcher
}

type KnowledgeSearcher interface {
	Search(ctx context.Context, query string, topK int) ([]portcontract.RAGDocumentPort, error)
}

func NewKnowledgeSearchPortAdapter(svc KnowledgeSearcher) *KnowledgeSearchPortAdapter {
	return &KnowledgeSearchPortAdapter{svc: svc}
}

func (a *KnowledgeSearchPortAdapter) Search(ctx context.Context, query string, topK int) ([]portcontract.RAGDocumentPort, error) {
	if a == nil || a.svc == nil {
		return nil, errors.New("knowledge search port adapter not configured")
	}
	return a.svc.Search(ctx, query, topK)
}

var _ portcontract.KnowledgeSearchPort = (*KnowledgeSearchPortAdapter)(nil)
