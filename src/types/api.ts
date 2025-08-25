export interface ModelWithProvider {
    providerId: string;
    providerName: string;
    id: string;
    name: string;
}

export interface ProviderModel {
    id: string;
    name: string;
}

export interface ProviderConfig {
    id: string;
    name: string;
    type: 'openai' | 'anthropic' | 'google' | 'openrouter' | 'custom';
    apiKey: string;
    baseURL?: string;
    models: ProviderModel[];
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
