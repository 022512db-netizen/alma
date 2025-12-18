export interface ModelCapabilities {
    vision?: boolean;
    imageOutput?: boolean;
    functionCalling?: boolean;
    jsonMode?: boolean;
    streaming?: boolean;
    reasoning?: boolean;
    contextWindow?: number;
    maxOutputTokens?: number;
}

export interface ModelWithProvider {
    providerId: string;
    providerName: string;
    providerType: 'openai' | 'anthropic' | 'google' | 'aihubmix' | 'openrouter' | 'deepseek' | 'copilot' | 'azure' | 'moonshot' | 'custom';
    id: string;
    name: string;
    capabilities?: ModelCapabilities;
}

export interface ProviderModel {
    id: string;
    name: string;
    capabilities?: ModelCapabilities;
    isManual?: boolean;
}

export interface ModelWithCapabilities {
    id: string;
    name: string;
    capabilities: ModelCapabilities;
    isManual?: boolean;
}

export interface ProviderConfig {
    id: string;
    name: string;
    type: 'openai' | 'anthropic' | 'google' | 'aihubmix' | 'openrouter' | 'deepseek' | 'copilot' | 'azure' | 'moonshot' | 'custom';
    apiKey: string;
    baseURL?: string | null;
    apiVersion?: string | null; // API version for Azure OpenAI
    isResponseAPI?: boolean | null; // Use Azure OpenAI Responses API instead of Chat Completions API
    models: ProviderModel[];
    availableModels?: ProviderModel[]; // All available models (fetched + manual)
    enabled: boolean;
    createdAt: string;
    updatedAt: string;
}

export interface APIChatMessage {
    role: 'system' | 'user' | 'assistant';
    content: string;
}

export interface ChatCompletionRequest {
    messages: APIChatMessage[];
    model: string;
    stream?: boolean;
    temperature?: number;
    max_tokens?: number;
}

export interface APIServerInfo {
    port: number | null;
    baseURL: string | null;
}
