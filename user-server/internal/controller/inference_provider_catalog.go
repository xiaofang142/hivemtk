package controller

import (
	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/pkg/utils/response"

	"github.com/gin-gonic/gin"
)

func GetEmbeddingPlatformProviders(ctx *gin.Context) {
	providers := append([]llm.PlatformInferenceProviderInfo{}, llm.PlatformEmbeddingCatalog()...)
	response.Success(ctx, providers, "ok")
}

func GetRerankPlatformProviders(ctx *gin.Context) {
	providers := append([]llm.PlatformInferenceProviderInfo{}, llm.PlatformRerankCatalog()...)
	response.Success(ctx, providers, "ok")
}
