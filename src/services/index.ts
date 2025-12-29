// Export all services
export { apiClient, type RebuildProgress, type ToolModelTestResult } from './apiClient';
export { chatApiClient } from './chatApiClient';
export { settingsApiService } from './settingsApiService';
export { mcpApiClient } from './mcpApiClient';
export { workspaceApiClient, type Workspace, type CreateWorkspaceInput, type UpdateWorkspaceInput } from './workspaceApiClient';
export {
    customThemesApiClient,
    type CustomTheme,
    type CustomThemeBase30,
    type CustomThemeBase16,
    type CreateCustomThemeInput,
    type UpdateCustomThemeInput,
} from './customThemesApiClient';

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
    GenerationCompletedData,
} from '@/types';

export type { SettingsAPIService } from './settingsApiService';
