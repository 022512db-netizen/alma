// Export all services
export { apiClient } from './apiClient';
export { chatApiClient } from './chatApiClient';
export { settingsApiService } from './settingsApiService';

// Re-export types from centralized location
export type {
    ModelWithProvider,
    ProviderModel,
    ProviderConfig,
    APIChatMessage,
    ChatCompletionRequest,
    APIServerInfo,
    BroadcastMessage,
    ChatMessage,
    ChatThread,
    ChatThreadWithMessages,
    ThreadSearchResult,
    ModelCapabilities,
    ModelWithCapabilities,
} from '@/types';

export type { SettingsAPIService } from './settingsApiService';
