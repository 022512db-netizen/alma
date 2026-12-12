package turns

// G426: ai-model.ts getRawAIModel's google and deepseek cases, for the tool
// model's background calls (toolgen), which woke Node for them.

import (
	"github.com/yetone/alma/server-go/ai/deepseek"
	"github.com/yetone/alma/server-go/ai/google"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// GoogleRawModel is createGoogleGenerativeAI({apiKey, baseURL: baseURL ||
// undefined, fetch: wrapFetchWithGoogleThinkingLevelFallback(fetch)})(modelId).
func GoogleRawModel(apiKey *string, baseURL, modelID string, fetch providerutils.FetchFunc) provider.LanguageModel {
	return google.New(google.Settings{APIKey: apiKey, BaseURL: baseURL, Fetch: googleThinkingLevelFallback(fetch)}).LanguageModel(modelID)
}

// DeepSeekRawModel is createDeepSeekLanguageModel({provider, modelId,
// fetch}): the Responses branch for the official Responses models, else
// createDeepSeek (the SDK's text-only user messages).
func DeepSeekRawModel(apiKey *string, baseURL, modelID string, fetch providerutils.FetchFunc) provider.LanguageModel {
	if supportsDeepSeekResponsesAPI(modelID) {
		return newDeepSeekResponsesModel(apiKey, baseURL, modelID, fetch)
	}
	return deepseek.New(deepseek.Settings{APIKey: apiKey, BaseURL: baseURL, Fetch: fetch}).Chat(modelID)
}
