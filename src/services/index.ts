// Export all services
export {
    apiClient,
    type RebuildProgress,
    type ToolModelTestResult,
    type LocalModelInfo,
    type LocalEmbeddingProgress,
    type MemorySleepRun,
    type MemorySleepSettings,
    type MemorySleepStatusResponse,
    type MemoryArchiveEntry,
    type MemorySleepDryRunReport,
    getLocalEmbeddingModels,
    downloadLocalEmbeddingModel,
    deleteLocalEmbeddingModel,
} from './apiClient';
export { chatApiClient } from './chatApiClient';
export { settingsApiService } from './settingsApiService';
export { mcpApiClient } from './mcpApiClient';
export {
    workspaceApiClient,
    type Workspace,
    type CreateWorkspaceInput,
    type UpdateWorkspaceInput,
    type InstalledApp,
    type RemoteHost,
    type RemoteHostStatus,
    type SshConfigHost,
    type RemoteDirEntry,
    type ProjectCard,
    type ProjectConfig,
    type ProjectConsultMessage,
    type ProjectConsultTranscript,
    type ProjectConsultOption,
    type ProjectConsultAsk,
    type ProjectResumePointer,
    type RemoteBrowseResult,
} from './workspaceApiClient';
export {
    usageApiClient,
    type UsageSummary,
    type UsageByProvider,
    type UsageByModel,
    type UsageByDate,
    type ActivityData,
    type UsageStatsResponse,
    type UsageStatsParams,
    type UsageMigrationStatus,
    type UsagePricingStatus,
} from './usageApiClient';
export {
    customThemesApiClient,
    type CustomTheme,
    type CustomThemeBase30,
    type CustomThemeBase16,
    type CreateCustomThemeInput,
    type UpdateCustomThemeInput,
} from './customThemesApiClient';
export {
    pluginsApiClient,
    type PluginInfo,
    type PluginManifest,
    type PluginAuthor,
    type PluginPermissionRecord,
    type PluginType,
    type PluginSource,
    type PluginStatus,
    type InstallPluginInput,
    type UpdatePermissionInput,
} from './pluginsApiClient';
export { threadLabelsApiClient } from './threadLabelsApiClient';
export { planApiClient } from './planApiClient';
export { referencesApiClient } from './referencesApiClient';
export { threadBriefApiClient } from './threadBriefApiClient';
export type { ThreadBriefConfig, ThreadBrief, ProjectSuggestion, ProjectDraft, DraftThread } from './threadBriefApiClient';
export { secretsApiClient, type SecretMeta } from './secretsApiClient';
export { mobileRelayApiClient } from './mobileRelayApiClient';
export type {
    ReferenceKindInfo,
    ReferenceRelated,
    ReferenceSnippetCreated,
    ReferenceSnippetRenamed,
    SnippetFromTurnsResult,
    ReadyRecipe,
    RecipeSlot,
} from './referencesApiClient';
export type { PlanSnapshot, PlanSnapshotTask, PlanSnapshotBlock, PlanUpdateBroadcast } from './planApiClient';
export { hooksApiClient, type HooksConfig, type HookRuleConfig, type HookCommandConfig, type HooksConfigResponse } from './hooksApiClient';
export type { ThreadLabel, CreateThreadLabelInput, UpdateThreadLabelInput, LabelColor } from '@/types/threadLabel';
export { LABEL_COLORS } from '@/types/threadLabel';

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
    AgentCrewTimeline,
    AgentMissionWithTimeline,
    AgentRunRecord,
    AgentHandoffRecord,
    ModelCapabilities,
    ModelWithCapabilities,
    GenerationCompletedData,
} from '@/types';

export type { SettingsAPIService } from './settingsApiService';
export {
    rtkApiClient,
    type RtkSummary,
    type RtkDayStats,
    type RtkCommandStats,
    type RtkRecentCommand,
    type RtkStatsResponse,
    type PtcStatsResponse,
    type PtcDayStats,
} from './rtkApiClient';
export {
    personalApiClient,
    type PersonalSettings,
    type PersonalOverview,
    type BackgroundRun,
    type PersonalApproval,
    type PersonalNoticeMeta,
    type PermissionMode,
    type ActionCategory,
} from './personalApiClient';
