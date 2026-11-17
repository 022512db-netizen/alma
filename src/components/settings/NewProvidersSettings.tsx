import { useState, useEffect, useCallback, useMemo, useDeferredValue, useRef, memo } from 'react';
import i18n from '@/lib/i18n';
import { toast } from 'sonner';
import { RemoteSignInDialog } from './RemoteSignInDialog';
import { useVirtualizer } from '@tanstack/react-virtual';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Input, DebouncedInput } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';

import { Switch } from '@/components/ui/switch';
import { Badge } from '@/components/ui/badge';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter } from '@/components/ui/dialog';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command';
import { apiClient, ProviderConfig, ProviderModel, ModelWithCapabilities, ModelCapabilities } from '@/services';
import { useI18n, useAnalytics, AnalyticsEvents } from '@/hooks';
import { useProvidersWithSync } from '@/hooks/useProvidersWithSync';
import { useMCPServers } from '@/hooks/useMCPServers';
import { useFavoriteModels } from '@/hooks/useFavoriteModels';
import { cn } from '@/lib/utils';
import { writeTextToClipboard } from '@/lib/clipboard';
import { snapReasoningLevel } from '@/lib/reasoningLevelSnap';
import {
    Search,
    Trash2,
    RefreshCw,
    Eye,
    EyeOff,
    ImageIcon,
    Wrench,
    Brain,
    MessageSquare,
    ExternalLink,
    Plus,
    Download,
    Loader2,
    CheckCircle2,
    XCircle,
    Zap,
    Terminal,
    Settings2,
    Check,
    ChevronsUpDown,
    Copy,
    ChevronDown,
    ChevronRight,
    Server,
    Code2,
    RotateCcw,
    LogOut,
    User,
    Clock,
    Database,
    Info,
    Plug,
    ChevronLeft,
    Star,
    ArrowRight,
} from 'lucide-react';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { ProviderLogo } from '@/components/ui/provider-logo';
import { ProviderIconPicker } from '@/components/settings/ProviderIconPicker';
import { CopyableCode } from '@/components/settings/CopyableCode';
import { GithubCopilotSettings } from './GithubCopilotSettings';
import { ClaudeSubscriptionSettings } from './ClaudeSubscriptionSettings';
import { Checkbox } from '@/components/ui/checkbox';
import * as Sentry from '@sentry/electron/renderer';
import { AIHUBMIX_OPENAI_BASE_URL } from '@/lib/aihubmix';

/**
 * Hint shown below the Base URL input when the URL looks like it might
 * be missing a version path (e.g. /v1).  It's intentionally gentle —
 * some providers genuinely don't need one.
 */
const BaseURLVersionHint = memo(({ url }: { url: string }) => {
    const trimmed = url.trim();
    if (!trimmed) return null;

    // Don't warn if the URL already ends with a version-like segment
    if (/\/v\d+\w*\/?$/.test(trimmed)) return null;

    // Only warn for URLs that look like a real endpoint (has protocol + host)
    try {
        const parsed = new URL(trimmed.startsWith('http') ? trimmed : `https://${trimmed}`);
        // Skip if the path already has multiple segments (user likely knows what they're doing)
        const segments = parsed.pathname.replace(/\/+$/, '').split('/').filter(Boolean);
        if (segments.length >= 2) return null;
    } catch {
        return null;
    }

    return (
        <p className="text-xs text-amber-600 dark:text-amber-400 mt-1.5 flex items-center gap-1">
            <span className="shrink-0">💡</span>
            <span>
                {i18n.t('settings.providersUi.versionHintBefore')} <code className="px-1 rounded bg-muted font-mono text-[10px]">/v1</code>
                {i18n.t('settings.providersUi.versionHintAfter')}
            </span>
        </p>
    );
});
BaseURLVersionHint.displayName = 'BaseURLVersionHint';

/** Safely get provider name, reporting to Sentry if undefined (DB schema says NOT NULL). */
function safeProviderName(provider: { id?: string; name?: string; type?: string }): string {
    if (provider.name != null) return provider.name;
    Sentry.captureException(new Error('Provider has undefined name'), {
        extra: { providerId: provider.id, providerType: provider.type },
    });
    return '';
}

// ACP authentication method options per command
interface ACPAuthMethod {
    id: string;
    name: string;
    description: string;
}

// name/description hold i18n keys — resolve with i18n.t() at render time
const ACP_AUTH_METHODS: Record<string, ACPAuthMethod[]> = {
    // Claude Code ACP handles auth externally via `claude /login` - no ACP authenticate method needed
    'claude-code-acp': [],
    // Antigravity CLI (agy-acp) only offers an interactive terminal Google sign-in (`agy`) - done outside Alma
    'agy-acp': [],
    gemini: [
        { id: 'google-account', name: 'settings.providersUi.acpAuth.googleAccount', description: 'settings.providersUi.acpAuth.googleAccountDesc' },
        { id: 'gemini-api-key', name: 'settings.providersUi.acpAuth.geminiApiKey', description: 'settings.providersUi.acpAuth.geminiApiKeyDesc' },
    ],
    'codex-acp': [
        { id: 'chatgpt', name: 'settings.providersUi.acpAuth.chatgptLogin', description: 'settings.providersUi.acpAuth.chatgptLoginDesc' },
        { id: 'codex-api-key', name: 'settings.providersUi.acpAuth.codexApiKey', description: 'settings.providersUi.acpAuth.codexApiKeyDesc' },
        { id: 'openai-api-key', name: 'settings.providersUi.acpAuth.openaiApiKey', description: 'settings.providersUi.acpAuth.openaiApiKeyDesc' },
    ],
};

// Get auth methods for a given ACP command, with fallback for custom commands
function getACPAuthMethods(acpCommand: string | null | undefined): ACPAuthMethod[] {
    if (!acpCommand) return [];
    return ACP_AUTH_METHODS[acpCommand] || [];
}

interface ProviderWithModels extends Omit<ProviderConfig, 'availableModels'> {
    availableModels: ProviderModel[];
    availableModelsWithCapabilities: ModelWithCapabilities[];
    isLoadingModels: boolean;
    modelsError?: string;
    modelsErrorDetails?: string;
}

// Helper function to get capability badges for a model
function getModelCapabilityBadges(capabilities: ModelCapabilities | undefined) {
    if (!capabilities) return [];

    const badges: Array<{ key: string; label: string; icon: React.ReactNode; color: string; tooltip: string }> = [];

    // Subtle, muted style that works well in both light and dark modes
    const badgeStyle = 'bg-muted/60 text-muted-foreground/80 border border-border/40';

    if (capabilities.vision) {
        badges.push({
            key: 'vision',
            label: i18n.t('settings.providersUi.capVision'),
            icon: <Eye className="h-3 w-3 opacity-70" />,
            color: badgeStyle,
            tooltip: i18n.t('settings.providersUi.capVisionTooltip'),
        });
    }

    if (capabilities.imageOutput) {
        badges.push({
            key: 'image-gen',
            label: i18n.t('settings.providersUi.capImage'),
            icon: <ImageIcon className="h-3 w-3 opacity-70" />,
            color: badgeStyle,
            tooltip: i18n.t('settings.providersUi.capImageTooltip'),
        });
    }

    if (capabilities.functionCalling) {
        badges.push({
            key: 'tools',
            label: i18n.t('settings.providersUi.capTools'),
            icon: <Wrench className="h-3 w-3 opacity-70" />,
            color: badgeStyle,
            tooltip: i18n.t('settings.providersUi.capToolsTooltip'),
        });
    } else if (capabilities.functionCallingViaXml) {
        // Different icon for XML-based tool calling
        badges.push({
            key: 'tools-xml',
            label: i18n.t('settings.providersUi.capTools'),
            icon: <Code2 className="h-3 w-3 opacity-70" />,
            color: badgeStyle,
            tooltip: i18n.t('settings.providersUi.capToolsXmlTooltip'),
        });
    }

    if (capabilities.reasoning) {
        badges.push({
            key: 'reasoning',
            label: i18n.t('settings.providersUi.capReasoning'),
            icon: <Brain className="h-3 w-3 opacity-70" />,
            color: badgeStyle,
            tooltip: i18n.t('settings.providersUi.capReasoningTooltip'),
        });
    }

    if (capabilities.embedding) {
        badges.push({
            key: 'embedding',
            label: i18n.t('settings.providersUi.capEmbedding'),
            icon: <Database className="h-3 w-3 opacity-70" />,
            color: badgeStyle,
            tooltip: i18n.t('settings.providersUi.capEmbeddingTooltip'),
        });
    }

    if (capabilities.contextWindow) {
        const ctxLabel =
            capabilities.contextWindow >= 1000000
                ? `${Math.round(capabilities.contextWindow / 1000000)}M`
                : `${Math.round(capabilities.contextWindow / 1000)}K`;
        badges.push({
            key: 'context',
            label: ctxLabel,
            icon: <MessageSquare className="h-3 w-3 opacity-70" />,
            color: badgeStyle,
            tooltip: i18n.t('settings.providersUi.contextWindowTooltip', { tokens: capabilities.contextWindow.toLocaleString() }),
        });
    }

    return badges;
}

// Format reset time for quota display
function formatQuotaTimeRemaining(dateStr: string): string {
    const targetDate = new Date(dateStr);
    const now = new Date();
    const diffMs = targetDate.getTime() - now.getTime();

    if (diffMs <= 0) return i18n.t('settings.providersUi.quotaResetNow');

    const diffHrs = Math.floor(diffMs / (1000 * 60 * 60));
    const diffMins = Math.floor((diffMs % (1000 * 60 * 60)) / (1000 * 60));

    if (diffHrs >= 24) {
        const diffDays = Math.floor(diffHrs / 24);
        const remainingHrs = diffHrs % 24;
        return `${diffDays}d ${remainingHrs}h`;
    }

    return `${diffHrs}h ${diffMins}m`;
}

// Summarize quota by model family (Claude/Gemini)
interface QuotaSummary {
    family: string;
    minPercentage: number;
    minModel: string;
    resetTime: string;
}

/**
 * Safely extract a string ID from a value that might be a string, number, or object.
 * Some APIs return model IDs as objects with nested properties.
 */
function extractModelId(value: unknown): string {
    if (typeof value === 'string' && value.length > 0) {
        return value;
    }
    if (typeof value === 'number') {
        return String(value);
    }
    if (value && typeof value === 'object') {
        // Some APIs return objects with nested id/name properties
        const obj = value as Record<string, unknown>;
        if (typeof obj.id === 'string') return obj.id;
        if (typeof obj.name === 'string') return obj.name;
        // Try to get the first string value
        for (const key of Object.keys(obj)) {
            if (typeof obj[key] === 'string') return obj[key] as string;
        }
    }
    return '';
}

/**
 * Safely get display name for a model.
 * Handles cases where id/name might be objects (from some APIs) or non-strings.
 */
function getModelDisplayName(model: { id?: unknown; name?: unknown }): string {
    const name = extractModelId(model.name);
    const id = extractModelId(model.id);

    // Prefer name if different from id, otherwise use id
    if (name && name !== id) {
        return name;
    }
    return id || i18n.t('settings.providersUi.unknownModel');
}

function summarizeQuotaByFamily(models: Array<{ name: string; percentage: number; resetTime: string }>): QuotaSummary[] {
    const families: Record<string, { minPercentage: number; minModel: string; resetTime: string }> = {};

    for (const model of models) {
        const modelName = (model.name || '').toLowerCase();
        let family: string;
        if (modelName.includes('claude')) {
            family = 'Claude';
        } else if (modelName.includes('gemini')) {
            family = 'Gemini';
        } else if (modelName.includes('imagen')) {
            family = 'Imagen';
        } else if (modelName.includes('codex') || modelName.includes('gpt') || modelName.includes('chatgpt')) {
            family = 'ChatGPT';
        } else {
            family = 'Other';
        }

        if (!families[family] || model.percentage < families[family].minPercentage) {
            families[family] = {
                minPercentage: model.percentage,
                minModel: model.name.replace(/^models\//, ''),
                resetTime: model.resetTime,
            };
        }
    }

    return Object.entries(families).map(([family, data]) => ({
        family,
        ...data,
    }));
}

// magpie's local gateway (usemagpie.ai): every model the user has there —
// subscriptions, keys, local models, routing groups — under one id each, in
// any API format, so one entry serves them all. `magpie-alma` names Alma in
// magpie's Usage; on this machine the gateway takes any key.
const MAGPIE_GATEWAY_BASE_URL = 'http://127.0.0.1:3425/v1';
const MAGPIE_GATEWAY_API_KEY = 'magpie-alma';

const PREDEFINED_PROVIDERS = [
    {
        id: 'magpie',
        name: 'Magpie',
        type: 'custom' as const,
        descriptionKey: 'settings.providersUi.providerDescriptions.magpie',
        baseURL: MAGPIE_GATEWAY_BASE_URL,
        models: [],
    },
    {
        id: 'openai',
        name: 'OpenAI',
        type: 'openai' as const,
        descriptionKey: 'settings.providersUi.providerDescriptions.openai',
        baseURL: 'https://api.openai.com/v1',
        models: ['gpt-4o-mini', 'gpt-4o', 'gpt-4-turbo', 'gpt-3.5-turbo'],
    },
    {
        id: 'anthropic',
        name: 'Anthropic',
        type: 'anthropic' as const,
        descriptionKey: 'settings.providersUi.providerDescriptions.anthropic',
        baseURL: '',
        models: ['claude-3-5-sonnet-20241022', 'claude-3-7-sonnet-20250219', 'claude-3-5-haiku-20241022', 'claude-3-7-sonnet-latest'],
    },
    {
        id: 'gemini',
        name: 'Google Gemini',
        type: 'google' as const,
        descriptionKey: 'settings.providersUi.providerDescriptions.gemini',
        baseURL: '',
        models: ['gemini-1.5-pro', 'gemini-1.5-flash', 'gemini-1.0-pro'],
    },
    {
        id: 'aihubmix',
        name: 'AiHubMix',
        type: 'aihubmix' as const,
        descriptionKey: 'providers.aihubmix.description',
        baseURL: AIHUBMIX_OPENAI_BASE_URL,
        models: ['gpt-4o-mini', 'gpt-4o', 'claude-3-5-sonnet-20241022', 'gemini-1.5-pro', 'deepseek-chat'],
    },
    {
        id: 'deepseek',
        name: 'DeepSeek',
        type: 'deepseek' as const,
        descriptionKey: 'settings.providersUi.providerDescriptions.deepseek',
        baseURL: 'https://api.deepseek.com',
        models: ['deepseek-flash', 'deepseek-v4-pro'],
    },
    {
        id: 'moonshot',
        name: 'Moonshot',
        type: 'moonshot' as const,
        descriptionKey: 'settings.providersUi.providerDescriptions.moonshot',
        baseURL: 'https://api.moonshot.cn/v1',
        models: [],
    },
    {
        id: 'zai-coding-plan',
        name: 'Z.AI Coding Plan',
        type: 'zai-coding-plan' as const,
        descriptionKey: 'settings.providersUi.providerDescriptions.zaiCodingPlan',
        baseURL: 'https://api.z.ai/api/coding/paas/v4',
        models: ['glm-4.7', 'glm-4.6', 'glm-4.5'],
    },
    {
        id: 'kimi-coding-plan',
        name: 'Kimi Coding Plan',
        type: 'kimi-coding-plan' as const,
        descriptionKey: 'settings.providersUi.providerDescriptions.kimiCodingPlan',
        baseURL: 'https://api.kimi.com/coding/v1',
        models: ['kimi-for-coding'],
    },
    {
        id: 'opencode-go',
        name: 'OpenCode Go',
        type: 'opencode-go' as const,
        descriptionKey: 'settings.providersUi.providerDescriptions.opencodeGo',
        baseURL: 'https://opencode.ai/inference/go/v1',
        models: [],
    },
    {
        id: 'openrouter',
        name: 'OpenRouter',
        type: 'openrouter' as const,
        descriptionKey: 'settings.providersUi.providerDescriptions.openrouter',
        baseURL: 'https://openrouter.ai/api/v1',
        models: ['openai/gpt-4o-mini', 'openai/gpt-4o', 'anthropic/claude-3.5-sonnet', 'google/gemini-pro-1.5', 'meta-llama/llama-3.2-90b-instruct'],
    },
    {
        id: 'azure',
        name: 'Azure OpenAI',
        type: 'azure' as const,
        descriptionKey: 'settings.providersUi.providerDescriptions.azure',
        baseURL: '', // User needs to provide their Azure resource endpoint
        models: ['gpt-4o-mini', 'gpt-4o', 'gpt-4', 'gpt-4-turbo', 'gpt-35-turbo', 'model-router'],
        requiresBaseURL: true, // Azure requires the resource endpoint URL
    },
    {
        id: 'copilot',
        name: 'GitHub Copilot',
        type: 'copilot' as const,
        descriptionKey: 'settings.providersUi.providerDescriptions.copilot',
        baseURL: 'https://api.githubcopilot.com',
        models: ['gpt-4o-mini', 'gpt-4o', 'claude-3.5-sonnet', 'claude-sonnet-4', 'o1', 'o1-mini', 'o3-mini'],
        isOAuth: true, // Special flag to indicate OAuth-based authentication
    },
    {
        id: 'claude-subscription',
        name: 'Claude Subscription',
        type: 'claude-subscription' as const,
        descriptionKey: 'settings.providersUi.providerDescriptions.claudeSubscription',
        baseURL: 'https://api.anthropic.com',
        models: ['claude-sonnet-4-20250514', 'claude-3-5-sonnet-20241022', 'claude-3-5-haiku-20241022', 'claude-3-opus-20240229', 'claude-opus-4-20250514'],
        isOAuth: true, // Special flag to indicate OAuth-based authentication
    },
    // ACP (Agent Communication Protocol) Providers
    {
        id: 'claude-code-acp',
        name: 'Claude Code (ACP)',
        type: 'acp' as const,
        descriptionKey: 'settings.providersUi.providerDescriptions.claudeCodeAcp',
        baseURL: '',
        acpCommand: 'claude-code-acp',
        acpArgs: [] as string[],
        models: [],
        isACP: true, // Flag to indicate ACP-based provider (no API key needed)
    },
    {
        id: 'gemini-acp',
        name: 'Gemini CLI (ACP)',
        type: 'acp' as const,
        descriptionKey: 'settings.providersUi.providerDescriptions.geminiAcp',
        baseURL: '',
        acpCommand: 'gemini',
        acpArgs: ['--experimental-acp'] as string[],
        models: [],
        isACP: true,
    },
    {
        id: 'antigravity-acp',
        name: 'Antigravity CLI (ACP)',
        type: 'acp' as const,
        descriptionKey: 'settings.providersUi.providerDescriptions.antigravityAcp',
        baseURL: '',
        acpCommand: 'agy-acp',
        acpArgs: [] as string[],
        models: [],
        isACP: true,
    },
    {
        id: 'codex-acp',
        name: 'Codex CLI (ACP)',
        type: 'acp' as const,
        descriptionKey: 'settings.providersUi.providerDescriptions.codexAcp',
        baseURL: '',
        acpCommand: 'codex-acp',
        acpArgs: [] as string[],
        models: [],
        isACP: true,
    },
    {
        id: 'volcengine',
        name: 'Volcengine',
        type: 'volcengine' as const,
        descriptionKey: 'providers.volcengine.description',
        baseURL: 'https://ark.cn-beijing.volces.com/api/v3',
        models: [],
    },
    {
        id: 'ollama',
        name: 'Ollama',
        type: 'ollama' as const,
        descriptionKey: 'settings.providersUi.providerDescriptions.ollama',
        baseURL: 'http://localhost:11434/v1',
        models: [],
        noApiKey: true,
    },
    {
        id: 'cloudflare-ai-gateway',
        name: 'Cloudflare AI Gateway',
        type: 'cloudflare-ai-gateway' as const,
        descriptionKey: 'settings.providersUi.providerDescriptions.cloudflareAiGateway',
        baseURL: '',
        models: [],
        requiresBaseURL: true,
    },
] as const;

const PREDEFINED_PROVIDER_ORDER = PREDEFINED_PROVIDERS.reduce<Record<string, number>>((acc, provider, index) => {
    acc[provider.id] = index;
    return acc;
}, {});

const PROVIDER_API_KEY_LINKS: Record<string, { url: string; label: string }> = {
    openai: { url: 'https://platform.openai.com/api-keys', label: 'OpenAI API Keys' },
    anthropic: { url: 'https://console.anthropic.com/settings/keys', label: 'Anthropic Console' },
    gemini: { url: 'https://aistudio.google.com/apikey', label: 'Google AI Studio' },
    deepseek: { url: 'https://platform.deepseek.com/api_keys', label: 'DeepSeek Platform' },
    moonshot: { url: 'https://platform.moonshot.cn/console/api-keys', label: 'Moonshot Console' },
    aihubmix: { url: 'https://aihubmix.com/?aff=pb1N', label: 'AiHubMix' },
    openrouter: { url: 'https://openrouter.ai/keys', label: 'OpenRouter Keys' },
    azure: { url: 'https://portal.azure.com/#view/Microsoft_Azure_ProjectOxford/CognitiveServicesHub/~/OpenAI', label: 'Azure OpenAI Portal' },
    'zai-coding-plan': { url: 'https://z.ai/manage-apikey/apikey-list', label: 'Z.AI API Keys' },
    'kimi-coding-plan': { url: 'https://www.kimi.com/code/console', label: 'Kimi Coding Plan Console' },
    'opencode-go': { url: 'https://opencode.ai/auth', label: 'OpenCode Go' },
    'cloudflare-ai-gateway': { url: 'https://dash.cloudflare.com/?to=/:account/ai/ai-gateway/general', label: 'Cloudflare AI Gateway' },
    volcengine: { url: 'https://console.volcengine.com/ark/region:ark+cn-beijing/apiKey', label: 'Volcengine Ark Console' },
};

// Virtualized models list component for better performance
interface VirtualModelsListProps {
    /** Owning provider — starring a row records `providerId:modelId`. */
    providerId: string;
    models: ProviderModel[];
    enabledModels: string[]; // Now just model IDs
    modelsWithCapabilities: ModelWithCapabilities[];
    onToggle: (modelId: string, enabled: boolean) => void;
    onDelete?: (modelId: string) => void;
    onEditOptions?: (model: ProviderModel) => void;
}

const VirtualModelsList = memo(function VirtualModelsList({
    providerId,
    models,
    enabledModels,
    modelsWithCapabilities,
    onToggle,
    onDelete,
    onEditOptions,
}: VirtualModelsListProps) {
    const parentRef = useRef<HTMLDivElement>(null);
    const { isFavorite, toggleFavorite } = useFavoriteModels();

    const virtualizer = useVirtualizer({
        count: models.length,
        getScrollElement: () => parentRef.current,
        estimateSize: () => 48,
        overscan: 5,
    });

    return (
        <div ref={parentRef} className="max-h-[max(16rem,calc(100vh-40rem))] overflow-y-auto border rounded-md">
            <div
                style={{
                    height: `${virtualizer.getTotalSize()}px`,
                    width: '100%',
                    position: 'relative',
                }}
            >
                {virtualizer.getVirtualItems().map(virtualRow => {
                    const model = models[virtualRow.index];
                    const modelId = extractModelId(model.id);
                    // enabledModels is now string[] of model IDs
                    const isEnabled = enabledModels.includes(modelId);
                    const modelWithCaps = modelsWithCapabilities.find(m => extractModelId(m.id) === modelId);
                    const isManual = modelWithCaps?.isManual;
                    const badges = getModelCapabilityBadges(modelWithCaps?.capabilities);
                    const isLast = virtualRow.index === models.length - 1;
                    const favoriteValue = `${providerId}:${modelId}`;
                    const starred = isFavorite(favoriteValue);

                    return (
                        <div
                            key={modelId || virtualRow.index}
                            style={{
                                position: 'absolute',
                                top: 0,
                                left: 0,
                                width: '100%',
                                height: `${virtualRow.size}px`,
                                transform: `translateY(${virtualRow.start}px)`,
                            }}
                        >
                            <div className={cn('group/model-row flex items-center gap-3 px-3 py-2 h-full hover:bg-muted/50', !isLast && 'border-b')}>
                                <div className="flex flex-col gap-1 min-w-0 flex-1">
                                    <div className="flex items-center gap-2">
                                        <span className="text-sm font-mono truncate">{getModelDisplayName(model)}</span>
                                        {isManual && (
                                            <Badge variant="outline" className="text-[10px] px-1 py-0 h-4 shrink-0">
                                                {i18n.t('settings.providersUi.manualBadge')}
                                            </Badge>
                                        )}
                                    </div>
                                    <div className="flex items-center gap-1.5">
                                        {badges.map(badge =>
                                            badge.key === 'context' ? (
                                                <Tooltip key={badge.key}>
                                                    <TooltipTrigger asChild>
                                                        <span className="text-[10px] text-muted-foreground/70 hover:text-muted-foreground">{badge.label}</span>
                                                    </TooltipTrigger>
                                                    <TooltipContent side="top">
                                                        <p>{badge.tooltip}</p>
                                                    </TooltipContent>
                                                </Tooltip>
                                            ) : (
                                                <Tooltip key={badge.key}>
                                                    <TooltipTrigger asChild>
                                                        <span className="text-muted-foreground/70 hover:text-muted-foreground">{badge.icon}</span>
                                                    </TooltipTrigger>
                                                    <TooltipContent side="top">
                                                        <p>{badge.tooltip}</p>
                                                    </TooltipContent>
                                                </Tooltip>
                                            )
                                        )}
                                        <span className="text-[10px] text-muted-foreground/50 font-mono ml-auto">{modelId}</span>
                                    </div>
                                </div>
                                <div className="flex items-center gap-1 flex-shrink-0">
                                    {/* Star = pin this model at the top of every model picker in the app. */}
                                    <Tooltip>
                                        <TooltipTrigger asChild>
                                            <Button
                                                variant="ghost"
                                                size="icon-xs"
                                                aria-pressed={starred}
                                                onClick={() => void toggleFavorite(favoriteValue)}
                                                className={cn(
                                                    'text-muted-foreground hover:text-foreground',
                                                    starred ? '' : 'opacity-0 group-hover/model-row:opacity-100 focus-visible:opacity-100'
                                                )}
                                            >
                                                <Star className={cn('h-3.5 w-3.5', starred && 'fill-current')} />
                                            </Button>
                                        </TooltipTrigger>
                                        <TooltipContent side="top">
                                            <p>{i18n.t(starred ? 'chat.modelPicker.unfavorite' : 'chat.modelPicker.favorite')}</p>
                                        </TooltipContent>
                                    </Tooltip>
                                    {onEditOptions && (
                                        <Tooltip>
                                            <TooltipTrigger asChild>
                                                <Button
                                                    variant="ghost"
                                                    size="sm"
                                                    onClick={() => {
                                                        // Use model from the list (full data is in models or availableModels)
                                                        onEditOptions(model);
                                                    }}
                                                    className="h-6 w-6 p-0 text-muted-foreground hover:text-foreground"
                                                >
                                                    <Settings2 className="h-3.5 w-3.5" />
                                                </Button>
                                            </TooltipTrigger>
                                            <TooltipContent side="top">
                                                <p>{i18n.t('settings.providersUi.providerOptionsTooltip')}</p>
                                            </TooltipContent>
                                        </Tooltip>
                                    )}
                                    {isManual && onDelete && (
                                        <Button
                                            variant="ghost"
                                            size="sm"
                                            onClick={() => onDelete(modelId)}
                                            className="h-6 w-6 p-0 text-muted-foreground hover:text-destructive"
                                        >
                                            <Trash2 className="h-3.5 w-3.5" />
                                        </Button>
                                    )}
                                    <Switch checked={isEnabled} onCheckedChange={enabled => onToggle(modelId, enabled)} />
                                </div>
                            </div>
                        </div>
                    );
                })}
            </div>
        </div>
    );
});

// Model Combobox component for selecting models from linked provider
interface ModelComboboxProps {
    models: ProviderModel[];
    value: string;
    onChange: (value: string) => void;
    placeholder: string;
}

function ModelCombobox({ models, value, onChange, placeholder }: ModelComboboxProps) {
    const [open, setOpen] = useState(false);

    return (
        <Popover open={open} onOpenChange={setOpen}>
            <PopoverTrigger asChild>
                <Button variant="outline" role="combobox" aria-expanded={open} className="w-full h-8 justify-between text-sm font-normal">
                    <span className="truncate">{value || <span className="text-muted-foreground">{placeholder}</span>}</span>
                    <ChevronsUpDown className="ml-2 h-4 w-4 shrink-0 opacity-50" />
                </Button>
            </PopoverTrigger>
            <PopoverContent className="w-[300px] p-0" align="start">
                <Command>
                    <CommandInput placeholder={i18n.t('settings.providersUi.searchModelsPlaceholder')} />
                    <CommandList key={models.length}>
                        <CommandEmpty>{i18n.t('settings.providersUi.noModelFound')}</CommandEmpty>
                        <CommandGroup>
                            {models.map(model => (
                                <CommandItem
                                    key={model.id}
                                    value={model.id}
                                    onSelect={currentValue => {
                                        onChange(currentValue);
                                        setOpen(false);
                                    }}
                                >
                                    <Check className={cn('mr-2 h-4 w-4', value === model.id ? 'opacity-100' : 'opacity-0')} />
                                    <span className="truncate">{getModelDisplayName(model)}</span>
                                </CommandItem>
                            ))}
                        </CommandGroup>
                    </CommandList>
                </Command>
            </PopoverContent>
        </Popover>
    );
}

// OpenAI-compatible provider types that support proxy endpoints
const OPENAI_COMPATIBLE_PROVIDER_TYPES = [
    'openai',
    'openrouter',
    'aihubmix',
    'deepseek',
    'azure',
    'moonshot',
    'volcengine',
    'zai-coding-plan',
    'opencode-go',
    'custom',
    'cloudflare-ai-gateway',
    'plugin',
    'copilot',
] as const;

// Proxy Endpoints Section Component for OpenAI-compatible Providers
interface ProxyEndpointsSectionProps {
    providerId: string;
    providerName: string;
    providerType: string;
    enabledModels?: string[];
    sdkType?: 'openai' | 'openai-compatible' | 'google' | 'anthropic'; // For plugin providers
}

function ProxyEndpointsSection({ providerId, providerName, providerType, enabledModels, sdkType }: ProxyEndpointsSectionProps) {
    const { t } = useI18n();
    const [isExpanded, setIsExpanded] = useState(false);
    const [baseURL, setBaseURL] = useState<string | null>(null);
    const [copiedEndpoint, setCopiedEndpoint] = useState<string | null>(null);

    useEffect(() => {
        const fetchBaseURL = async () => {
            if (typeof window !== 'undefined' && window.apiServer) {
                const info = await window.apiServer.getInfo();
                setBaseURL(info.baseURL);
            }
        };
        fetchBaseURL();
    }, []);

    const copyToClipboard = async (text: string, endpointType: string) => {
        const success = await writeTextToClipboard(text);
        if (success) {
            setCopiedEndpoint(endpointType);
            setTimeout(() => setCopiedEndpoint(null), 2000);
        }
    };

    // Only show for OpenAI-compatible providers
    if (!OPENAI_COMPATIBLE_PROVIDER_TYPES.includes(providerType as (typeof OPENAI_COMPATIBLE_PROVIDER_TYPES)[number])) {
        return null;
    }

    // For plugin providers, only show if SDK type is 'openai', 'openai-compatible', or 'google'
    if (providerType === 'plugin' && sdkType && sdkType !== 'openai' && sdkType !== 'openai-compatible' && sdkType !== 'google') {
        return null;
    }

    if (!baseURL) return null;

    // For Google SDK type plugin providers, OpenAI Responses API is not supported
    const showResponsesApi = providerType !== 'plugin' || sdkType !== 'google';

    const responsesApiUrl = `${baseURL}/proxy/${providerId}/v1/responses`;
    const anthropicApiUrl = `${baseURL}/anthropic-proxy/${providerId}/v1/messages`;
    const modelId = enabledModels?.[0] || '<model-id>';
    const claudeCodeEnvVars = `export ANTHROPIC_BASE_URL=${anthropicApiUrl.replace('/v1/messages', '')}
export ANTHROPIC_MODEL=${modelId}
export ANTHROPIC_SMALL_FAST_MODEL=${modelId}
export CLAUDE_CODE_SUBAGENT_MODEL=${modelId}`;

    return (
        <div className="border border-border rounded-lg overflow-hidden">
            <button
                type="button"
                className="w-full flex items-center justify-between px-4 py-3 bg-muted/30 hover:bg-muted/50 transition-colors"
                onClick={() => setIsExpanded(!isExpanded)}
            >
                <div className="flex items-center gap-2">
                    <Server className="h-4 w-4 text-muted-foreground" />
                    <span className="text-sm font-medium">{t('settings.providers.proxyEndpoints.title')}</span>
                    <Badge variant="secondary" className="text-xs">
                        {t('settings.providers.proxyEndpoints.advanced')}
                    </Badge>
                </div>
                {isExpanded ? <ChevronDown className="h-4 w-4 text-muted-foreground" /> : <ChevronRight className="h-4 w-4 text-muted-foreground" />}
            </button>

            {isExpanded && (
                <div className="p-4 space-y-4 bg-background">
                    <p className="text-xs text-muted-foreground">{t('settings.providers.proxyEndpoints.description', { providerName })}</p>

                    {/* OpenAI Responses API Proxy - only for OpenAI-compatible providers */}
                    {showResponsesApi && (
                        <div className="space-y-2">
                            <div className="flex items-center gap-2">
                                <span className="text-sm font-medium">{t('settings.providers.proxyEndpoints.responsesApi.title')}</span>
                                <TooltipProvider>
                                    <Tooltip>
                                        <TooltipTrigger>
                                            <Badge variant="outline" className="text-xs">
                                                OpenAI
                                            </Badge>
                                        </TooltipTrigger>
                                        <TooltipContent>
                                            <p className="max-w-xs">{t('settings.providers.proxyEndpoints.responsesApi.tooltip')}</p>
                                        </TooltipContent>
                                    </Tooltip>
                                </TooltipProvider>
                            </div>
                            <div className="flex items-center gap-2">
                                <code className="flex-1 text-xs bg-muted px-3 py-2 rounded-md font-mono truncate">{responsesApiUrl}</code>
                                <Button
                                    variant="outline"
                                    size="icon"
                                    onClick={() => copyToClipboard(responsesApiUrl, 'responses')}
                                    className="shrink-0 h-8 w-8"
                                >
                                    {copiedEndpoint === 'responses' ? <Check className="h-4 w-4 text-green-500" /> : <Copy className="h-4 w-4" />}
                                </Button>
                            </div>
                            <p className="text-xs text-muted-foreground">{t('settings.providers.proxyEndpoints.responsesApi.description')}</p>
                        </div>
                    )}

                    {/* Anthropic Messages API Proxy */}
                    <div className="space-y-2">
                        <div className="flex items-center gap-2">
                            <span className="text-sm font-medium">{t('settings.providers.proxyEndpoints.anthropicApi.title')}</span>
                            <TooltipProvider>
                                <Tooltip>
                                    <TooltipTrigger>
                                        <Badge variant="outline" className="text-xs">
                                            Anthropic
                                        </Badge>
                                    </TooltipTrigger>
                                    <TooltipContent>
                                        <p className="max-w-xs">{t('settings.providers.proxyEndpoints.anthropicApi.tooltip')}</p>
                                    </TooltipContent>
                                </Tooltip>
                            </TooltipProvider>
                        </div>
                        <div className="flex items-center gap-2">
                            <code className="flex-1 text-xs bg-muted px-3 py-2 rounded-md font-mono truncate">{anthropicApiUrl}</code>
                            <Button variant="outline" size="icon" onClick={() => copyToClipboard(anthropicApiUrl, 'anthropic')} className="shrink-0 h-8 w-8">
                                {copiedEndpoint === 'anthropic' ? <Check className="h-4 w-4 text-green-500" /> : <Copy className="h-4 w-4" />}
                            </Button>
                        </div>
                        <p className="text-xs text-muted-foreground">{t('settings.providers.proxyEndpoints.anthropicApi.description')}</p>

                        {/* Claude Code usage hint */}
                        <div className="mt-3 p-3 bg-primary/5 border border-primary/20 rounded-md overflow-hidden space-y-2">
                            <div className="flex items-center justify-between gap-2">
                                <div className="flex items-center gap-2">
                                    <Terminal className="h-4 w-4 text-primary shrink-0" />
                                    <span className="text-xs font-medium text-primary">{t('settings.providers.proxyEndpoints.claudeCodeHint.title')}</span>
                                </div>
                                <Button
                                    variant="ghost"
                                    size="icon"
                                    className="h-6 w-6 shrink-0"
                                    onClick={() => copyToClipboard(claudeCodeEnvVars, 'claudeCode')}
                                >
                                    {copiedEndpoint === 'claudeCode' ? <Check className="h-3 w-3 text-green-500" /> : <Copy className="h-3 w-3" />}
                                </Button>
                            </div>
                            <p className="text-xs text-muted-foreground">{t('settings.providers.proxyEndpoints.claudeCodeHint.description')}</p>
                            <pre className="block text-xs bg-muted px-2 py-2 rounded font-mono break-all whitespace-pre-wrap">{claudeCodeEnvVars}</pre>
                        </div>
                    </div>
                </div>
            )}
        </div>
    );
}

// Test Connection Button with model selection dropdown
interface TestConnectionButtonProps {
    provider: ProviderWithModels;
    testingProvider: Record<string, boolean>;
    testResult: Record<string, { success: boolean; error?: string; latencyMs?: number; modelId?: string } | null>;
    onTest: (providerId: string, modelId?: string) => void;
    disabled: boolean;
    t: (key: string) => string;
}

function TestConnectionButton({ provider, testingProvider, testResult, onTest, disabled, t }: TestConnectionButtonProps) {
    const [open, setOpen] = useState(false);
    const [search, setSearch] = useState('');

    // Use all available models, not just enabled ones
    const allModels = (provider.availableModels || []).filter(m => m && m.id && m.id.trim() !== '');
    const isTesting = testingProvider[provider.id];
    const result = testResult[provider.id];

    const getButtonIcon = () => {
        if (isTesting) {
            return <Loader2 className="h-4 w-4 animate-spin" />;
        }
        if (result?.success) {
            return <CheckCircle2 className="h-4 w-4 text-emerald-600/70" />;
        }
        if (result?.success === false) {
            return <XCircle className="h-4 w-4 text-red-500" />;
        }
        return <Zap className="h-4 w-4" />;
    };

    // If no models available, use simple button (will use default model)
    if (allModels.length === 0) {
        return (
            <TooltipProvider>
                <Tooltip>
                    <TooltipTrigger asChild>
                        <Button
                            variant="outline"
                            size="sm"
                            onClick={() => onTest(provider.id)}
                            disabled={disabled}
                            className="justify-center"
                            style={{ width: '3.5rem', height: '2.25rem', minHeight: '2.25rem', padding: 0 }}
                        >
                            {getButtonIcon()}
                        </Button>
                    </TooltipTrigger>
                    <TooltipContent>
                        <p>{t('providers.testConnection')}</p>
                    </TooltipContent>
                </Tooltip>
            </TooltipProvider>
        );
    }

    // Has models - show combobox
    return (
        <Popover open={open} onOpenChange={setOpen}>
            <TooltipProvider>
                <Tooltip>
                    <TooltipTrigger asChild>
                        <PopoverTrigger asChild>
                            <Button
                                variant="outline"
                                size="sm"
                                disabled={disabled}
                                className="justify-center gap-1"
                                style={{ width: '3.5rem', height: '2.25rem', minHeight: '2.25rem', padding: 0 }}
                            >
                                {getButtonIcon()}
                                <ChevronDown className="h-3 w-3 opacity-50" />
                            </Button>
                        </PopoverTrigger>
                    </TooltipTrigger>
                    <TooltipContent>
                        <p>{t('providers.testConnection')}</p>
                    </TooltipContent>
                </Tooltip>
            </TooltipProvider>
            <PopoverContent className="w-72 p-0" align="end">
                <Command>
                    <CommandInput placeholder={t('providers.selectModelToTest')} value={search} onValueChange={setSearch} />
                    <CommandList key={allModels.length}>
                        <CommandEmpty>{t('providers.noModelsFound')}</CommandEmpty>
                        <CommandGroup>
                            {allModels.map(model => {
                                // id/name may be objects from some provider APIs — coerce to
                                // strings before rendering, else React error #31 crashes the tab.
                                const modelId = extractModelId(model.id);
                                const displayName = getModelDisplayName(model);
                                return (
                                    <CommandItem
                                        key={modelId}
                                        value={`${displayName} ${modelId}`}
                                        onSelect={() => {
                                            setOpen(false);
                                            setSearch('');
                                            onTest(provider.id, modelId);
                                        }}
                                    >
                                        <span className="truncate">{displayName}</span>
                                        {displayName !== modelId && <span className="ml-2 text-xs text-muted-foreground truncate">{modelId}</span>}
                                    </CommandItem>
                                );
                            })}
                        </CommandGroup>
                    </CommandList>
                </Command>
            </PopoverContent>
        </Popover>
    );
}

/** Unit prices the Model Options dialog lets the user set (USD per million tokens). */
const PRICING_KEYS = ['input', 'output', 'cacheRead', 'cacheWrite'] as const;

// Thinking levels a user can declare for a model. `ultra` is left out: it is a
// Codex client preset, not a wire value, and bare endpoints reject it.
const CONFIGURABLE_REASONING_LEVELS = ['low', 'medium', 'high', 'xhigh', 'max'];
// Shown as the API names in every locale: they are what the endpoint's docs list.
const REASONING_LEVEL_LABELS: Record<string, string> = { low: 'Low', medium: 'Medium', high: 'High', xhigh: 'XHigh', max: 'Max' };
const STANDARD_REASONING_LEVELS = ['low', 'medium', 'high', 'xhigh'];
const normalizeLevels = (levels: string[] | undefined) => CONFIGURABLE_REASONING_LEVELS.filter(l => levels?.includes(l));
const sameLevels = (a: string[], b: string[]) => a.length === b.length && a.every((l, i) => l === b[i]);

export function NewProvidersSettings() {
    const { t } = useI18n();
    const { track } = useAnalytics();
    const { providers: rawProviders, mutate: refreshProviders } = useProvidersWithSync();
    const { mcpServers } = useMCPServers();
    const [providers, setProviders] = useState<ProviderWithModels[]>([]);
    const [activeTab, setActiveTab] = useState('');
    const activeTabInitialized = useRef(false);
    // Phone: the two-pane master/detail becomes a native list → drill-in.
    const isIOS = typeof document !== 'undefined' && document.body.dataset.platform === 'ios';
    const [mobileDetail, setMobileDetail] = useState(false);
    // Track providers currently being updated to prevent race condition with WebSocket sync
    const updatingProvidersRef = useRef<Set<string>>(new Set());
    const [showCustomDialog, setShowCustomDialog] = useState(false);
    const [customProvider, setCustomProvider] = useState<{
        name: string;
        baseURL: string;
        apiKey: string;
        apiFormat: 'openai-chat' | 'openai-responses' | 'anthropic';
        customHeaders: string;
        useMaxCompletionTokens: boolean;
        imageGenerationMode: 'sync' | 'async';
        icon: string | null;
    }>({
        customHeaders: '',
        name: '',
        baseURL: '',
        apiKey: '',
        apiFormat: 'openai-chat',
        useMaxCompletionTokens: false,
        imageGenerationMode: 'sync',
        icon: null,
    });
    const [showCustomACPDialog, setShowCustomACPDialog] = useState(false);
    const [customACPProvider, setCustomACPProvider] = useState({ name: '', acpCommand: '', acpArgs: '' });
    const [searchQuery, setSearchQuery] = useState('');
    const [providerSearchQuery, setProviderSearchQuery] = useState('');
    const deferredProviderSearchQuery = useDeferredValue(providerSearchQuery);
    // A record a built-in card does not claim (e.g. type "openai" on a gateway's
    // base URL, or a second record of a built-in type) is listed with the custom
    // providers — otherwise it exists and serves models but no row shows it.
    const customProvidersList = useMemo(() => {
        const claimed = new Set<string>();
        for (const predefined of PREDEFINED_PROVIDERS) {
            const match =
                providers.find(p => p.id === predefined.id) ??
                (predefined.type === 'acp' ? undefined : providers.find(p => p.type === predefined.type && (!p.baseURL || p.baseURL === predefined.baseURL)));
            if (match) claimed.add(match.id);
        }
        return providers.filter(p => p.type !== 'acp' && p.type !== 'plugin' && !claimed.has(p.id));
    }, [providers]);
    const customACPProvidersList = useMemo(() => providers.filter(p => p.type === 'acp' && !PREDEFINED_PROVIDERS.some(pp => pp.id === p.id)), [providers]);
    const pluginProvidersList = useMemo(() => providers.filter(p => p.type === 'plugin'), [providers]);
    // Providers that support Anthropic-compatible API (can be used as API source for Claude Code ACP)
    // Includes both native Anthropic-compatible providers and OpenAI-compatible providers (via local proxy)
    const anthropicCompatibleProviders = useMemo(
        () =>
            providers.filter(
                p =>
                    [
                        'anthropic',
                        'openrouter',
                        'moonshot',
                        'aihubmix',
                        'openai',
                        'deepseek',
                        'azure',
                        'volcengine',
                        'zai-coding-plan',
                        'kimi-coding-plan',
                        'custom',
                        'cloudflare-ai-gateway',
                    ].includes(p.type) &&
                    p.enabled &&
                    p.apiKey
            ),
        [providers]
    );
    // Providers that support OpenAI-compatible API (can be used as API source for Codex ACP)
    const openaiCompatibleProviders = useMemo(
        () =>
            providers.filter(
                p => ['openai', 'openrouter', 'aihubmix', 'deepseek', 'azure', 'moonshot', 'volcengine', 'custom'].includes(p.type) && p.enabled && p.apiKey
            ),
        [providers]
    );

    // Model options editing state
    const [editingModelOptions, setEditingModelOptions] = useState<{ providerId: string; model: ProviderModel } | null>(null);
    const [modelOptionsJson, setModelOptionsJson] = useState('');
    const [modelHeadersJson, setModelHeadersJson] = useState('');
    const [modelExtraBodyJson, setModelExtraBodyJson] = useState('');
    const [modelImageGenerationMode, setModelImageGenerationMode] = useState<'inherit' | 'sync' | 'async'>('inherit');
    const [modelOptionsError, setModelOptionsError] = useState<string | null>(null);
    // Model capabilities editing state
    const [editingCapabilities, setEditingCapabilities] = useState<ModelCapabilities>({});
    // Auto-detected capabilities from models.dev (for showing defaults in UI)
    const [autoDetectedCapabilities, setAutoDetectedCapabilities] = useState<ModelCapabilities>({});
    // The model's default thinking levels, and the ones being edited (both in scale order)
    const autoReasoningLevels = useMemo(() => {
        const auto = normalizeLevels(autoDetectedCapabilities.reasoningLevels);
        return auto.length ? auto : STANDARD_REASONING_LEVELS;
    }, [autoDetectedCapabilities.reasoningLevels]);
    const editingReasoningLevels = useMemo(() => {
        const edited = normalizeLevels(editingCapabilities.reasoningLevels);
        return edited.length ? edited : autoReasoningLevels;
    }, [editingCapabilities.reasoningLevels, autoReasoningLevels]);

    // Fetch models from provider API and store in database
    const fetchProviderModels = useCallback(async (providerId: string) => {
        // Mark provider as updating to prevent WebSocket sync from overwriting local state
        // This is important because fetchProviderModels triggers a WebSocket broadcast that
        // could cause mutate() to fetch stale data before the API response is processed
        updatingProvidersRef.current.add(providerId);

        setProviders(prev => prev.map(p => (p.id === providerId ? { ...p, isLoadingModels: true, modelsError: undefined } : p)));

        try {
            const response = await apiClient.fetchProviderModels(providerId);
            if (response.warning) {
                // e.g. custom provider without a /models endpoint: the fetch "succeeded"
                // by falling back to stored models — tell the user instead of a silent no-op.
                toast.warning(response.warning);
            }
            const modelsWithCapabilities: ModelWithCapabilities[] =
                response.models ||
                // `data` is typed string[], but some providers actually return an
                // array of model OBJECTS here. Treating each entry as a raw id then
                // left `id`/`name` holding an object, which later crashed the render
                // with React error #31 ("Objects are not valid as a React child").
                // Normalize every entry to a string id/name up front.
                response.data.map((item: unknown) => {
                    const id = extractModelId(item);
                    const rawName = item && typeof item === 'object' ? (item as Record<string, unknown>).name : undefined;
                    const name = extractModelId(rawName) || id;
                    return { id, name, capabilities: {}, isManual: false };
                });

            setProviders(prev =>
                prev.map(p =>
                    p.id === providerId
                        ? {
                              ...p,
                              availableModels: modelsWithCapabilities.map(m => ({ id: m.id, name: m.name, isManual: m.isManual })),
                              availableModelsWithCapabilities: modelsWithCapabilities,
                              isLoadingModels: false,
                              modelsError: undefined,
                              modelsErrorDetails: undefined,
                          }
                        : p
                )
            );
        } catch (error) {
            console.error('Failed to fetch models:', error);
            const errorWithDetails = error as Error & { details?: string };
            setProviders(prev =>
                prev.map(p =>
                    p.id === providerId
                        ? {
                              ...p,
                              isLoadingModels: false,
                              modelsError: error instanceof Error ? error.message : i18n.t('settings.providersUi.fetchModelsFailed'),
                              modelsErrorDetails: errorWithDetails.details,
                          }
                        : p
                )
            );
        } finally {
            // Clear the updating flag after a short delay to ensure WebSocket sync has settled
            setTimeout(() => {
                updatingProvidersRef.current.delete(providerId);
            }, 500);
        }
    }, []);

    // Transform raw providers to include model data from database
    // No auto-loading - user must click Fetch button to load models from provider API
    useEffect(() => {
        setProviders(prevTransformedProviders => {
            const transformedProviders = rawProviders.map(provider => {
                const transformed = prevTransformedProviders.find(p => p.id === provider.id);

                // Skip updating providers that are currently being updated (optimistic update in progress)
                // This prevents race condition where WebSocket sync overwrites the optimistic update
                if (updatingProvidersRef.current.has(provider.id) && transformed) {
                    return transformed;
                }

                // Initialize from provider.availableModels stored in database
                const storedAvailableModels = provider.availableModels || [];
                const defaultModelsWithCapabilities = storedAvailableModels.map(m => ({
                    id: m.id,
                    name: m.name || m.id,
                    capabilities: m.capabilities || {},
                    isManual: m.isManual,
                }));

                return {
                    ...provider,
                    models: provider.models || [],
                    availableModels: provider.availableModels || [],
                    availableModelsWithCapabilities: transformed?.availableModelsWithCapabilities || defaultModelsWithCapabilities,
                    isLoadingModels: transformed?.isLoadingModels || false,
                    modelsError: transformed?.modelsError,
                    modelsErrorDetails: transformed?.modelsErrorDetails,
                };
            });
            return transformedProviders;
        });
    }, [rawProviders]);

    // Reset model search query when switching providers
    useEffect(() => {
        setSearchQuery('');
    }, [activeTab]);

    // Auto-fill ACP command from predefined provider if empty
    useEffect(() => {
        providers.forEach(provider => {
            if (provider.type === 'acp' && !provider.acpCommand) {
                const predefined = PREDEFINED_PROVIDERS.find(p => p.id === provider.id);
                if (predefined && 'acpCommand' in predefined && predefined.acpCommand) {
                    handleAcpCommandChange(provider.id, predefined.acpCommand);
                    // Also fill args if empty
                    if ((!provider.acpArgs || provider.acpArgs.length === 0) && 'acpArgs' in predefined && predefined.acpArgs) {
                        handleAcpArgsChange(provider.id, predefined.acpArgs as string[]);
                    }
                }
            }
        });
    }, [providers]);

    const getProviderForPredefined = useCallback(
        (predefinedProvider: (typeof PREDEFINED_PROVIDERS)[number]) => {
            // First try to match by id (for predefined providers that were created with their predefined id)
            const byId = providers.find(p => p.id === predefinedProvider.id);
            if (byId) return byId;

            // For ACP providers, only match by ID (no fallback) since multiple ACP providers exist
            if (predefinedProvider.type === 'acp') {
                return undefined;
            }

            // Fallback: match by type for legacy providers or providers without matching id
            // Only match if baseURL is empty/default OR matches the predefined baseURL
            return providers.find(p => p.type === predefinedProvider.type && (!p.baseURL || p.baseURL === predefinedProvider.baseURL));
        },
        [providers]
    );

    const sortedPredefinedProviders = useMemo(
        () =>
            [...PREDEFINED_PROVIDERS].sort((a, b) => {
                const providerA = getProviderForPredefined(a);
                const providerB = getProviderForPredefined(b);
                const aEnabled = providerA?.enabled ? 1 : 0;
                const bEnabled = providerB?.enabled ? 1 : 0;

                if (aEnabled === bEnabled) {
                    return PREDEFINED_PROVIDER_ORDER[a.id] - PREDEFINED_PROVIDER_ORDER[b.id];
                }

                return bEnabled - aEnabled;
            }),
        [getProviderForPredefined]
    );

    const sortedCustomProviders = useMemo(
        () =>
            [...customProvidersList].sort((a, b) => {
                if (a.enabled === b.enabled) {
                    return safeProviderName(a).localeCompare(safeProviderName(b));
                }
                return a.enabled ? -1 : 1;
            }),
        [customProvidersList]
    );

    const sortedCustomACPProviders = useMemo(
        () =>
            [...customACPProvidersList].sort((a, b) => {
                if (a.enabled === b.enabled) {
                    return safeProviderName(a).localeCompare(safeProviderName(b));
                }
                return a.enabled ? -1 : 1;
            }),
        [customACPProvidersList]
    );

    const sortedPluginProviders = useMemo(
        () =>
            [...pluginProvidersList].sort((a, b) => {
                if (a.enabled === b.enabled) {
                    return safeProviderName(a).localeCompare(safeProviderName(b));
                }
                return a.enabled ? -1 : 1;
            }),
        [pluginProvidersList]
    );

    const sidebarProviders = useMemo(() => {
        const normalizedProviderSearch = deferredProviderSearchQuery.trim().toLowerCase();
        const filteredPredefinedProviders = sortedPredefinedProviders.filter(provider => {
            if (!normalizedProviderSearch) return true;
            return safeProviderName(provider).toLowerCase().includes(normalizedProviderSearch);
        });
        const filteredCustomProviders = sortedCustomProviders.filter(provider => {
            if (!normalizedProviderSearch) return true;
            return safeProviderName(provider).toLowerCase().includes(normalizedProviderSearch);
        });
        const filteredCustomACPProviders = sortedCustomACPProviders.filter(provider => {
            if (!normalizedProviderSearch) return true;
            return safeProviderName(provider).toLowerCase().includes(normalizedProviderSearch);
        });
        const filteredPluginProviders = sortedPluginProviders.filter(provider => {
            if (!normalizedProviderSearch) return true;
            return safeProviderName(provider).toLowerCase().includes(normalizedProviderSearch);
        });

        return [
            ...filteredPredefinedProviders.map(provider => ({
                type: 'predefined' as const,
                id: provider.id,
                label: provider.name,
                providerType: provider.type,
                providerDef: provider,
                providerInstance: getProviderForPredefined(provider),
            })),
            ...filteredCustomProviders.map(provider => ({
                type: 'custom' as const,
                id: provider.id,
                label: provider.name,
                providerType: 'custom' as const,
                providerInstance: provider,
            })),
            ...filteredCustomACPProviders.map(provider => ({
                type: 'customACP' as const,
                id: provider.id,
                label: provider.name,
                providerType: 'acp' as const,
                providerInstance: provider,
            })),
            ...filteredPluginProviders.map(provider => ({
                type: 'plugin' as const,
                id: provider.id,
                label: provider.name,
                providerType: 'plugin' as const,
                providerInstance: provider,
            })),
        ].sort((a, b) => {
            const aEnabled = a.providerInstance?.enabled ? 1 : 0;
            const bEnabled = b.providerInstance?.enabled ? 1 : 0;
            if (aEnabled !== bEnabled) {
                return bEnabled - aEnabled;
            }

            // Type priority: predefined > plugin > custom > customACP
            const typeOrder = { predefined: 0, plugin: 1, custom: 2, customACP: 3 };
            if (a.type !== b.type) {
                return typeOrder[a.type] - typeOrder[b.type];
            }

            if (a.type === 'predefined' && b.type === 'predefined') {
                return PREDEFINED_PROVIDER_ORDER[a.id] - PREDEFINED_PROVIDER_ORDER[b.id];
            }

            return a.label.localeCompare(b.label);
        });
    }, [
        deferredProviderSearchQuery,
        sortedPredefinedProviders,
        sortedCustomProviders,
        sortedCustomACPProviders,
        sortedPluginProviders,
        getProviderForPredefined,
    ]);

    // Initialize activeTab to the first enabled provider (respecting UI sort order), or fallback to 'openai'
    useEffect(() => {
        if (activeTabInitialized.current || sidebarProviders.length === 0) return;

        // Find the first enabled provider (sidebarProviders is already sorted: enabled first, predefined > custom > customACP)
        const firstEnabled = sidebarProviders.find(p => p.providerInstance?.enabled);
        if (firstEnabled) {
            setActiveTab(firstEnabled.id);
        } else {
            // Fallback to 'openai' if no enabled provider found
            setActiveTab('openai');
        }
        activeTabInitialized.current = true;
    }, [sidebarProviders]);

    const handleProviderToggle = async (providerId: string, enabled: boolean) => {
        // Optimistically update local state so UI reflects the change immediately
        setProviders(prev => prev.map(p => (p.id === providerId ? { ...p, enabled } : p)));
        try {
            await apiClient.updateProvider(providerId, { enabled });
            // Track built-in provider activation
            if (enabled) {
                const provider = providers.find(p => p.id === providerId);
                if (provider && provider.type !== 'custom') {
                    track(AnalyticsEvents.PROVIDER_BUILTIN_ACTIVATED, {
                        provider_id: providerId,
                        provider_type: provider.type,
                    });
                }
            }
        } catch (error) {
            console.error('Failed to toggle provider:', error);
            // Revert optimistic update on failure
            setProviders(prev => prev.map(p => (p.id === providerId ? { ...p, enabled: !enabled } : p)));
        }
    };

    const handleProviderIconChange = async (providerId: string, icon: string | null) => {
        // Optimistically update local state so the sidebar/model lists reflect immediately
        setProviders(prev => prev.map(p => (p.id === providerId ? { ...p, icon } : p)));
        try {
            await apiClient.updateProvider(providerId, { icon });
        } catch (error) {
            console.error('Failed to update provider icon:', error);
        }
    };

    const handleApiKeyChange = async (providerId: string, apiKey: string) => {
        // Optimistically update local state so UI reflects the change immediately
        // (e.g., models section renders as soon as apiKey becomes truthy after OAuth)
        setProviders(prev => prev.map(p => (p.id === providerId ? { ...p, apiKey } : p)));
        try {
            await apiClient.updateProvider(providerId, { apiKey });
        } catch (error) {
            console.error('Failed to update API key:', error);
        }
    };

    const handleBaseURLChange = async (providerId: string, baseURL: string) => {
        try {
            // Use null instead of undefined to ensure empty string is sent to backend
            await apiClient.updateProvider(providerId, { baseURL: baseURL || null });
        } catch (error) {
            console.error('Failed to update base URL:', error);
        }
    };

    const handleApiVersionChange = async (providerId: string, apiVersion: string) => {
        try {
            await apiClient.updateProvider(providerId, { apiVersion: apiVersion || null });
        } catch (error) {
            console.error('Failed to update API version:', error);
        }
    };

    const handleIsResponseAPIChange = async (providerId: string, isResponseAPI: boolean) => {
        try {
            await apiClient.updateProvider(providerId, { isResponseAPI });
        } catch (error) {
            console.error('Failed to update Response API setting:', error);
        }
    };

    const handleCustomHeadersChange = async (providerId: string, customHeaders: string) => {
        try {
            await apiClient.updateProvider(providerId, { customHeaders: customHeaders || null });
        } catch (error) {
            console.error('Failed to update custom headers:', error);
        }
    };

    const handleImageGenerationModeChange = async (providerId: string, imageGenerationMode: 'sync' | 'async') => {
        setProviders(prev => prev.map(p => (p.id === providerId ? { ...p, imageGenerationMode } : p)));
        try {
            await apiClient.updateProvider(providerId, { imageGenerationMode });
        } catch (error) {
            console.error('Failed to update image generation mode:', error);
            await refreshProviders();
        }
    };

    const handleApiFormatChange = async (providerId: string, apiFormat: 'openai-chat' | 'openai-responses' | 'anthropic') => {
        try {
            await apiClient.updateProvider(providerId, { apiFormat });
        } catch (error) {
            console.error('Failed to update API format:', error);
        }
    };

    const handleUseMaxCompletionTokensChange = async (providerId: string, useMaxCompletionTokens: boolean) => {
        try {
            await apiClient.updateProvider(providerId, { useMaxCompletionTokens });
        } catch (error) {
            console.error('Failed to update max_completion_tokens setting:', error);
        }
    };

    // ACP Provider handlers
    const handleAcpCommandChange = async (providerId: string, acpCommand: string) => {
        try {
            await apiClient.updateProvider(providerId, { acpCommand: acpCommand || null });
        } catch (error) {
            console.error('Failed to update ACP command:', error);
        }
    };

    const handleAcpArgsChange = async (providerId: string, acpArgs: string[]) => {
        try {
            await apiClient.updateProvider(providerId, { acpArgs });
        } catch (error) {
            console.error('Failed to update ACP args:', error);
        }
    };

    const handleAcpMcpServerIdsChange = async (providerId: string, acpMcpServerIds: string[]) => {
        try {
            await apiClient.updateProvider(providerId, { acpMcpServerIds });
        } catch (error) {
            console.error('Failed to update ACP MCP server IDs:', error);
        }
    };

    const handleAcpAuthMethodIdChange = async (providerId: string, acpAuthMethodId: string | null) => {
        try {
            await apiClient.updateProvider(providerId, { acpAuthMethodId });
        } catch (error) {
            console.error('Failed to update ACP auth method ID:', error);
        }
    };

    const handleAcpApiProviderIdChange = async (providerId: string, acpApiProviderId: string | null) => {
        try {
            // When switching API provider, reset model mapping and enabled models
            // since they are specific to the previous API provider
            await apiClient.updateProvider(providerId, {
                acpApiProviderId,
                acpModelMapping: null,
                models: [],
            });
        } catch (error) {
            console.error('Failed to update ACP API provider ID:', error);
        }
    };

    const handleAcpModelMappingChange = async (
        providerId: string,
        field: 'defaultModel' | 'opusModel' | 'sonnetModel' | 'haikuModel' | 'subagentModel',
        value: string
    ) => {
        const provider = providers.find(p => p.id === providerId);
        const currentMapping = provider?.acpModelMapping || {};
        const newMapping = { ...currentMapping, [field]: value || undefined };
        // Remove empty fields
        Object.keys(newMapping).forEach(key => {
            if (!newMapping[key as keyof typeof newMapping]) {
                delete newMapping[key as keyof typeof newMapping];
            }
        });
        try {
            await apiClient.updateProvider(providerId, {
                acpModelMapping: Object.keys(newMapping).length > 0 ? newMapping : null,
            });
        } catch (error) {
            console.error('Failed to update ACP model mapping:', error);
        }
    };

    const handleProviderNameChange = async (providerId: string, name: string) => {
        try {
            await apiClient.updateProvider(providerId, { name });
        } catch (error) {
            console.error('Failed to update provider name:', error);
        }
    };

    const handleModelToggle = async (providerId: string, modelId: string, enabled: boolean) => {
        // Mark provider as updating to prevent WebSocket sync from overwriting optimistic update
        updatingProvidersRef.current.add(providerId);

        // Update local state immediately for responsive UI
        // provider.models is now string[] of enabled model IDs
        let updatedModels: string[] = [];
        setProviders(prev =>
            prev.map(p => {
                if (p.id === providerId) {
                    const currentModels = p.models || [];
                    if (enabled) {
                        // Add the model ID to enabled list (once — it may already be there)
                        updatedModels = currentModels.includes(modelId) ? currentModels : [...currentModels, modelId];
                    } else {
                        // Remove the model ID from enabled list
                        updatedModels = currentModels.filter(id => id !== modelId);
                    }
                    return { ...p, models: updatedModels };
                }
                return p;
            })
        );

        // Save to backend
        try {
            await apiClient.updateProviderModels(providerId, updatedModels);
        } catch (error) {
            console.error('Failed to update provider models:', error);
            // Revert local state on error
            setProviders(prev =>
                prev.map(p => {
                    if (p.id === providerId) {
                        const currentModels = p.models || [];
                        if (enabled) {
                            // Revert: remove the model we just added
                            return { ...p, models: currentModels.filter(id => id !== modelId) };
                        } else {
                            // Revert: add back the model we just removed
                            return { ...p, models: [...currentModels, modelId] };
                        }
                    }
                    return p;
                })
            );
        } finally {
            // Clear the updating flag after a short delay to ensure WebSocket sync has settled
            setTimeout(() => {
                updatingProvidersRef.current.delete(providerId);
            }, 500);
        }
    };

    // Handle opening model options editor
    const handleEditModelOptions = async (providerId: string, model: ProviderModel) => {
        setEditingModelOptions({ providerId, model });
        setModelOptionsError(null);

        // Get capabilities from availableModelsWithCapabilities
        const provider = providers.find(p => p.id === providerId);

        // Get providerOptions from availableModels (now the single source of truth)
        // provider.models is now string[] of enabled IDs
        const availableModel = provider?.availableModels.find(m => m.id === model.id);
        const existingOptions = availableModel?.providerOptions || model.providerOptions;
        setModelOptionsJson(existingOptions ? JSON.stringify(existingOptions, null, 2) : '{\n  \n}');
        setModelHeadersJson(availableModel?.customHeaders ? availableModel.customHeaders : '');
        setModelExtraBodyJson(availableModel?.extraBody ? availableModel.extraBody : '');
        setModelImageGenerationMode(availableModel?.imageGenerationMode ?? 'inherit');
        let modelWithCaps = provider?.availableModelsWithCapabilities.find(m => m.id === model.id);

        // If autoDetectedCapabilities is not available locally, fetch from API
        // This can happen when page loads from stored data before user clicks "Fetch Models"
        if (!modelWithCaps?.autoDetectedCapabilities || Object.keys(modelWithCaps.autoDetectedCapabilities).length === 0) {
            try {
                const response = await apiClient.getProviderModels(providerId);
                const modelsWithCaps = response.models || [];
                const fetchedModel = modelsWithCaps.find(m => m.id === model.id);

                if (fetchedModel?.autoDetectedCapabilities) {
                    // Update local state with fetched capabilities
                    setProviders(prev =>
                        prev.map(p =>
                            p.id === providerId
                                ? {
                                      ...p,
                                      availableModelsWithCapabilities: p.availableModelsWithCapabilities.map(m =>
                                          m.id === model.id
                                              ? {
                                                    ...m,
                                                    autoDetectedCapabilities: fetchedModel.autoDetectedCapabilities,
                                                    capabilities: fetchedModel.capabilities || m.capabilities,
                                                }
                                              : m
                                      ),
                                  }
                                : p
                        )
                    );
                    modelWithCaps = fetchedModel;
                }
            } catch (error) {
                console.error('Failed to fetch auto-detected capabilities:', error);
            }
        }

        // Auto-detected capabilities (pure value from models.dev, without user overrides)
        const detectedCaps = modelWithCaps?.autoDetectedCapabilities || {};
        setAutoDetectedCapabilities(detectedCaps);

        // Merged capabilities (auto-detected + user overrides) - this is what we display initially
        const mergedCaps = modelWithCaps?.capabilities || {};
        setEditingCapabilities(mergedCaps);
    };

    // Handle saving model options
    const handleSaveModelOptions = async () => {
        if (!editingModelOptions) return;

        const { providerId, model } = editingModelOptions;

        // Parse and validate JSON
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        let parsedOptions: Record<string, any> | undefined;
        const trimmedJson = modelOptionsJson.trim();
        if (trimmedJson && trimmedJson !== '{}' && trimmedJson !== '{\n  \n}') {
            try {
                parsedOptions = JSON.parse(trimmedJson);
                if (typeof parsedOptions !== 'object' || Array.isArray(parsedOptions)) {
                    setModelOptionsError(i18n.t('settings.providersUi.providerOptionsMustBeObject'));
                    return;
                }
            } catch (e) {
                setModelOptionsError(i18n.t('settings.providersUi.invalidJson'));
                return;
            }
        }

        // Validate per-model custom headers (JSON object of string values)
        let headersStr: string | null = null;
        const trimmedHeaders = modelHeadersJson.trim();
        if (trimmedHeaders && trimmedHeaders !== '{}' && trimmedHeaders !== '{\n  \n}') {
            try {
                const parsedHeaders = JSON.parse(trimmedHeaders);
                if (typeof parsedHeaders !== 'object' || Array.isArray(parsedHeaders) || parsedHeaders === null) {
                    setModelOptionsError(i18n.t('settings.providersUi.customHeadersMustBeObject'));
                    return;
                }
                headersStr = JSON.stringify(parsedHeaders);
            } catch {
                setModelOptionsError(i18n.t('settings.providersUi.invalidJsonHeaders'));
                return;
            }
        }

        // Validate per-model extra body (JSON object)
        let extraBodyStr: string | null = null;
        const trimmedExtraBody = modelExtraBodyJson.trim();
        if (trimmedExtraBody && trimmedExtraBody !== '{}' && trimmedExtraBody !== '{\n  \n}') {
            try {
                const parsedBody = JSON.parse(trimmedExtraBody);
                if (typeof parsedBody !== 'object' || Array.isArray(parsedBody) || parsedBody === null) {
                    setModelOptionsError(i18n.t('settings.providersUi.extraBodyMustBeObject'));
                    return;
                }
                extraBodyStr = JSON.stringify(parsedBody);
            } catch {
                setModelOptionsError(i18n.t('settings.providersUi.invalidJsonExtraBody'));
                return;
            }
        }

        // Update the model with new providerOptions and capabilities
        const provider = providers.find(p => p.id === providerId);
        if (!provider) return;

        // Calculate user overrides - only save values that differ from auto-detected
        const userOverrides: ModelCapabilities = {};
        const capKeys: (keyof ModelCapabilities)[] = ['vision', 'imageOutput', 'functionCalling', 'reasoning', 'embedding', 'contextWindow', 'maxOutputTokens'];
        for (const key of capKeys) {
            const editedValue = editingCapabilities[key];
            const autoValue = autoDetectedCapabilities[key];
            // Only save if user explicitly set a different value
            if (editedValue !== undefined && editedValue !== autoValue) {
                // eslint-disable-next-line @typescript-eslint/no-explicit-any
                (userOverrides as any)[key] = editedValue;
            }
        }
        // Unit prices are per field: keep only the ones the user changed, so the
        // auto-detected price for the others still applies (0 is a real value —
        // a plan that includes the tokens).
        const pricingOverride: Record<string, number> = {};
        for (const key of PRICING_KEYS) {
            const editedValue = editingCapabilities.pricing?.[key];
            if (editedValue !== undefined && editedValue !== autoDetectedCapabilities.pricing?.[key]) pricingOverride[key] = editedValue;
        }
        if (Object.keys(pricingOverride).length > 0) userOverrides.pricing = pricingOverride;
        // Thinking levels: saved only when they differ from the model's default scale.
        if (editingCapabilities.reasoning && !sameLevels(editingReasoningLevels, autoReasoningLevels)) {
            userOverrides.reasoningLevels = editingReasoningLevels;
        }

        // Use null (not undefined) to explicitly clear capabilityOverrides when reset to default.
        // undefined gets stripped by JSON.stringify, but null is preserved and signals "clear".
        const newCapabilities = Object.keys(userOverrides).length > 0 ? userOverrides : null;

        // Update availableModels (now the single source of truth for model data)
        // provider.models is now string[] of enabled IDs - no need to update it here
        // Use 'capabilityOverrides' to explicitly mark this as user override (not merged value)
        const updatedAvailableModels = provider.availableModels.map(m => {
            if (m.id === model.id) {
                // For the edited model, explicitly set capabilityOverrides
                // null means "reset to default" (clear overrides), object means user customizations
                // eslint-disable-next-line @typescript-eslint/no-explicit-any
                const updated: any = {
                    ...m,
                    providerOptions: parsedOptions,
                    capabilityOverrides: newCapabilities,
                    customHeaders: headersStr,
                    extraBody: extraBodyStr,
                    imageGenerationMode: modelImageGenerationMode === 'inherit' ? null : modelImageGenerationMode,
                };
                // Remove the old capabilities field to avoid confusion
                delete updated.capabilities;
                return updated;
            }
            return m;
        });

        // Also update availableModelsWithCapabilities for UI display (merged value)
        const updatedAvailableModelsWithCapabilities = provider.availableModelsWithCapabilities.map(m =>
            m.id === model.id ? { ...m, capabilities: editingCapabilities } : m
        );

        // Update local state - models stays unchanged (it's just string[])
        setProviders(prev =>
            prev.map(p =>
                p.id === providerId
                    ? {
                          ...p,
                          availableModels: updatedAvailableModels,
                          availableModelsWithCapabilities: updatedAvailableModelsWithCapabilities,
                      }
                    : p
            )
        );

        // Save to backend - pass existing models (unchanged) and updated availableModels
        try {
            await apiClient.updateProviderModels(providerId, provider.models, updatedAvailableModels);
            setEditingModelOptions(null);
        } catch (error) {
            console.error('Failed to update model options:', error);
            setModelOptionsError(i18n.t('settings.providersUi.saveOptionsFailed'));
        }
    };

    const createPredefinedProvider = async (predefinedProvider: {
        id: string;
        name: string;
        type:
            | 'openai'
            | 'anthropic'
            | 'google'
            | 'aihubmix'
            | 'openrouter'
            | 'deepseek'
            | 'copilot'
            | 'azure'
            | 'moonshot'
            | 'volcengine'
            | 'custom'
            | 'acp'
            | 'claude-subscription'
            | 'zai-coding-plan'
            | 'kimi-coding-plan'
            | 'opencode-go'
            | 'cloudflare-ai-gateway'
            | 'ollama';
        baseURL: string;
        // ACP-specific optional fields
        acpCommand?: string;
        acpArgs?: string[];
    }) => {
        try {
            await apiClient.createProvider({
                id: predefinedProvider.id,
                name: predefinedProvider.name,
                type: predefinedProvider.type,
                apiKey:
                    predefinedProvider.type === 'acp'
                        ? 'acp-provider'
                        : predefinedProvider.type === 'ollama'
                          ? 'ollama'
                          : predefinedProvider.id === 'magpie'
                            ? MAGPIE_GATEWAY_API_KEY
                            : '', // ACP/Ollama/magpie's local gateway don't need API keys
                baseURL: predefinedProvider.baseURL || undefined,
                ...(predefinedProvider.id === 'magpie' && { apiFormat: 'openai-chat' as const, icon: 'magpie' }),
                models: [],
                enabled: true,
                // ACP-specific fields
                ...(predefinedProvider.type === 'acp' && {
                    acpCommand: predefinedProvider.acpCommand || undefined,
                    acpArgs: predefinedProvider.acpArgs || [],
                }),
            });
        } catch (error) {
            console.error('Failed to create provider:', error);
        }
    };

    const createCustomProvider = async () => {
        if (!customProvider.name.trim() || !customProvider.baseURL.trim()) {
            return;
        }

        try {
            const newProvider = await apiClient.createProvider({
                name: customProvider.name.trim(),
                type: 'custom',
                apiKey: customProvider.apiKey.trim() || '',
                baseURL: customProvider.baseURL.trim(),
                apiFormat: customProvider.apiFormat,
                useMaxCompletionTokens: customProvider.useMaxCompletionTokens,
                customHeaders: customProvider.customHeaders.trim() || null,
                imageGenerationMode: customProvider.imageGenerationMode,
                icon: customProvider.icon,
                models: [],
                enabled: true,
            });
            // Track custom provider creation
            track(AnalyticsEvents.PROVIDER_CUSTOM_ADDED, {
                provider_name: customProvider.name.trim(),
            });
            setCustomProvider({
                name: '',
                baseURL: '',
                apiKey: '',
                apiFormat: 'openai-chat',
                customHeaders: '',
                useMaxCompletionTokens: false,
                imageGenerationMode: 'sync',
                icon: null,
            });
            setShowCustomDialog(false);
            // Switch to the newly created provider
            setActiveTab(newProvider.id);
        } catch (error) {
            console.error('Failed to create custom provider:', error);
        }
    };

    const createCustomACPProvider = async () => {
        if (!customACPProvider.name.trim() || !customACPProvider.acpCommand.trim()) {
            return;
        }

        try {
            const newProvider = await apiClient.createProvider({
                name: customACPProvider.name.trim(),
                type: 'acp',
                apiKey: 'acp-provider', // ACP providers don't need API keys
                baseURL: '',
                models: [],
                enabled: true,
                acpCommand: customACPProvider.acpCommand.trim(),
                acpArgs: customACPProvider.acpArgs.split(' ').filter(Boolean),
            });
            setCustomACPProvider({ name: '', acpCommand: '', acpArgs: '' });
            setShowCustomACPDialog(false);
            // Switch to the newly created provider
            setActiveTab(newProvider.id);
        } catch (error) {
            console.error('Failed to create custom ACP provider:', error);
        }
    };

    const deleteProvider = async (providerId: string) => {
        if (!confirm(t('settings.providers.deleteProviderConfirm'))) return;

        try {
            await apiClient.deleteProvider(providerId);
        } catch (error) {
            console.error('Failed to delete provider:', error);
        }
    };

    const deferredSearchQuery = useDeferredValue(searchQuery);
    const filteredModels = useCallback(
        (availableModels: ProviderModel[], enabledModelIds: string[]) => {
            // Merge availableModels with orphaned enabled models (IDs not in availableModels)
            // This ensures enabled models that are no longer available (e.g., after BaseURL change) can still be shown and disabled
            // Filter out invalid models and extract proper string IDs - this handles:
            // 1. Provider APIs returning malformed model data without id/name fields
            // 2. APIs returning nested object IDs (e.g., { id: { name: "..." } })
            // 3. Numeric IDs that need to be converted to strings
            const validAvailableModels = availableModels.filter(m => m && extractModelId(m.id).length > 0);
            const availableModelIdSet = new Set(validAvailableModels.map(m => extractModelId(m.id)));
            // Filter and normalize enabledModelIds - some APIs may return numeric IDs
            const validEnabledModelIds = enabledModelIds.filter(id => id != null).map(id => extractModelId(id));
            const orphanedEnabledModelIds = validEnabledModelIds.filter(id => !availableModelIdSet.has(id));
            // Create minimal ProviderModel objects for orphaned models
            const orphanedModels: ProviderModel[] = orphanedEnabledModelIds.map(id => ({ id, name: id }));
            const mergedModels = [...validAvailableModels, ...orphanedModels];

            const searchLower = (deferredSearchQuery ?? '').toLowerCase();
            const filtered = mergedModels.filter(model => (extractModelId(model.id) ?? '').toLowerCase().includes(searchLower));

            // Sort models: enabled models first, then disabled models
            const enabledIdSet = new Set(validEnabledModelIds);
            return filtered.sort((a, b) => {
                const aId = extractModelId(a.id);
                const bId = extractModelId(b.id);
                const aEnabled = enabledIdSet.has(aId);
                const bEnabled = enabledIdSet.has(bId);

                if (aEnabled && !bEnabled) return -1;
                if (!aEnabled && bEnabled) return 1;
                return aId.localeCompare(bId); // Alphabetical order within same group
            });
        },
        [deferredSearchQuery]
    );

    const [showApiKey, setShowApiKey] = useState<Record<string, boolean>>({});
    const [manualModelInput, setManualModelInput] = useState<Record<string, { id: string; name: string }>>({});
    const [testingProvider, setTestingProvider] = useState<Record<string, boolean>>({});
    const [testResult, setTestResult] = useState<Record<string, { success: boolean; error?: string; latencyMs?: number; modelId?: string } | null>>({});
    const [connectingPluginProvider, setConnectingPluginProvider] = useState<string | null>(null);
    const [refreshingQuotasProvider, setRefreshingQuotasProvider] = useState<string | null>(null);

    const handleAddManualModel = async (providerId: string) => {
        const input = manualModelInput[providerId];
        const modelId = input?.id?.trim();
        const modelName = input?.name?.trim() || modelId;
        if (!modelId) return;

        const provider = providers.find(p => p.id === providerId);
        if (!provider) return;

        // Check if model already exists
        const existingAvailableModels = provider.availableModels || [];
        if (existingAvailableModels.some(m => m.id === modelId)) {
            setManualModelInput(prev => ({ ...prev, [providerId]: { id: '', name: '' } }));
            return;
        }

        // Add new manual model to availableModels
        const newModel = { id: modelId, name: modelName, isManual: true };
        const updatedAvailableModels = [...existingAvailableModels, newModel];

        // Update provider's availableModels via API
        try {
            await apiClient.updateProvider(providerId, { availableModels: updatedAvailableModels });

            // Update local state
            setProviders(prev =>
                prev.map(p =>
                    p.id === providerId
                        ? {
                              ...p,
                              availableModels: updatedAvailableModels,
                              availableModelsWithCapabilities: [
                                  ...p.availableModelsWithCapabilities,
                                  { id: modelId, name: modelName, capabilities: {}, isManual: true },
                              ],
                          }
                        : p
                )
            );
            setManualModelInput(prev => ({ ...prev, [providerId]: { id: '', name: '' } }));
        } catch (error) {
            console.error('Failed to add model:', error);
        }
    };

    const handleDeleteManualModel = async (providerId: string, modelId: string) => {
        const provider = providers.find(p => p.id === providerId);
        if (!provider) return;

        // Only allow deleting manual models
        const modelToDelete = provider.availableModelsWithCapabilities.find(m => m.id === modelId);
        if (!modelToDelete?.isManual) return;

        // Remove model from availableModels
        const updatedAvailableModels = provider.availableModels.filter(m => m.id !== modelId);

        // Also remove from enabled models if it was enabled
        // provider.models is now string[] of enabled model IDs
        const updatedEnabledModels = provider.models.filter(id => id !== modelId);

        try {
            await apiClient.updateProvider(providerId, {
                availableModels: updatedAvailableModels,
                models: updatedEnabledModels,
            });

            // Update local state
            setProviders(prev =>
                prev.map(p =>
                    p.id === providerId
                        ? {
                              ...p,
                              availableModels: updatedAvailableModels,
                              availableModelsWithCapabilities: p.availableModelsWithCapabilities.filter(m => m.id !== modelId),
                              models: updatedEnabledModels,
                          }
                        : p
                )
            );
        } catch (error) {
            console.error('Failed to delete model:', error);
        }
    };

    const getProviderStatusMeta = (provider?: ProviderWithModels) => {
        if (!provider) {
            return { label: t('providerStatus.notConfigured'), dotClass: 'bg-gray-300 dark:bg-gray-600' };
        }
        if (provider.enabled) {
            return { label: t('providerStatus.active'), dotClass: 'bg-primary' };
        }
        return { label: t('providerStatus.disabled'), dotClass: 'bg-gray-300 dark:bg-gray-600' };
    };

    const toggleApiKeyVisibility = (providerId: string) => {
        setShowApiKey(prev => ({ ...prev, [providerId]: !prev[providerId] }));
    };

    const handleTestProvider = async (providerId: string, modelId?: string) => {
        // Check if provider has at least one enabled model (unless a specific modelId is provided)
        const provider = providers.find(p => p.id === providerId);
        if (provider && provider.models.length === 0 && !modelId) {
            toast.warning(t('providers.noModelsEnabled'));
            return;
        }

        setTestingProvider(prev => ({ ...prev, [providerId]: true }));
        setTestResult(prev => ({ ...prev, [providerId]: null }));

        try {
            const result = await apiClient.testProvider(providerId, modelId);
            setTestResult(prev => ({ ...prev, [providerId]: result }));
        } catch (error) {
            setTestResult(prev => ({
                ...prev,
                [providerId]: {
                    success: false,
                    error: error instanceof Error ? error.message : i18n.t('settings.providersUi.testFailed'),
                    modelId,
                },
            }));
        } finally {
            setTestingProvider(prev => ({ ...prev, [providerId]: false }));
        }
    };

    return (
        <div className="flex h-full min-h-0 min-w-0 w-full flex-col overflow-hidden pl-1 pt-1">
            <RemoteSignInDialog
                active={!!connectingPluginProvider}
                providerName={pluginProvidersList.find(p => p.id === connectingPluginProvider)?.name ?? ''}
            />
            {/* Header — hidden on the phone's drill-in detail view */}
            <div className={cn('mb-6 flex-shrink-0 gap-3', isIOS ? 'flex flex-col' : 'flex items-center', isIOS && mobileDetail && 'hidden')}>
                <div className={cn('relative flex', isIOS ? 'w-full' : 'min-w-[8rem] max-w-[16rem] flex-1')}>
                    <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-gray-400" />
                    <Input
                        placeholder={t('settings.providers.searchProvidersPlaceholder') || 'Search providers...'}
                        value={providerSearchQuery}
                        onChange={e => setProviderSearchQuery(e.target.value)}
                        className="pl-10"
                    />
                </div>
                <div className={cn('flex-shrink-0 flex gap-2', isIOS ? 'w-full' : 'ml-auto')}>
                    <Button variant="outline" className={isIOS ? 'flex-1' : ''} onClick={() => setShowCustomACPDialog(true)}>
                        <Terminal className="h-4 w-4 mr-1.5" />
                        {isIOS ? i18n.t('settings.providersUi.customAcpShort') : i18n.t('settings.providersUi.addCustomAcpProvider')}
                    </Button>
                    <Button className={isIOS ? 'flex-1' : ''} onClick={() => setShowCustomDialog(true)}>
                        {isIOS ? i18n.t('settings.providersUi.custom') : i18n.t('settings.providersUi.addCustomProvider')}
                    </Button>
                </div>
            </div>

            <div className="flex-1 min-h-0 min-w-0 overflow-hidden">
                <Tabs
                    value={activeTab}
                    orientation="vertical"
                    onValueChange={setActiveTab}
                    className={cn('flex h-full min-h-0 min-w-0 w-full', isIOS ? 'flex-col gap-0' : 'flex-row items-stretch gap-6')}
                >
                    <div
                        className={cn(
                            'flex max-h-full min-h-0 flex-shrink-0 flex-col overflow-hidden',
                            isIOS ? cn('w-full', mobileDetail && 'hidden') : 'w-64 rounded-xl border border-border/50 bg-white/60 dark:bg-background shadow-sm'
                        )}
                    >
                        <TabsList
                            className={cn(
                                'flex min-h-0 flex-1 flex-col overflow-y-auto overflow-x-hidden rounded-none bg-transparent',
                                isIOS ? 'gap-2 p-0' : 'gap-2 p-2'
                            )}
                        >
                            {sidebarProviders.map(item => {
                                const statusMeta = getProviderStatusMeta(item.providerInstance);
                                return (
                                    <TabsTrigger
                                        key={item.id}
                                        value={item.id}
                                        onClick={() => isIOS && setMobileDetail(true)}
                                        className={cn(
                                            'w-full justify-between rounded-lg border bg-white/70 dark:bg-background text-left data-[state=active]:border-primary data-[state=active]:bg-primary/10',
                                            isIOS ? 'px-4 py-3.5 active:bg-muted' : 'px-3 py-3'
                                        )}
                                    >
                                        <div className="flex w-full items-center gap-3">
                                            <ProviderLogo
                                                providerType={item.providerType}
                                                icon={item.providerInstance?.icon || (item.id === 'magpie' ? 'magpie' : undefined)}
                                                className="size-5 text-foreground/60"
                                            />
                                            <div className="flex flex-1 min-w-0 items-center gap-2 text-sm font-semibold">
                                                <span className="truncate">{item.label}</span>
                                                {item.type === 'custom' && (
                                                    <Badge variant="secondary" className="ml-auto shrink-0 text-[10px] uppercase tracking-wide">
                                                        {i18n.t('settings.providersUi.custom')}
                                                    </Badge>
                                                )}
                                                {item.type === 'customACP' && (
                                                    <Badge variant="secondary" className="ml-auto shrink-0 text-[10px] uppercase tracking-wide">
                                                        ACP
                                                    </Badge>
                                                )}
                                            </div>
                                            <span className={`h-2.5 w-2.5 shrink-0 rounded-full ${statusMeta.dotClass}`} />
                                            {isIOS && <ChevronRight className="h-4 w-4 shrink-0 text-muted-foreground/50" />}
                                        </div>
                                    </TabsTrigger>
                                );
                            })}
                        </TabsList>
                        {/* Hint pinned to the bottom of the scrollable provider list */}
                        <div className="flex flex-shrink-0 items-start gap-1.5 border-t border-border/50 px-3 py-2.5 text-xs text-muted-foreground">
                            <Info className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                            <span>
                                {(() => {
                                    const hint = t('settings.providers.pluginHint', "Can't find a provider? Install the plugin from the Plugins page first.");
                                    const idx = hint.indexOf('Plugins');
                                    if (idx === -1) return hint;
                                    return (
                                        <>
                                            {hint.slice(0, idx)}
                                            <button
                                                type="button"
                                                onClick={() => {
                                                    (window as { __almaPendingPluginCategory?: string }).__almaPendingPluginCategory = 'provider';
                                                    window.dispatchEvent(new CustomEvent('settings:navigate', { detail: { tabId: 'plugins' } }));
                                                }}
                                                className="font-medium text-primary underline-offset-2 hover:underline"
                                            >
                                                Plugins
                                            </button>
                                            {hint.slice(idx + 'Plugins'.length)}
                                        </>
                                    );
                                })()}
                            </span>
                        </div>
                    </div>

                    {/* Phone: one native back bar above the drilled-in detail pane */}
                    {isIOS && mobileDetail && (
                        <button
                            onClick={() => setMobileDetail(false)}
                            className="mb-2 -ml-1 flex shrink-0 items-center gap-0.5 self-start py-1 pr-2 text-[15px] text-primary active:opacity-50"
                        >
                            <ChevronLeft className="h-5 w-5" />
                            {t('settings.providers.title', 'Providers')}
                        </button>
                    )}

                    {sortedPredefinedProviders.map(predefinedProvider => {
                        const provider = getProviderForPredefined(predefinedProvider);
                        const isActive = activeTab === predefinedProvider.id;

                        return (
                            <TabsContent
                                key={predefinedProvider.id}
                                value={predefinedProvider.id}
                                className={cn('mt-0 flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden', isIOS && !mobileDetail && 'hidden')}
                                forceMount={isActive ? true : undefined}
                            >
                                {isActive && (
                                    <Card className={cn('flex h-full w-full flex-col overflow-hidden', isIOS ? 'border-0 p-1 shadow-none' : 'p-6')}>
                                        <div className="flex items-start justify-between">
                                            <div>
                                                <h3 className="flex items-center gap-2 text-lg font-medium">
                                                    {predefinedProvider.name}
                                                    <Badge variant={provider?.enabled ? 'default' : 'secondary'}>
                                                        {provider?.enabled ? i18n.t('settings.providersUi.active') : i18n.t('settings.providersUi.inactive')}
                                                    </Badge>
                                                </h3>
                                                <p className="mt-1 text-sm text-gray-600">{t(predefinedProvider.descriptionKey)}</p>
                                                {provider && testResult[provider.id] && (
                                                    <p
                                                        className={`mt-2 text-sm break-all ${testResult[provider.id]?.success ? 'text-emerald-600/70' : 'text-red-600'}`}
                                                    >
                                                        {testResult[provider.id]?.success
                                                            ? `${t('providers.connectionSuccess')}${testResult[provider.id]?.latencyMs ? ` (${testResult[provider.id]?.latencyMs}ms)` : ''}`
                                                            : `${t('providers.connectionFailed')}: ${testResult[provider.id]?.error || i18n.t('settings.providersUi.unknownError')}`}
                                                    </p>
                                                )}
                                            </div>
                                            <div className="flex items-center gap-2 pt-1">
                                                {!provider ? (
                                                    <Button onClick={() => createPredefinedProvider(predefinedProvider)}>
                                                        {i18n.t('settings.providersUi.enableProvider')}
                                                    </Button>
                                                ) : (
                                                    <>
                                                        <TestConnectionButton
                                                            provider={provider}
                                                            testingProvider={testingProvider}
                                                            testResult={testResult}
                                                            onTest={handleTestProvider}
                                                            disabled={
                                                                provider.type === 'acp'
                                                                    ? !provider.acpCommand || testingProvider[provider.id]
                                                                    : provider.type === 'ollama'
                                                                      ? testingProvider[provider.id]
                                                                      : !provider.apiKey || testingProvider[provider.id]
                                                            }
                                                            t={t}
                                                        />
                                                        <Switch
                                                            checked={provider.enabled}
                                                            onCheckedChange={enabled => handleProviderToggle(provider.id, enabled)}
                                                        />
                                                    </>
                                                )}
                                            </div>
                                        </div>

                                        {provider && (
                                            <div className="flex-1 min-h-0 overflow-hidden">
                                                <div className="h-full space-y-4 overflow-y-auto p-1 pb-3 pr-3">
                                                    {/* Proxy Endpoints Section for OpenAI-compatible providers - at the top */}
                                                    <ProxyEndpointsSection
                                                        providerId={provider.id}
                                                        providerName={provider.name}
                                                        providerType={predefinedProvider.type}
                                                        enabledModels={provider.models}
                                                    />

                                                    {/* GitHub Copilot uses OAuth instead of API key */}
                                                    {predefinedProvider.type === 'copilot' ? (
                                                        <GithubCopilotSettings
                                                            providerId={provider.id}
                                                            isAuthed={!!provider.apiKey}
                                                            copilotAccountId={provider.copilotAccountId ?? undefined}
                                                            onAuthSuccess={accountId => {
                                                                // After successful auth, set a placeholder API key and link account
                                                                // The actual token is managed by copilotService
                                                                handleApiKeyChange(provider.id, 'copilot-oauth-token');
                                                                // Save the copilotAccountId on the provider
                                                                apiClient.updateProvider(provider.id, { copilotAccountId: accountId }).then(() => {
                                                                    setProviders(prev =>
                                                                        prev.map(p => (p.id === provider.id ? { ...p, copilotAccountId: accountId } : p))
                                                                    );
                                                                });
                                                                fetchProviderModels(provider.id);
                                                            }}
                                                            onLogout={() => {
                                                                handleApiKeyChange(provider.id, '');
                                                                // Clear the copilotAccountId on the provider
                                                                apiClient.updateProvider(provider.id, { copilotAccountId: null });
                                                                setProviders(prev =>
                                                                    prev.map(p => (p.id === provider.id ? { ...p, copilotAccountId: null } : p))
                                                                );
                                                            }}
                                                        />
                                                    ) : predefinedProvider.type === 'claude-subscription' ? (
                                                        /* Claude Subscription (Pro/Max) uses OAuth instead of API key */
                                                        <ClaudeSubscriptionSettings
                                                            providerId={provider.id}
                                                            isAuthed={!!provider.apiKey}
                                                            onAuthSuccess={() => {
                                                                // After successful auth, set a placeholder API key
                                                                // The actual token is managed by claudeSubscriptionService
                                                                handleApiKeyChange(provider.id, 'claude-subscription-oauth-token');
                                                                fetchProviderModels(provider.id);
                                                            }}
                                                            onLogout={() => {
                                                                handleApiKeyChange(provider.id, '');
                                                            }}
                                                        />
                                                    ) : predefinedProvider.type === 'ollama' ? (
                                                        /* Ollama runs locally, no API key needed */
                                                        <div className="space-y-4">
                                                            <div>
                                                                <label className="block text-sm font-medium mb-2">
                                                                    {i18n.t('settings.providersUi.baseUrl')}
                                                                </label>
                                                                <DebouncedInput
                                                                    value={provider.baseURL || ''}
                                                                    onChange={value => handleBaseURLChange(provider.id, value)}
                                                                    placeholder="http://localhost:11434/v1"
                                                                />
                                                                <p className="text-xs text-muted-foreground mt-1">
                                                                    {i18n.t('settings.providersUi.ollamaBaseUrlHint')}
                                                                </p>
                                                            </div>
                                                            <div className="text-xs text-muted-foreground bg-muted/50 rounded-md p-3 space-y-2">
                                                                <p className="font-medium">{i18n.t('settings.providersUi.gettingStarted')}</p>
                                                                <p>{i18n.t('settings.providersUi.ollamaEnsureRunning')}</p>
                                                                <ul className="list-disc list-inside space-y-1 ml-1">
                                                                    <li>
                                                                        <strong>{i18n.t('settings.providersUi.installLabel')}</strong>{' '}
                                                                        <a
                                                                            href="https://ollama.com/download"
                                                                            onClick={e => {
                                                                                e.preventDefault();
                                                                                window.systemFile?.openExternal('https://ollama.com/download');
                                                                            }}
                                                                            className="text-primary hover:underline cursor-pointer"
                                                                        >
                                                                            ollama.com/download
                                                                        </a>
                                                                    </li>
                                                                    <li>
                                                                        <strong>{i18n.t('settings.providersUi.pullModelLabel')}</strong>{' '}
                                                                        <CopyableCode text="ollama pull llama3.2" />
                                                                    </li>
                                                                    <li>
                                                                        <strong>{i18n.t('settings.providersUi.runLabel')}</strong>{' '}
                                                                        <CopyableCode text="ollama serve" />
                                                                    </li>
                                                                </ul>
                                                            </div>
                                                        </div>
                                                    ) : predefinedProvider.type === 'acp' ? (
                                                        /* ACP providers use local CLI commands instead of API keys */
                                                        <div className="space-y-4">
                                                            {/* ACP Command */}
                                                            <div>
                                                                <label className="block text-sm font-medium mb-2">
                                                                    <Terminal className="h-4 w-4 inline mr-1.5" />
                                                                    {i18n.t('settings.providersUi.command')}
                                                                </label>
                                                                <DebouncedInput
                                                                    value={provider.acpCommand || ''}
                                                                    onChange={value => handleAcpCommandChange(provider.id, value)}
                                                                    placeholder={
                                                                        ('acpCommand' in predefinedProvider ? predefinedProvider.acpCommand : '') ||
                                                                        i18n.t('settings.providersUi.commandPlaceholder')
                                                                    }
                                                                />
                                                                <p className="text-xs text-muted-foreground mt-1.5">
                                                                    {i18n.t('settings.providersUi.cliCommandHint')}
                                                                </p>
                                                            </div>

                                                            {/* ACP Arguments */}
                                                            <div>
                                                                <label className="block text-sm font-medium mb-2">
                                                                    {i18n.t('settings.providersUi.argumentsLabel')}
                                                                </label>
                                                                <DebouncedInput
                                                                    value={(provider.acpArgs || []).join(' ')}
                                                                    onChange={value => handleAcpArgsChange(provider.id, value.split(' ').filter(Boolean))}
                                                                    placeholder={
                                                                        ('acpArgs' in predefinedProvider
                                                                            ? (predefinedProvider.acpArgs as string[]).join(' ')
                                                                            : '') || i18n.t('settings.providersUi.argsPlaceholder')
                                                                    }
                                                                />
                                                                <p className="text-xs text-muted-foreground mt-1.5">
                                                                    {i18n.t('settings.providersUi.argsHint')}
                                                                </p>
                                                            </div>

                                                            {/* ACP Auth Method */}
                                                            {(() => {
                                                                const authMethods = getACPAuthMethods(provider.acpCommand);
                                                                if (authMethods.length === 0) return null;
                                                                return (
                                                                    <div>
                                                                        <label className="block text-sm font-medium mb-2">
                                                                            {i18n.t('settings.providersUi.authenticationMethod')}
                                                                        </label>
                                                                        <Select
                                                                            value={provider.acpAuthMethodId || 'none'}
                                                                            onValueChange={value =>
                                                                                handleAcpAuthMethodIdChange(provider.id, value === 'none' ? null : value)
                                                                            }
                                                                        >
                                                                            <SelectTrigger>
                                                                                <SelectValue
                                                                                    placeholder={i18n.t('settings.providersUi.selectAuthMethodPlaceholder')}
                                                                                />
                                                                            </SelectTrigger>
                                                                            <SelectContent>
                                                                                <SelectItem value="none">
                                                                                    {i18n.t('settings.providersUi.noneSkipAuth')}
                                                                                </SelectItem>
                                                                                {authMethods.map(method => (
                                                                                    <SelectItem key={method.id} value={method.id}>
                                                                                        {i18n.t(method.name)}
                                                                                    </SelectItem>
                                                                                ))}
                                                                            </SelectContent>
                                                                        </Select>
                                                                        <p className="text-xs text-muted-foreground mt-1.5">
                                                                            {(() => {
                                                                                const desc = authMethods.find(
                                                                                    m => m.id === provider.acpAuthMethodId
                                                                                )?.description;
                                                                                return desc
                                                                                    ? i18n.t(desc)
                                                                                    : i18n.t('settings.providersUi.selectAuthMethodHint');
                                                                            })()}
                                                                        </p>
                                                                    </div>
                                                                );
                                                            })()}

                                                            {/* Antigravity CLI (agy-acp): Google sign-in happens in the user's terminal */}
                                                            {provider.acpCommand === 'agy-acp' && (
                                                                <div className="space-y-1">
                                                                    <p className="text-xs text-muted-foreground">
                                                                        {i18n.t('settings.providersUi.runAgyLoginHint')}
                                                                    </p>
                                                                    <p className="text-xs text-amber-600">{i18n.t('settings.providersUi.agyTermsCaveat')}</p>
                                                                </div>
                                                            )}

                                                            {/* API Provider for Claude Code ACP (Anthropic-compatible) */}
                                                            {provider.acpCommand === 'claude-code-acp' && (
                                                                <div>
                                                                    <label className="block text-sm font-medium mb-2">
                                                                        {i18n.t('settings.providersUi.apiProvider')}
                                                                    </label>
                                                                    <Select
                                                                        value={provider.acpApiProviderId || 'none'}
                                                                        onValueChange={value =>
                                                                            handleAcpApiProviderIdChange(provider.id, value === 'none' ? null : value)
                                                                        }
                                                                    >
                                                                        <SelectTrigger>
                                                                            <SelectValue
                                                                                placeholder={i18n.t('settings.providersUi.selectApiProviderPlaceholder')}
                                                                            />
                                                                        </SelectTrigger>
                                                                        <SelectContent>
                                                                            <SelectItem value="none">
                                                                                {i18n.t('settings.providersUi.noneUseAnthropicDirectly')}
                                                                            </SelectItem>
                                                                            {anthropicCompatibleProviders.map(p => (
                                                                                <SelectItem key={p.id} value={p.id}>
                                                                                    {p.name} ({p.type})
                                                                                </SelectItem>
                                                                            ))}
                                                                        </SelectContent>
                                                                    </Select>
                                                                    <p className="text-xs text-muted-foreground mt-1.5">
                                                                        {provider.acpApiProviderId
                                                                            ? i18n.t('settings.providersUi.usesProviderKeyClaudeCode')
                                                                            : i18n.t('settings.providersUi.runClaudeLoginHint')}
                                                                    </p>
                                                                    {anthropicCompatibleProviders.length === 0 && (
                                                                        <p className="text-xs text-amber-600 mt-1">
                                                                            {i18n.t('settings.providersUi.noCompatibleProvidersAnthropic')}
                                                                        </p>
                                                                    )}
                                                                </div>
                                                            )}

                                                            {/* Model Mapping for Claude Code ACP with third-party providers */}
                                                            {provider.acpCommand === 'claude-code-acp' &&
                                                                provider.acpApiProviderId &&
                                                                (() => {
                                                                    const linkedProvider = anthropicCompatibleProviders.find(
                                                                        p => p.id === provider.acpApiProviderId
                                                                    );
                                                                    // Only show for non-Anthropic providers
                                                                    if (!linkedProvider || linkedProvider.type === 'anthropic') return null;
                                                                    return (
                                                                        <div className="space-y-3 p-3 border rounded-md bg-muted/30">
                                                                            <label className="block text-sm font-medium">
                                                                                {i18n.t('settings.providersUi.modelMapping')}
                                                                            </label>
                                                                            <p className="text-xs text-muted-foreground -mt-1">
                                                                                {i18n.t('settings.providersUi.mapClaudeTiers', { name: linkedProvider.name })}
                                                                            </p>
                                                                            <div className="grid grid-cols-2 gap-3">
                                                                                <div>
                                                                                    <label className="block text-xs text-muted-foreground mb-1">
                                                                                        {i18n.t('settings.providersUi.defaultModelLabel')}
                                                                                    </label>
                                                                                    <ModelCombobox
                                                                                        models={linkedProvider.availableModels}
                                                                                        value={provider.acpModelMapping?.defaultModel || ''}
                                                                                        onChange={value =>
                                                                                            handleAcpModelMappingChange(provider.id, 'defaultModel', value)
                                                                                        }
                                                                                        placeholder={i18n.t('settings.providersUi.selectDefaultModel')}
                                                                                    />
                                                                                </div>
                                                                                <div>
                                                                                    <label className="block text-xs text-muted-foreground mb-1">
                                                                                        {i18n.t('settings.providersUi.opusModel')}
                                                                                    </label>
                                                                                    <ModelCombobox
                                                                                        models={linkedProvider.availableModels}
                                                                                        value={provider.acpModelMapping?.opusModel || ''}
                                                                                        onChange={value =>
                                                                                            handleAcpModelMappingChange(provider.id, 'opusModel', value)
                                                                                        }
                                                                                        placeholder={i18n.t('settings.providersUi.selectOpusModel')}
                                                                                    />
                                                                                </div>
                                                                                <div>
                                                                                    <label className="block text-xs text-muted-foreground mb-1">
                                                                                        {i18n.t('settings.providersUi.sonnetModel')}
                                                                                    </label>
                                                                                    <ModelCombobox
                                                                                        models={linkedProvider.availableModels}
                                                                                        value={provider.acpModelMapping?.sonnetModel || ''}
                                                                                        onChange={value =>
                                                                                            handleAcpModelMappingChange(provider.id, 'sonnetModel', value)
                                                                                        }
                                                                                        placeholder={i18n.t('settings.providersUi.selectSonnetModel')}
                                                                                    />
                                                                                </div>
                                                                                <div>
                                                                                    <label className="block text-xs text-muted-foreground mb-1">
                                                                                        {i18n.t('settings.providersUi.haikuModel')}
                                                                                    </label>
                                                                                    <ModelCombobox
                                                                                        models={linkedProvider.availableModels}
                                                                                        value={provider.acpModelMapping?.haikuModel || ''}
                                                                                        onChange={value =>
                                                                                            handleAcpModelMappingChange(provider.id, 'haikuModel', value)
                                                                                        }
                                                                                        placeholder={i18n.t('settings.providersUi.selectHaikuModel')}
                                                                                    />
                                                                                </div>
                                                                                <div className="col-span-2">
                                                                                    <label className="block text-xs text-muted-foreground mb-1">
                                                                                        {i18n.t('settings.providersUi.subagentModel')}
                                                                                    </label>
                                                                                    <ModelCombobox
                                                                                        models={linkedProvider.availableModels}
                                                                                        value={provider.acpModelMapping?.subagentModel || ''}
                                                                                        onChange={value =>
                                                                                            handleAcpModelMappingChange(provider.id, 'subagentModel', value)
                                                                                        }
                                                                                        placeholder={i18n.t('settings.providersUi.selectSubagentModel')}
                                                                                    />
                                                                                </div>
                                                                            </div>
                                                                        </div>
                                                                    );
                                                                })()}

                                                            {/* API Provider for Codex ACP (OpenAI-compatible) */}
                                                            {provider.acpCommand === 'codex-acp' && (
                                                                <div>
                                                                    <label className="block text-sm font-medium mb-2">
                                                                        {i18n.t('settings.providersUi.apiProvider')}
                                                                    </label>
                                                                    <Select
                                                                        value={provider.acpApiProviderId || 'none'}
                                                                        onValueChange={value =>
                                                                            handleAcpApiProviderIdChange(provider.id, value === 'none' ? null : value)
                                                                        }
                                                                    >
                                                                        <SelectTrigger>
                                                                            <SelectValue
                                                                                placeholder={i18n.t('settings.providersUi.selectApiProviderPlaceholder')}
                                                                            />
                                                                        </SelectTrigger>
                                                                        <SelectContent>
                                                                            <SelectItem value="none">
                                                                                {i18n.t('settings.providersUi.noneUseBuiltinAuth')}
                                                                            </SelectItem>
                                                                            {openaiCompatibleProviders.map(p => (
                                                                                <SelectItem key={p.id} value={p.id}>
                                                                                    {p.name} ({p.type})
                                                                                </SelectItem>
                                                                            ))}
                                                                        </SelectContent>
                                                                    </Select>
                                                                    <p className="text-xs text-muted-foreground mt-1.5">
                                                                        {provider.acpApiProviderId
                                                                            ? i18n.t('settings.providersUi.usesProviderKeyCodex')
                                                                            : i18n.t('settings.providersUi.usesBuiltinCodexAuth')}
                                                                    </p>
                                                                    {openaiCompatibleProviders.length === 0 && (
                                                                        <p className="text-xs text-amber-600 mt-1">
                                                                            {i18n.t('settings.providersUi.noCompatibleProvidersOpenai')}
                                                                        </p>
                                                                    )}
                                                                </div>
                                                            )}

                                                            {/* MCP Servers Selection */}
                                                            {mcpServers.length > 0 && (
                                                                <div>
                                                                    <label className="block text-sm font-medium mb-2">
                                                                        {i18n.t('settings.providersUi.mcpServers')}
                                                                    </label>
                                                                    <div className="border rounded-md p-3 space-y-2 max-h-40 overflow-y-auto">
                                                                        {mcpServers.map(server => (
                                                                            <div key={server.id} className="flex items-center gap-2">
                                                                                <Checkbox
                                                                                    id={`acp-mcp-${provider.id}-${server.id}`}
                                                                                    checked={(provider.acpMcpServerIds || []).includes(server.id)}
                                                                                    onCheckedChange={checked => {
                                                                                        const currentIds = provider.acpMcpServerIds || [];
                                                                                        const newIds = checked
                                                                                            ? [...currentIds, server.id]
                                                                                            : currentIds.filter(id => id !== server.id);
                                                                                        handleAcpMcpServerIdsChange(provider.id, newIds);
                                                                                    }}
                                                                                />
                                                                                <label
                                                                                    htmlFor={`acp-mcp-${provider.id}-${server.id}`}
                                                                                    className="text-sm cursor-pointer flex-1"
                                                                                >
                                                                                    {server.name}
                                                                                </label>
                                                                                {!server.enabled && (
                                                                                    <Badge variant="secondary" className="text-xs">
                                                                                        {i18n.t('settings.providersUi.disabledBadge')}
                                                                                    </Badge>
                                                                                )}
                                                                            </div>
                                                                        ))}
                                                                    </div>
                                                                    <p className="text-xs text-muted-foreground mt-1.5">
                                                                        {i18n.t('settings.providersUi.selectMcpServersHint')}
                                                                    </p>
                                                                </div>
                                                            )}

                                                            <div className="text-xs text-muted-foreground bg-muted/50 rounded-md p-3 space-y-2">
                                                                <p className="font-medium">{i18n.t('settings.providersUi.installation')}</p>
                                                                <p>
                                                                    {i18n.t('settings.providersUi.installNoSetupBefore')}{' '}
                                                                    <code className="bg-muted px-1 rounded">npx</code>{' '}
                                                                    {i18n.t('settings.providersUi.installNoSetupAfter')}
                                                                </p>
                                                                <ul className="list-disc list-inside space-y-1 ml-1">
                                                                    <li>
                                                                        <strong>Claude Code:</strong> <CopyableCode text="npm i -g acp-extension-claude" />
                                                                    </li>
                                                                    <li>
                                                                        <strong>Gemini CLI:</strong> <CopyableCode text="npm i -g @google/gemini-cli" />
                                                                    </li>
                                                                    <li>
                                                                        <strong>Antigravity CLI:</strong> <CopyableCode text="npm i -g agy-acp" />
                                                                    </li>
                                                                    <li>
                                                                        <strong>Codex CLI:</strong>{' '}
                                                                        <CopyableCode text="npm i -g @agentclientprotocol/codex-acp" />
                                                                    </li>
                                                                </ul>
                                                            </div>
                                                        </div>
                                                    ) : (
                                                        <div>
                                                            <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.apiKey')}</label>
                                                            <div className="flex items-center gap-2">
                                                                <Input
                                                                    type={showApiKey[provider.id] ? 'text' : 'password'}
                                                                    value={provider.apiKey}
                                                                    onChange={e => handleApiKeyChange(provider.id, e.target.value)}
                                                                    placeholder={i18n.t('settings.providersUi.enterApiKeyPlaceholder')}
                                                                    className="flex-1"
                                                                />
                                                                <Button variant="outline" size="sm" onClick={() => toggleApiKeyVisibility(provider.id)}>
                                                                    {showApiKey[provider.id] ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                                                                </Button>
                                                            </div>
                                                            {PROVIDER_API_KEY_LINKS[predefinedProvider.id] && (
                                                                <div className="text-xs text-muted-foreground mt-1.5">
                                                                    <p>
                                                                        {i18n.t('settings.providersUi.getApiKeyFrom')}{' '}
                                                                        <a
                                                                            href={PROVIDER_API_KEY_LINKS[predefinedProvider.id].url}
                                                                            onClick={e => {
                                                                                e.preventDefault();
                                                                                window.systemFile?.openExternal(
                                                                                    PROVIDER_API_KEY_LINKS[predefinedProvider.id].url
                                                                                );
                                                                            }}
                                                                            className="text-primary hover:underline inline-flex items-center gap-1 cursor-pointer"
                                                                        >
                                                                            {PROVIDER_API_KEY_LINKS[predefinedProvider.id].label}
                                                                            <ExternalLink className="h-3 w-3" />
                                                                        </a>
                                                                    </p>
                                                                    {predefinedProvider.id === 'aihubmix' && (
                                                                        <p className="mt-1 text-muted-foreground/80">
                                                                            {t('providers.aihubmix.affiliateNoteBefore')}
                                                                            <a
                                                                                href={PROVIDER_API_KEY_LINKS.aihubmix.url}
                                                                                onClick={e => {
                                                                                    e.preventDefault();
                                                                                    window.systemFile?.openExternal(PROVIDER_API_KEY_LINKS.aihubmix.url);
                                                                                }}
                                                                                className="text-primary hover:underline cursor-pointer inline-flex items-center gap-0.5"
                                                                            >
                                                                                {t('providers.aihubmix.affiliateLinkText')}
                                                                                <ExternalLink className="h-3 w-3" />
                                                                            </a>
                                                                            {t('providers.aihubmix.affiliateNoteAfter')}
                                                                        </p>
                                                                    )}
                                                                </div>
                                                            )}
                                                        </div>
                                                    )}

                                                    {predefinedProvider.type === 'copilot' && (
                                                        <div>
                                                            <label className="block text-sm font-medium mb-2">
                                                                {i18n.t('settings.providersUi.apiProxyEndpoint')}
                                                            </label>
                                                            <DebouncedInput
                                                                value={provider.baseURL || ''}
                                                                onChange={value => handleBaseURLChange(provider.id, value)}
                                                                placeholder="https://api.githubcopilot.com"
                                                            />
                                                            <p className="text-xs text-muted-foreground mt-1">
                                                                {i18n.t('settings.providersUi.copilotProxyHint')}
                                                            </p>
                                                        </div>
                                                    )}

                                                    {predefinedProvider.id === 'magpie' && (
                                                        <div>
                                                            <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.baseUrl')}</label>
                                                            <DebouncedInput
                                                                value={provider.baseURL || ''}
                                                                onChange={value => handleBaseURLChange(provider.id, value)}
                                                                placeholder={MAGPIE_GATEWAY_BASE_URL}
                                                            />
                                                        </div>
                                                    )}

                                                    {(predefinedProvider.type === 'openai' ||
                                                        predefinedProvider.type === 'anthropic' ||
                                                        predefinedProvider.type === 'google') && (
                                                        <div>
                                                            <label className="block text-sm font-medium mb-2">
                                                                {i18n.t('settings.providersUi.baseUrlOptional')}
                                                            </label>
                                                            <DebouncedInput
                                                                value={provider.baseURL || ''}
                                                                onChange={value => handleBaseURLChange(provider.id, value)}
                                                                placeholder={
                                                                    predefinedProvider.type === 'openai'
                                                                        ? 'https://api.openai.com/v1'
                                                                        : predefinedProvider.type === 'anthropic'
                                                                          ? 'https://api.anthropic.com/v1'
                                                                          : 'https://generativelanguage.googleapis.com/v1beta'
                                                                }
                                                            />
                                                            <p className="text-xs text-muted-foreground mt-1">
                                                                {i18n.t('settings.providersUi.defaultEndpointHint', {
                                                                    name:
                                                                        predefinedProvider.type === 'openai'
                                                                            ? 'OpenAI'
                                                                            : predefinedProvider.type === 'anthropic'
                                                                              ? 'Anthropic'
                                                                              : 'Google Gemini',
                                                                })}
                                                            </p>
                                                        </div>
                                                    )}

                                                    {predefinedProvider.type === 'azure' && (
                                                        <>
                                                            <div>
                                                                <label className="block text-sm font-medium mb-2">
                                                                    {i18n.t('settings.providersUi.apiHost')}
                                                                </label>
                                                                <DebouncedInput
                                                                    value={provider.baseURL || ''}
                                                                    onChange={value => handleBaseURLChange(provider.id, value)}
                                                                    placeholder="https://your-resource-name.openai.azure.com"
                                                                />
                                                                <p className="text-xs text-muted-foreground mt-1">
                                                                    {i18n.t('settings.providersUi.azureEndpointHint')}
                                                                </p>
                                                            </div>
                                                            <div className="flex items-center justify-between py-2">
                                                                <div>
                                                                    <label className="block text-sm font-medium">
                                                                        {i18n.t('settings.providersUi.responseApi')}
                                                                    </label>
                                                                    <p className="text-xs text-muted-foreground mt-0.5">
                                                                        {i18n.t('settings.providersUi.azureResponseApiHint')}
                                                                    </p>
                                                                </div>
                                                                <Switch
                                                                    checked={provider.isResponseAPI || false}
                                                                    onCheckedChange={checked => handleIsResponseAPIChange(provider.id, checked)}
                                                                />
                                                            </div>
                                                            {!provider.isResponseAPI && (
                                                                <div>
                                                                    <label className="block text-sm font-medium mb-2">
                                                                        {i18n.t('settings.providersUi.apiVersion')}
                                                                    </label>
                                                                    <DebouncedInput
                                                                        value={provider.apiVersion || ''}
                                                                        onChange={value => handleApiVersionChange(provider.id, value)}
                                                                        placeholder="2024-08-01-preview"
                                                                    />
                                                                    <p className="text-xs text-muted-foreground mt-1">
                                                                        {i18n.t('settings.providersUi.azureApiVersionHint')}
                                                                    </p>
                                                                </div>
                                                            )}
                                                        </>
                                                    )}

                                                    {predefinedProvider.type === 'moonshot' && (
                                                        <div>
                                                            <label className="block text-sm font-medium mb-2">
                                                                {t('providers.moonshot.region') || 'Region'}
                                                            </label>
                                                            <Select
                                                                value={provider.baseURL === 'https://api.moonshot.ai/v1' ? 'international' : 'china'}
                                                                onValueChange={value => {
                                                                    if (value === 'china') {
                                                                        handleBaseURLChange(provider.id, 'https://api.moonshot.cn/v1');
                                                                    } else if (value === 'international') {
                                                                        handleBaseURLChange(provider.id, 'https://api.moonshot.ai/v1');
                                                                    }
                                                                }}
                                                            >
                                                                <SelectTrigger className="w-full">
                                                                    <SelectValue />
                                                                </SelectTrigger>
                                                                <SelectContent>
                                                                    <SelectItem value="china">
                                                                        {t('providers.moonshot.regionChina') || 'China (api.moonshot.cn)'}
                                                                    </SelectItem>
                                                                    <SelectItem value="international">
                                                                        {t('providers.moonshot.regionInternational') || 'International (api.moonshot.ai)'}
                                                                    </SelectItem>
                                                                </SelectContent>
                                                            </Select>
                                                            <p className="text-xs text-muted-foreground mt-1">
                                                                {t('providers.moonshot.regionHint') ||
                                                                    'Select China for mainland China users, International for users outside China'}
                                                            </p>
                                                        </div>
                                                    )}

                                                    {predefinedProvider.type === 'zai-coding-plan' && (
                                                        <div>
                                                            <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.baseUrl')}</label>
                                                            <DebouncedInput
                                                                value={provider.baseURL || ''}
                                                                onChange={value => handleBaseURLChange(provider.id, value)}
                                                                placeholder="https://api.z.ai/api/coding/paas/v4"
                                                            />
                                                            <p className="text-xs text-muted-foreground mt-1">
                                                                {i18n.t('settings.providersUi.zaiEndpointHint')}
                                                            </p>
                                                        </div>
                                                    )}

                                                    {predefinedProvider.type === 'kimi-coding-plan' && (
                                                        <div>
                                                            <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.baseUrl')}</label>
                                                            <DebouncedInput
                                                                value={provider.baseURL || ''}
                                                                onChange={value => handleBaseURLChange(provider.id, value)}
                                                                placeholder="https://api.kimi.com/coding/v1"
                                                            />
                                                            <p className="text-xs text-muted-foreground mt-1">
                                                                {i18n.t('settings.providersUi.kimiEndpointHint')}
                                                            </p>
                                                        </div>
                                                    )}

                                                    {predefinedProvider.type === 'opencode-go' && (
                                                        <div>
                                                            <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.baseUrl')}</label>
                                                            <DebouncedInput
                                                                value={provider.baseURL || ''}
                                                                onChange={value => handleBaseURLChange(provider.id, value)}
                                                                placeholder="https://opencode.ai/inference/go/v1"
                                                            />
                                                            <p className="text-xs text-muted-foreground mt-1">
                                                                {i18n.t('settings.providersUi.opencodeEndpointHint')}
                                                            </p>
                                                        </div>
                                                    )}

                                                    {predefinedProvider.type === 'cloudflare-ai-gateway' && (
                                                        <div className="space-y-3">
                                                            <div>
                                                                <label className="block text-sm font-medium mb-2">
                                                                    {i18n.t('settings.providersUi.accountId')}
                                                                </label>
                                                                <DebouncedInput
                                                                    value={(() => {
                                                                        const match = (provider.baseURL || '').match(
                                                                            /gateway\.ai\.cloudflare\.com\/v1\/([^/]+)/
                                                                        );
                                                                        return match?.[1] || '';
                                                                    })()}
                                                                    onChange={value => {
                                                                        const gatewayMatch = (provider.baseURL || '').match(
                                                                            /gateway\.ai\.cloudflare\.com\/v1\/[^/]+\/([^/]+)/
                                                                        );
                                                                        const gatewayId = gatewayMatch?.[1] || '';
                                                                        const newUrl =
                                                                            value && gatewayId
                                                                                ? `https://gateway.ai.cloudflare.com/v1/${value}/${gatewayId}`
                                                                                : provider.baseURL || '';
                                                                        handleBaseURLChange(provider.id, newUrl);
                                                                    }}
                                                                    placeholder="your-account-id"
                                                                />
                                                                <p className="text-xs text-muted-foreground mt-1">
                                                                    {i18n.t('settings.providersUi.findInDashboardHint')}
                                                                </p>
                                                            </div>
                                                            <div>
                                                                <label className="block text-sm font-medium mb-2">
                                                                    {i18n.t('settings.providersUi.gatewayId')}
                                                                </label>
                                                                <DebouncedInput
                                                                    value={(() => {
                                                                        const match = (provider.baseURL || '').match(
                                                                            /gateway\.ai\.cloudflare\.com\/v1\/[^/]+\/([^/]+)/
                                                                        );
                                                                        return match?.[1] || '';
                                                                    })()}
                                                                    onChange={value => {
                                                                        const accountMatch = (provider.baseURL || '').match(
                                                                            /gateway\.ai\.cloudflare\.com\/v1\/([^/]+)/
                                                                        );
                                                                        const accountId = accountMatch?.[1] || '';
                                                                        const newUrl =
                                                                            accountId && value
                                                                                ? `https://gateway.ai.cloudflare.com/v1/${accountId}/${value}`
                                                                                : provider.baseURL || '';
                                                                        handleBaseURLChange(provider.id, newUrl);
                                                                    }}
                                                                    placeholder="my-gateway"
                                                                />
                                                            </div>
                                                            <div>
                                                                <label className="block text-sm font-medium mb-2">
                                                                    {i18n.t('settings.providersUi.gatewayUrlAuto')}
                                                                </label>
                                                                <DebouncedInput
                                                                    value={provider.baseURL || ''}
                                                                    onChange={value => handleBaseURLChange(provider.id, value)}
                                                                    placeholder="https://gateway.ai.cloudflare.com/v1/{account_id}/{gateway_id}"
                                                                />
                                                                <p className="text-xs text-muted-foreground mt-1">
                                                                    {i18n.t('settings.providersUi.gatewayUrlHint')}
                                                                </p>
                                                            </div>
                                                        </div>
                                                    )}

                                                    {provider.apiKey && (
                                                        <div>
                                                            <div className="flex items-center justify-between mb-3">
                                                                <label className="block text-sm font-medium">
                                                                    {predefinedProvider.type === 'azure'
                                                                        ? i18n.t('settings.providersUi.deployments')
                                                                        : i18n.t('settings.providersUi.models')}
                                                                </label>
                                                                {predefinedProvider.type !== 'azure' && (
                                                                    <Button
                                                                        variant="outline"
                                                                        size="sm"
                                                                        onClick={() => fetchProviderModels(provider.id)}
                                                                        disabled={provider.isLoadingModels}
                                                                    >
                                                                        {provider.isLoadingModels ? (
                                                                            <Loader2 className="h-4 w-4 animate-spin" />
                                                                        ) : (
                                                                            <Download className="h-4 w-4" />
                                                                        )}
                                                                        {i18n.t('settings.providersUi.fetch')}
                                                                    </Button>
                                                                )}
                                                            </div>

                                                            {/* Manual deployment/model input for Azure and ACP */}
                                                            {(predefinedProvider.type === 'azure' || predefinedProvider.type === 'acp') && (
                                                                <div className="mb-3">
                                                                    <div className="flex gap-2">
                                                                        <Input
                                                                            placeholder={
                                                                                predefinedProvider.type === 'azure'
                                                                                    ? i18n.t('settings.providersUi.deploymentNamePlaceholder')
                                                                                    : i18n.t('settings.providersUi.modelIdAcpPlaceholder')
                                                                            }
                                                                            value={manualModelInput[provider.id]?.id || ''}
                                                                            onChange={e =>
                                                                                setManualModelInput(prev => ({
                                                                                    ...prev,
                                                                                    [provider.id]: { ...prev[provider.id], id: e.target.value },
                                                                                }))
                                                                            }
                                                                            onKeyDown={e => {
                                                                                if (e.key === 'Enter') {
                                                                                    handleAddManualModel(provider.id);
                                                                                }
                                                                            }}
                                                                            className="flex-1"
                                                                        />
                                                                        <Input
                                                                            placeholder={i18n.t('settings.providersUi.displayNamePlaceholder')}
                                                                            value={manualModelInput[provider.id]?.name || ''}
                                                                            onChange={e =>
                                                                                setManualModelInput(prev => ({
                                                                                    ...prev,
                                                                                    [provider.id]: { ...prev[provider.id], name: e.target.value },
                                                                                }))
                                                                            }
                                                                            onKeyDown={e => {
                                                                                if (e.key === 'Enter') {
                                                                                    handleAddManualModel(provider.id);
                                                                                }
                                                                            }}
                                                                            className="flex-1"
                                                                        />
                                                                        <Button
                                                                            variant="outline"
                                                                            onClick={() => handleAddManualModel(provider.id)}
                                                                            disabled={!manualModelInput[provider.id]?.id?.trim()}
                                                                        >
                                                                            <Plus className="h-4 w-4" />
                                                                            {i18n.t('settings.providersUi.add')}
                                                                        </Button>
                                                                    </div>
                                                                    <p className="text-xs text-muted-foreground mt-1">
                                                                        {predefinedProvider.type === 'azure'
                                                                            ? i18n.t('settings.providersUi.azureAddDeploymentsHint')
                                                                            : i18n.t('settings.providersUi.manualAddHint')}
                                                                    </p>
                                                                </div>
                                                            )}

                                                            {(provider.availableModels.length > 0 || provider.models.length > 0) && (
                                                                <div className="mb-3">
                                                                    <div className="relative">
                                                                        <Search className="absolute left-3 top-2.5 h-4 w-4 text-gray-400" />
                                                                        <Input
                                                                            placeholder={
                                                                                predefinedProvider.type === 'azure'
                                                                                    ? i18n.t('settings.providersUi.searchDeploymentsPlaceholder')
                                                                                    : i18n.t('settings.providersUi.searchModelsPlaceholder')
                                                                            }
                                                                            value={searchQuery}
                                                                            onChange={e => setSearchQuery(e.target.value)}
                                                                            className="pl-10"
                                                                        />
                                                                    </div>
                                                                </div>
                                                            )}

                                                            {provider.isLoadingModels && (
                                                                <div className="flex items-center justify-center py-8">
                                                                    <RefreshCw className="h-6 w-6 animate-spin text-gray-400" />
                                                                    <span className="ml-2 text-gray-600">{i18n.t('settings.providersUi.loadingModels')}</span>
                                                                </div>
                                                            )}

                                                            {provider.modelsError && (
                                                                <div className="text-red-600 text-sm py-4">
                                                                    <div>
                                                                        {i18n.t('settings.providersUi.errorLabel')} {provider.modelsError}
                                                                    </div>
                                                                    {provider.modelsErrorDetails && (
                                                                        <div className="mt-1 text-xs text-red-500 whitespace-pre-wrap break-all">
                                                                            {provider.modelsErrorDetails}
                                                                        </div>
                                                                    )}
                                                                </div>
                                                            )}

                                                            {!provider.isLoadingModels &&
                                                                (provider.availableModels.length > 0 || provider.models.length > 0) && (
                                                                    <div className="space-y-2">
                                                                        <p className="text-xs text-muted-foreground">
                                                                            {predefinedProvider.type === 'azure'
                                                                                ? i18n.t('settings.providersUi.showingDeploymentsEnabledFirst', {
                                                                                      num: filteredModels(provider.availableModels, provider.models).length,
                                                                                  })
                                                                                : i18n.t('settings.providersUi.showingModelsEnabledFirst', {
                                                                                      num: filteredModels(provider.availableModels, provider.models).length,
                                                                                  })}
                                                                        </p>
                                                                        <TooltipProvider>
                                                                            <VirtualModelsList
                                                                                providerId={provider.id}
                                                                                models={filteredModels(provider.availableModels, provider.models)}
                                                                                enabledModels={provider.models}
                                                                                modelsWithCapabilities={provider.availableModelsWithCapabilities}
                                                                                onToggle={(modelId, enabled) =>
                                                                                    handleModelToggle(provider.id, modelId, enabled)
                                                                                }
                                                                                onDelete={modelId => handleDeleteManualModel(provider.id, modelId)}
                                                                                onEditOptions={model => handleEditModelOptions(provider.id, model)}
                                                                            />
                                                                        </TooltipProvider>
                                                                    </div>
                                                                )}

                                                            {!provider.isLoadingModels &&
                                                                provider.availableModels.length === 0 &&
                                                                provider.models.length === 0 &&
                                                                !provider.modelsError &&
                                                                predefinedProvider.type !== 'azure' && (
                                                                    <div className="text-center py-8 text-muted-foreground">
                                                                        <p>{i18n.t('settings.providersUi.noModelsAvailable')}</p>
                                                                        <p className="text-xs mt-1">{i18n.t('settings.providersUi.checkApiKeyHint')}</p>
                                                                    </div>
                                                                )}
                                                        </div>
                                                    )}
                                                </div>
                                            </div>
                                        )}
                                    </Card>
                                )}
                            </TabsContent>
                        );
                    })}

                    {sortedCustomProviders.map(provider => {
                        const isActive = activeTab === provider.id;
                        return (
                            <TabsContent
                                key={provider.id}
                                value={provider.id}
                                className={cn('mt-0 flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden', isIOS && !mobileDetail && 'hidden')}
                                forceMount={isActive ? true : undefined}
                            >
                                {isActive && (
                                    <Card className={cn('flex h-full w-full flex-col overflow-hidden', isIOS ? 'border-0 p-1 shadow-none' : 'p-6')}>
                                        <div className="flex items-start justify-between gap-4">
                                            <div className="min-w-0 flex-1">
                                                <h3 className="flex items-center gap-2 text-lg font-medium">
                                                    {provider.name}
                                                    <Badge variant="secondary" className="text-[10px] uppercase">
                                                        {i18n.t('settings.providersUi.custom')}
                                                    </Badge>
                                                    <Badge variant={provider.enabled ? 'default' : 'secondary'}>
                                                        {provider.enabled ? i18n.t('settings.providersUi.active') : i18n.t('settings.providersUi.inactive')}
                                                    </Badge>
                                                </h3>
                                                <p className="mt-1 text-sm text-gray-600 truncate" title={provider.baseURL || undefined}>
                                                    {provider.baseURL}
                                                </p>
                                                {testResult[provider.id] && (
                                                    <p
                                                        className={`mt-2 text-sm break-all ${testResult[provider.id]?.success ? 'text-emerald-600/70' : 'text-red-600'}`}
                                                    >
                                                        {testResult[provider.id]?.success
                                                            ? `${t('providers.connectionSuccess')}${testResult[provider.id]?.latencyMs ? ` (${testResult[provider.id]?.latencyMs}ms)` : ''}`
                                                            : `${t('providers.connectionFailed')}: ${testResult[provider.id]?.error || i18n.t('settings.providersUi.unknownError')}`}
                                                    </p>
                                                )}
                                            </div>
                                            <div className="flex items-center gap-2 flex-shrink-0">
                                                <Button
                                                    variant="outline"
                                                    size="sm"
                                                    onClick={() => deleteProvider(provider.id)}
                                                    className="justify-center"
                                                    style={{ width: '3.5rem', height: '2.25rem', minHeight: '2.25rem', padding: 0 }}
                                                >
                                                    <Trash2 className="h-4 w-4" />
                                                </Button>
                                                <TestConnectionButton
                                                    provider={provider}
                                                    testingProvider={testingProvider}
                                                    testResult={testResult}
                                                    onTest={handleTestProvider}
                                                    disabled={!provider.apiKey || !provider.baseURL || testingProvider[provider.id]}
                                                    t={t}
                                                />
                                                <Switch checked={provider.enabled} onCheckedChange={enabled => handleProviderToggle(provider.id, enabled)} />
                                            </div>
                                        </div>

                                        <div className="flex-1 min-h-0 overflow-hidden mt-6">
                                            <div className="h-full space-y-4 overflow-y-auto p-1 pb-3 pr-3">
                                                {/* Proxy Endpoints Section - at the top */}
                                                <ProxyEndpointsSection
                                                    providerId={provider.id}
                                                    providerName={provider.name}
                                                    providerType={provider.type}
                                                    enabledModels={provider.models}
                                                />

                                                <div>
                                                    <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.providerName')}</label>
                                                    <DebouncedInput
                                                        value={provider.name}
                                                        onChange={value => handleProviderNameChange(provider.id, value)}
                                                        placeholder={i18n.t('settings.providersUi.providerNamePlaceholder')}
                                                    />
                                                </div>

                                                {provider.type === 'custom' && (
                                                    <div>
                                                        <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.icon')}</label>
                                                        <ProviderIconPicker
                                                            value={provider.icon}
                                                            onChange={iconId => handleProviderIconChange(provider.id, iconId)}
                                                        />
                                                    </div>
                                                )}

                                                <div>
                                                    <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.baseUrl')}</label>
                                                    <DebouncedInput
                                                        value={provider.baseURL || ''}
                                                        onChange={value => handleBaseURLChange(provider.id, value)}
                                                        placeholder="https://api.example.com/v1"
                                                    />
                                                    <BaseURLVersionHint url={provider.baseURL || ''} />
                                                </div>

                                                <div>
                                                    <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.apiKey')}</label>
                                                    <div className="flex items-center gap-2">
                                                        <Input
                                                            type={showApiKey[provider.id] ? 'text' : 'password'}
                                                            value={provider.apiKey}
                                                            onChange={e => handleApiKeyChange(provider.id, e.target.value)}
                                                            placeholder={i18n.t('settings.providersUi.enterApiKeyPlaceholder')}
                                                            className="flex-1"
                                                        />
                                                        <Button variant="outline" size="sm" onClick={() => toggleApiKeyVisibility(provider.id)}>
                                                            {showApiKey[provider.id] ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                                                        </Button>
                                                    </div>
                                                </div>

                                                <div>
                                                    <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.apiFormat')}</label>
                                                    <Select
                                                        value={provider.apiFormat || (provider.isResponseAPI ? 'openai-responses' : 'openai-chat')}
                                                        onValueChange={value =>
                                                            handleApiFormatChange(provider.id, value as 'openai-chat' | 'openai-responses' | 'anthropic')
                                                        }
                                                    >
                                                        <SelectTrigger>
                                                            <SelectValue />
                                                        </SelectTrigger>
                                                        <SelectContent>
                                                            <SelectItem value="openai-chat">Chat Completions (/chat/completions)</SelectItem>
                                                            <SelectItem value="openai-responses">Responses (/responses)</SelectItem>
                                                            <SelectItem value="anthropic">Anthropic Messages (/v1/messages)</SelectItem>
                                                        </SelectContent>
                                                    </Select>
                                                    <p className="text-xs text-muted-foreground mt-1.5">{i18n.t('settings.providersUi.apiFormatHint')}</p>
                                                </div>

                                                {(provider.apiFormat || (provider.isResponseAPI ? 'openai-responses' : 'openai-chat')) === 'openai-chat' && (
                                                    <div className="flex items-center justify-between">
                                                        <div>
                                                            <p className="text-sm font-medium">{i18n.t('settings.providersUi.useMaxCompletionTokens')}</p>
                                                            <p className="text-xs text-muted-foreground">
                                                                {i18n.t('settings.providersUi.maxCompletionTokensHint')}
                                                            </p>
                                                        </div>
                                                        <Switch
                                                            checked={provider.useMaxCompletionTokens || false}
                                                            onCheckedChange={checked => handleUseMaxCompletionTokensChange(provider.id, checked)}
                                                        />
                                                    </div>
                                                )}
                                                <div className="flex items-center justify-between rounded-md border border-border/60 p-3">
                                                    <div className="pr-4">
                                                        <p className="text-sm font-medium">{i18n.t('settings.providersUi.asyncImageGeneration')}</p>
                                                        <p className="text-xs text-muted-foreground">
                                                            {i18n.t('settings.providersUi.asyncImageGenerationHint')}
                                                        </p>
                                                    </div>
                                                    <Switch
                                                        checked={provider.imageGenerationMode === 'async'}
                                                        onCheckedChange={checked => handleImageGenerationModeChange(provider.id, checked ? 'async' : 'sync')}
                                                    />
                                                </div>
                                                <div className="mt-4 mb-4">
                                                    <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.customHeadersJson')}</label>
                                                    <Textarea
                                                        value={provider.customHeaders || ''}
                                                        onChange={e => handleCustomHeadersChange(provider.id, e.target.value)}
                                                        placeholder={'{\n  "User-Agent": "claude-code/0.1.0"\n}'}
                                                        className="font-mono text-xs min-h-[80px]"
                                                    />
                                                    <p className="text-xs text-muted-foreground mt-1.5">{i18n.t('settings.providersUi.customHeadersHint')}</p>
                                                </div>

                                                {/* Always show Models section — some providers (e.g. Ollama, LM Studio) don't need an API key */}
                                                <div>
                                                    <div className="flex items-center justify-between mb-3">
                                                        <label className="block text-sm font-medium">{i18n.t('settings.providersUi.models')}</label>
                                                        <Button
                                                            variant="outline"
                                                            size="sm"
                                                            onClick={() => fetchProviderModels(provider.id)}
                                                            disabled={provider.isLoadingModels}
                                                        >
                                                            {provider.isLoadingModels ? (
                                                                <Loader2 className="h-4 w-4 animate-spin" />
                                                            ) : (
                                                                <Download className="h-4 w-4" />
                                                            )}
                                                            {i18n.t('settings.providersUi.fetch')}
                                                        </Button>
                                                    </div>

                                                    {/* Manual model input */}
                                                    <div className="mb-3">
                                                        <div className="flex gap-2">
                                                            <Input
                                                                placeholder={i18n.t('settings.providersUi.modelIdPlaceholder')}
                                                                value={manualModelInput[provider.id]?.id || ''}
                                                                onChange={e =>
                                                                    setManualModelInput(prev => ({
                                                                        ...prev,
                                                                        [provider.id]: { ...prev[provider.id], id: e.target.value },
                                                                    }))
                                                                }
                                                                onKeyDown={e => {
                                                                    if (e.key === 'Enter') {
                                                                        handleAddManualModel(provider.id);
                                                                    }
                                                                }}
                                                                className="flex-1"
                                                            />
                                                            <Input
                                                                placeholder={i18n.t('settings.providersUi.displayNamePlaceholder')}
                                                                value={manualModelInput[provider.id]?.name || ''}
                                                                onChange={e =>
                                                                    setManualModelInput(prev => ({
                                                                        ...prev,
                                                                        [provider.id]: { ...prev[provider.id], name: e.target.value },
                                                                    }))
                                                                }
                                                                onKeyDown={e => {
                                                                    if (e.key === 'Enter') {
                                                                        handleAddManualModel(provider.id);
                                                                    }
                                                                }}
                                                                className="flex-1"
                                                            />
                                                            <Button
                                                                variant="outline"
                                                                onClick={() => handleAddManualModel(provider.id)}
                                                                disabled={!manualModelInput[provider.id]?.id?.trim()}
                                                            >
                                                                <Plus className="h-4 w-4" />
                                                                {i18n.t('settings.providersUi.add')}
                                                            </Button>
                                                        </div>
                                                        <p className="text-xs text-muted-foreground mt-1">
                                                            {i18n.t('settings.providersUi.addModelsManuallyHint')}
                                                        </p>
                                                    </div>

                                                    {(provider.availableModels.length > 0 || provider.models.length > 0) && (
                                                        <div className="mb-3">
                                                            <div className="relative">
                                                                <Search className="absolute left-3 top-2.5 h-4 w-4 text-gray-400" />
                                                                <Input
                                                                    placeholder={i18n.t('settings.providersUi.searchModelsPlaceholder')}
                                                                    value={searchQuery}
                                                                    onChange={e => setSearchQuery(e.target.value)}
                                                                    className="pl-10"
                                                                />
                                                            </div>
                                                        </div>
                                                    )}

                                                    {provider.isLoadingModels && (
                                                        <div className="flex items-center justify-center py-8">
                                                            <RefreshCw className="h-6 w-6 animate-spin text-gray-400" />
                                                            <span className="ml-2 text-gray-600">{i18n.t('settings.providersUi.fetchingModels')}</span>
                                                        </div>
                                                    )}

                                                    {provider.modelsError && (
                                                        <div className="text-red-600 text-sm py-4">
                                                            <div>
                                                                {i18n.t('settings.providersUi.errorLabel')} {provider.modelsError}
                                                            </div>
                                                            {provider.modelsErrorDetails && (
                                                                <div className="mt-1 text-xs text-red-500 whitespace-pre-wrap break-all">
                                                                    {provider.modelsErrorDetails}
                                                                </div>
                                                            )}
                                                        </div>
                                                    )}

                                                    {!provider.isLoadingModels && (provider.availableModels.length > 0 || provider.models.length > 0) && (
                                                        <div className="space-y-2">
                                                            <p className="text-xs text-muted-foreground">
                                                                {i18n.t('settings.providersUi.showingModelsEnabledShownFirst', {
                                                                    num: filteredModels(provider.availableModels, provider.models).length,
                                                                })}
                                                            </p>
                                                            <TooltipProvider>
                                                                <VirtualModelsList
                                                                    providerId={provider.id}
                                                                    models={filteredModels(provider.availableModels, provider.models)}
                                                                    enabledModels={provider.models}
                                                                    modelsWithCapabilities={provider.availableModelsWithCapabilities}
                                                                    onToggle={(modelId, enabled) => handleModelToggle(provider.id, modelId, enabled)}
                                                                    onDelete={modelId => handleDeleteManualModel(provider.id, modelId)}
                                                                    onEditOptions={model => handleEditModelOptions(provider.id, model)}
                                                                />
                                                            </TooltipProvider>
                                                        </div>
                                                    )}
                                                </div>
                                            </div>
                                        </div>
                                    </Card>
                                )}
                            </TabsContent>
                        );
                    })}

                    {sortedCustomACPProviders.map(provider => {
                        const isActive = activeTab === provider.id;
                        return (
                            <TabsContent
                                key={provider.id}
                                value={provider.id}
                                className={cn('mt-0 flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden', isIOS && !mobileDetail && 'hidden')}
                                forceMount={isActive ? true : undefined}
                            >
                                {isActive && (
                                    <Card className={cn('flex h-full w-full flex-col overflow-hidden', isIOS ? 'border-0 p-1 shadow-none' : 'p-6')}>
                                        <div className="flex items-start justify-between gap-4">
                                            <div className="min-w-0 flex-1">
                                                <h3 className="flex items-center gap-2 text-lg font-medium">
                                                    {provider.name}
                                                    <Badge variant="secondary" className="text-[10px] uppercase">
                                                        ACP
                                                    </Badge>
                                                    <Badge variant={provider.enabled ? 'default' : 'secondary'}>
                                                        {provider.enabled ? i18n.t('settings.providersUi.active') : i18n.t('settings.providersUi.inactive')}
                                                    </Badge>
                                                </h3>
                                                <p className="mt-1 text-sm text-gray-600">
                                                    {provider.acpCommand} {(provider.acpArgs || []).join(' ')}
                                                </p>
                                                {testResult[provider.id] && (
                                                    <p
                                                        className={`mt-2 text-sm break-all ${testResult[provider.id]?.success ? 'text-emerald-600/70' : 'text-red-600'}`}
                                                    >
                                                        {testResult[provider.id]?.success
                                                            ? `${t('providers.connectionSuccess')}${testResult[provider.id]?.latencyMs ? ` (${testResult[provider.id]?.latencyMs}ms)` : ''}`
                                                            : `${t('providers.connectionFailed')}: ${testResult[provider.id]?.error || i18n.t('settings.providersUi.unknownError')}`}
                                                    </p>
                                                )}
                                            </div>
                                            <div className="flex items-center gap-2 flex-shrink-0">
                                                <Button
                                                    variant="outline"
                                                    size="sm"
                                                    onClick={() => deleteProvider(provider.id)}
                                                    className="justify-center"
                                                    style={{ width: '3.5rem', height: '2.25rem', minHeight: '2.25rem', padding: 0 }}
                                                >
                                                    <Trash2 className="h-4 w-4" />
                                                </Button>
                                                <TestConnectionButton
                                                    provider={provider}
                                                    testingProvider={testingProvider}
                                                    testResult={testResult}
                                                    onTest={handleTestProvider}
                                                    disabled={!provider.acpCommand || testingProvider[provider.id]}
                                                    t={t}
                                                />
                                                <Switch checked={provider.enabled} onCheckedChange={enabled => handleProviderToggle(provider.id, enabled)} />
                                            </div>
                                        </div>

                                        <div className="flex-1 min-h-0 overflow-hidden mt-6">
                                            <div className="h-full space-y-4 overflow-y-auto p-1 pb-3 pr-3">
                                                <div>
                                                    <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.providerName')}</label>
                                                    <DebouncedInput
                                                        value={provider.name}
                                                        onChange={value => handleProviderNameChange(provider.id, value)}
                                                        placeholder={i18n.t('settings.providersUi.providerNamePlaceholder')}
                                                    />
                                                </div>

                                                <div>
                                                    <label className="block text-sm font-medium mb-2">
                                                        <Terminal className="h-4 w-4 inline mr-1.5" />
                                                        {i18n.t('settings.providersUi.command')}
                                                    </label>
                                                    <DebouncedInput
                                                        value={provider.acpCommand || ''}
                                                        onChange={value => handleAcpCommandChange(provider.id, value)}
                                                        placeholder={i18n.t('settings.providersUi.commandPlaceholder')}
                                                    />
                                                    <p className="text-xs text-muted-foreground mt-1.5">{i18n.t('settings.providersUi.cliCommandHint')}</p>
                                                </div>

                                                <div>
                                                    <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.argumentsLabel')}</label>
                                                    <DebouncedInput
                                                        value={(provider.acpArgs || []).join(' ')}
                                                        onChange={value => handleAcpArgsChange(provider.id, value.split(' ').filter(Boolean))}
                                                        placeholder={i18n.t('settings.providersUi.argsPlaceholder')}
                                                    />
                                                    <p className="text-xs text-muted-foreground mt-1.5">{i18n.t('settings.providersUi.argsHint')}</p>
                                                </div>

                                                {/* ACP Auth Method - show options based on command */}
                                                {(() => {
                                                    const authMethods = getACPAuthMethods(provider.acpCommand);
                                                    // For custom providers, show all available methods if command not recognized
                                                    const allMethods =
                                                        authMethods.length > 0
                                                            ? authMethods
                                                            : Object.values(ACP_AUTH_METHODS)
                                                                  .flat()
                                                                  .filter((m, i, arr) => arr.findIndex(x => x.id === m.id) === i);
                                                    if (allMethods.length === 0) return null;
                                                    return (
                                                        <div>
                                                            <label className="block text-sm font-medium mb-2">
                                                                {i18n.t('settings.providersUi.authenticationMethod')}
                                                            </label>
                                                            <Select
                                                                value={provider.acpAuthMethodId || 'none'}
                                                                onValueChange={value =>
                                                                    handleAcpAuthMethodIdChange(provider.id, value === 'none' ? null : value)
                                                                }
                                                            >
                                                                <SelectTrigger>
                                                                    <SelectValue placeholder={i18n.t('settings.providersUi.selectAuthMethodPlaceholder')} />
                                                                </SelectTrigger>
                                                                <SelectContent>
                                                                    <SelectItem value="none">{i18n.t('settings.providersUi.noneSkipAuth')}</SelectItem>
                                                                    {allMethods.map(method => (
                                                                        <SelectItem key={method.id} value={method.id}>
                                                                            {i18n.t(method.name)}
                                                                        </SelectItem>
                                                                    ))}
                                                                </SelectContent>
                                                            </Select>
                                                            <p className="text-xs text-muted-foreground mt-1.5">
                                                                {(() => {
                                                                    const desc = allMethods.find(m => m.id === provider.acpAuthMethodId)?.description;
                                                                    return desc ? i18n.t(desc) : i18n.t('settings.providersUi.selectAuthMethodHint');
                                                                })()}
                                                            </p>
                                                        </div>
                                                    );
                                                })()}

                                                {/* Antigravity CLI (agy-acp): Google sign-in happens in the user's terminal */}
                                                {provider.acpCommand === 'agy-acp' && (
                                                    <div className="space-y-1">
                                                        <p className="text-xs text-muted-foreground">{i18n.t('settings.providersUi.runAgyLoginHint')}</p>
                                                        <p className="text-xs text-amber-600">{i18n.t('settings.providersUi.agyTermsCaveat')}</p>
                                                    </div>
                                                )}

                                                {/* API Provider for Claude Code ACP (Anthropic-compatible) */}
                                                {provider.acpCommand === 'claude-code-acp' && (
                                                    <div>
                                                        <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.apiProvider')}</label>
                                                        <Select
                                                            value={provider.acpApiProviderId || 'none'}
                                                            onValueChange={value => handleAcpApiProviderIdChange(provider.id, value === 'none' ? null : value)}
                                                        >
                                                            <SelectTrigger>
                                                                <SelectValue placeholder={i18n.t('settings.providersUi.selectApiProviderPlaceholder')} />
                                                            </SelectTrigger>
                                                            <SelectContent>
                                                                <SelectItem value="none">{i18n.t('settings.providersUi.noneUseAnthropicDirectly')}</SelectItem>
                                                                {anthropicCompatibleProviders.map(p => (
                                                                    <SelectItem key={p.id} value={p.id}>
                                                                        {p.name} ({p.type})
                                                                    </SelectItem>
                                                                ))}
                                                            </SelectContent>
                                                        </Select>
                                                        <p className="text-xs text-muted-foreground mt-1.5">
                                                            {provider.acpApiProviderId
                                                                ? i18n.t('settings.providersUi.usesProviderKeyClaudeCode')
                                                                : i18n.t('settings.providersUi.runClaudeLoginHint')}
                                                        </p>
                                                        {anthropicCompatibleProviders.length === 0 && (
                                                            <p className="text-xs text-amber-600 mt-1">
                                                                {i18n.t('settings.providersUi.noCompatibleProvidersAnthropic')}
                                                            </p>
                                                        )}
                                                    </div>
                                                )}

                                                {/* Model Mapping for Claude Code ACP with third-party providers (Custom ACP) */}
                                                {provider.acpCommand === 'claude-code-acp' &&
                                                    provider.acpApiProviderId &&
                                                    (() => {
                                                        const linkedProvider = anthropicCompatibleProviders.find(p => p.id === provider.acpApiProviderId);
                                                        // Only show for non-Anthropic providers
                                                        if (!linkedProvider || linkedProvider.type === 'anthropic') return null;
                                                        return (
                                                            <div className="space-y-3 p-3 border rounded-md bg-muted/30">
                                                                <label className="block text-sm font-medium">
                                                                    {i18n.t('settings.providersUi.modelMapping')}
                                                                </label>
                                                                <p className="text-xs text-muted-foreground -mt-1">
                                                                    {i18n.t('settings.providersUi.mapClaudeTiers', { name: linkedProvider.name })}
                                                                </p>
                                                                <div className="grid grid-cols-2 gap-3">
                                                                    <div>
                                                                        <label className="block text-xs text-muted-foreground mb-1">
                                                                            {i18n.t('settings.providersUi.defaultModelLabel')}
                                                                        </label>
                                                                        <ModelCombobox
                                                                            models={linkedProvider.availableModels}
                                                                            value={provider.acpModelMapping?.defaultModel || ''}
                                                                            onChange={value => handleAcpModelMappingChange(provider.id, 'defaultModel', value)}
                                                                            placeholder={i18n.t('settings.providersUi.selectDefaultModel')}
                                                                        />
                                                                    </div>
                                                                    <div>
                                                                        <label className="block text-xs text-muted-foreground mb-1">
                                                                            {i18n.t('settings.providersUi.opusModel')}
                                                                        </label>
                                                                        <ModelCombobox
                                                                            models={linkedProvider.availableModels}
                                                                            value={provider.acpModelMapping?.opusModel || ''}
                                                                            onChange={value => handleAcpModelMappingChange(provider.id, 'opusModel', value)}
                                                                            placeholder={i18n.t('settings.providersUi.selectOpusModel')}
                                                                        />
                                                                    </div>
                                                                    <div>
                                                                        <label className="block text-xs text-muted-foreground mb-1">
                                                                            {i18n.t('settings.providersUi.sonnetModel')}
                                                                        </label>
                                                                        <ModelCombobox
                                                                            models={linkedProvider.availableModels}
                                                                            value={provider.acpModelMapping?.sonnetModel || ''}
                                                                            onChange={value => handleAcpModelMappingChange(provider.id, 'sonnetModel', value)}
                                                                            placeholder={i18n.t('settings.providersUi.selectSonnetModel')}
                                                                        />
                                                                    </div>
                                                                    <div>
                                                                        <label className="block text-xs text-muted-foreground mb-1">
                                                                            {i18n.t('settings.providersUi.haikuModel')}
                                                                        </label>
                                                                        <ModelCombobox
                                                                            models={linkedProvider.availableModels}
                                                                            value={provider.acpModelMapping?.haikuModel || ''}
                                                                            onChange={value => handleAcpModelMappingChange(provider.id, 'haikuModel', value)}
                                                                            placeholder={i18n.t('settings.providersUi.selectHaikuModel')}
                                                                        />
                                                                    </div>
                                                                    <div className="col-span-2">
                                                                        <label className="block text-xs text-muted-foreground mb-1">
                                                                            {i18n.t('settings.providersUi.subagentModel')}
                                                                        </label>
                                                                        <ModelCombobox
                                                                            models={linkedProvider.availableModels}
                                                                            value={provider.acpModelMapping?.subagentModel || ''}
                                                                            onChange={value => handleAcpModelMappingChange(provider.id, 'subagentModel', value)}
                                                                            placeholder={i18n.t('settings.providersUi.selectSubagentModel')}
                                                                        />
                                                                    </div>
                                                                </div>
                                                            </div>
                                                        );
                                                    })()}

                                                {/* API Provider for Codex ACP (OpenAI-compatible) */}
                                                {provider.acpCommand === 'codex-acp' && (
                                                    <div>
                                                        <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.apiProvider')}</label>
                                                        <Select
                                                            value={provider.acpApiProviderId || 'none'}
                                                            onValueChange={value => handleAcpApiProviderIdChange(provider.id, value === 'none' ? null : value)}
                                                        >
                                                            <SelectTrigger>
                                                                <SelectValue placeholder={i18n.t('settings.providersUi.selectApiProviderPlaceholder')} />
                                                            </SelectTrigger>
                                                            <SelectContent>
                                                                <SelectItem value="none">{i18n.t('settings.providersUi.noneUseBuiltinAuth')}</SelectItem>
                                                                {openaiCompatibleProviders.map(p => (
                                                                    <SelectItem key={p.id} value={p.id}>
                                                                        {p.name} ({p.type})
                                                                    </SelectItem>
                                                                ))}
                                                            </SelectContent>
                                                        </Select>
                                                        <p className="text-xs text-muted-foreground mt-1.5">
                                                            {provider.acpApiProviderId
                                                                ? i18n.t('settings.providersUi.usesProviderKeyCodex')
                                                                : i18n.t('settings.providersUi.usesBuiltinCodexAuth')}
                                                        </p>
                                                        {openaiCompatibleProviders.length === 0 && (
                                                            <p className="text-xs text-amber-600 mt-1">
                                                                {i18n.t('settings.providersUi.noCompatibleProvidersOpenai')}
                                                            </p>
                                                        )}
                                                    </div>
                                                )}

                                                {mcpServers.length > 0 && (
                                                    <div>
                                                        <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.mcpServers')}</label>
                                                        <div className="border rounded-md p-3 space-y-2 max-h-40 overflow-y-auto">
                                                            {mcpServers.map(server => (
                                                                <div key={server.id} className="flex items-center gap-2">
                                                                    <Checkbox
                                                                        id={`acp-mcp-${provider.id}-${server.id}`}
                                                                        checked={(provider.acpMcpServerIds || []).includes(server.id)}
                                                                        onCheckedChange={checked => {
                                                                            const currentIds = provider.acpMcpServerIds || [];
                                                                            const newIds = checked
                                                                                ? [...currentIds, server.id]
                                                                                : currentIds.filter(id => id !== server.id);
                                                                            handleAcpMcpServerIdsChange(provider.id, newIds);
                                                                        }}
                                                                    />
                                                                    <label
                                                                        htmlFor={`acp-mcp-${provider.id}-${server.id}`}
                                                                        className="text-sm cursor-pointer flex-1"
                                                                    >
                                                                        {server.name}
                                                                    </label>
                                                                    {!server.enabled && (
                                                                        <Badge variant="secondary" className="text-xs">
                                                                            {i18n.t('settings.providersUi.disabledBadge')}
                                                                        </Badge>
                                                                    )}
                                                                </div>
                                                            ))}
                                                        </div>
                                                        <p className="text-xs text-muted-foreground mt-1.5">
                                                            {i18n.t('settings.providersUi.selectMcpServersHint')}
                                                        </p>
                                                    </div>
                                                )}

                                                {/* Models section for Custom ACP providers */}
                                                <div>
                                                    <div className="flex items-center justify-between mb-2">
                                                        <label className="block text-sm font-medium">{i18n.t('settings.providersUi.models')}</label>
                                                        <Button
                                                            variant="outline"
                                                            size="sm"
                                                            onClick={() => fetchProviderModels(provider.id)}
                                                            disabled={provider.isLoadingModels}
                                                        >
                                                            {provider.isLoadingModels ? (
                                                                <Loader2 className="h-4 w-4 animate-spin" />
                                                            ) : (
                                                                <Download className="h-4 w-4" />
                                                            )}
                                                            {i18n.t('settings.providersUi.fetch')}
                                                        </Button>
                                                    </div>

                                                    {/* Manual model input */}
                                                    <div className="mb-3">
                                                        <div className="flex gap-2">
                                                            <Input
                                                                placeholder={i18n.t('settings.providersUi.modelIdAcpPlaceholder')}
                                                                value={manualModelInput[provider.id]?.id || ''}
                                                                onChange={e =>
                                                                    setManualModelInput(prev => ({
                                                                        ...prev,
                                                                        [provider.id]: { ...prev[provider.id], id: e.target.value },
                                                                    }))
                                                                }
                                                                onKeyDown={e => {
                                                                    if (e.key === 'Enter') {
                                                                        handleAddManualModel(provider.id);
                                                                    }
                                                                }}
                                                                className="flex-1"
                                                            />
                                                            <Input
                                                                placeholder={i18n.t('settings.providersUi.displayNamePlaceholder')}
                                                                value={manualModelInput[provider.id]?.name || ''}
                                                                onChange={e =>
                                                                    setManualModelInput(prev => ({
                                                                        ...prev,
                                                                        [provider.id]: { ...prev[provider.id], name: e.target.value },
                                                                    }))
                                                                }
                                                                onKeyDown={e => {
                                                                    if (e.key === 'Enter') {
                                                                        handleAddManualModel(provider.id);
                                                                    }
                                                                }}
                                                                className="flex-1"
                                                            />
                                                            <Button
                                                                variant="outline"
                                                                onClick={() => handleAddManualModel(provider.id)}
                                                                disabled={!manualModelInput[provider.id]?.id?.trim()}
                                                            >
                                                                <Plus className="h-4 w-4" />
                                                                {i18n.t('settings.providersUi.add')}
                                                            </Button>
                                                        </div>
                                                        <p className="text-xs text-muted-foreground mt-1">{i18n.t('settings.providersUi.manualAddHint')}</p>
                                                    </div>

                                                    {provider.isLoadingModels && (
                                                        <div className="flex items-center justify-center py-4">
                                                            <RefreshCw className="h-5 w-5 animate-spin text-gray-400" />
                                                            <span className="ml-2 text-sm text-gray-600">{i18n.t('settings.providersUi.loadingModels')}</span>
                                                        </div>
                                                    )}

                                                    {provider.modelsError && (
                                                        <div className="text-red-600 text-sm py-2">
                                                            <div>
                                                                {i18n.t('settings.providersUi.errorLabel')} {provider.modelsError}
                                                            </div>
                                                            {provider.modelsErrorDetails && (
                                                                <div className="mt-1 text-xs text-red-500 whitespace-pre-wrap break-all">
                                                                    {provider.modelsErrorDetails}
                                                                </div>
                                                            )}
                                                        </div>
                                                    )}

                                                    {!provider.isLoadingModels && (provider.availableModels.length > 0 || provider.models.length > 0) && (
                                                        <div className="space-y-2">
                                                            <p className="text-xs text-muted-foreground">
                                                                {i18n.t('settings.providersUi.showingModelsEnabledFirst', {
                                                                    num: filteredModels(provider.availableModels, provider.models).length,
                                                                })}
                                                            </p>
                                                            <TooltipProvider>
                                                                <VirtualModelsList
                                                                    providerId={provider.id}
                                                                    models={filteredModels(provider.availableModels, provider.models)}
                                                                    enabledModels={provider.models}
                                                                    modelsWithCapabilities={provider.availableModelsWithCapabilities}
                                                                    onToggle={(modelId, enabled) => handleModelToggle(provider.id, modelId, enabled)}
                                                                    onDelete={modelId => handleDeleteManualModel(provider.id, modelId)}
                                                                    onEditOptions={model => handleEditModelOptions(provider.id, model)}
                                                                />
                                                            </TooltipProvider>
                                                        </div>
                                                    )}
                                                </div>

                                                <div className="text-xs text-muted-foreground bg-muted/50 rounded-md p-3 space-y-2">
                                                    <p className="font-medium">{i18n.t('settings.providersUi.installation')}</p>
                                                    <p>
                                                        {i18n.t('settings.providersUi.installNoSetupBefore')} <code className="bg-muted px-1 rounded">npx</code>{' '}
                                                        {i18n.t('settings.providersUi.installNoSetupAfter')}
                                                    </p>
                                                    <ul className="list-disc list-inside space-y-1 ml-1">
                                                        <li>
                                                            <strong>Claude Code:</strong> <CopyableCode text="npm i -g acp-extension-claude" />
                                                        </li>
                                                        <li>
                                                            <strong>Gemini CLI:</strong> <CopyableCode text="npm i -g @google/gemini-cli" />
                                                        </li>
                                                        <li>
                                                            <strong>Antigravity CLI:</strong> <CopyableCode text="npm i -g agy-acp" />
                                                        </li>
                                                        <li>
                                                            <strong>Codex CLI:</strong> <CopyableCode text="npm i -g @agentclientprotocol/codex-acp" />
                                                        </li>
                                                    </ul>
                                                </div>
                                            </div>
                                        </div>
                                    </Card>
                                )}
                            </TabsContent>
                        );
                    })}

                    {/* Plugin Providers */}
                    {sortedPluginProviders.map(provider => {
                        const isActive = activeTab === provider.id;
                        return (
                            <TabsContent
                                key={provider.id}
                                value={provider.id}
                                className={cn('mt-0 flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden', isIOS && !mobileDetail && 'hidden')}
                                forceMount={isActive ? true : undefined}
                            >
                                {isActive && (
                                    <Card className={cn('flex h-full w-full flex-col overflow-hidden', isIOS ? 'border-0 p-1 shadow-none' : 'p-6')}>
                                        {/* One line always (Been): the name truncates (full name in the tooltip); badges and the action never wrap. */}
                                        <div className="flex items-center justify-between gap-4">
                                            <div className="flex min-w-0 grow items-center gap-2">
                                                <h3 className="min-w-0 truncate text-lg font-medium" title={provider.name}>
                                                    {provider.name}
                                                </h3>
                                                <Badge variant="secondary" className="text-[10px] uppercase">
                                                    {i18n.t('settings.providersUi.pluginBadge')}
                                                </Badge>
                                                <Badge variant={provider.isAuthenticated ? 'default' : 'secondary'}>
                                                    {provider.isAuthenticated
                                                        ? i18n.t('settings.providersUi.connected')
                                                        : i18n.t('settings.providersUi.notConnected')}
                                                </Badge>
                                            </div>
                                            <div className="flex items-center gap-2 flex-shrink-0">
                                                {provider.isAuthenticated ? (
                                                    <Button
                                                        variant="outline"
                                                        size="sm"
                                                        onClick={async () => {
                                                            try {
                                                                await apiClient.logoutPluginProvider(provider.id);
                                                                toast.success(i18n.t('settings.providersUi.loggedOutSuccess'));
                                                                refreshProviders();
                                                            } catch (error) {
                                                                console.error('Logout failed:', error);
                                                                toast.error(i18n.t('settings.providersUi.logoutFailed'));
                                                            }
                                                        }}
                                                    >
                                                        <LogOut className="h-4 w-4 mr-2" />
                                                        {i18n.t('settings.providersUi.logout')}
                                                    </Button>
                                                ) : (
                                                    <Button
                                                        variant="default"
                                                        size="sm"
                                                        disabled={connectingPluginProvider === provider.id}
                                                        onClick={async () => {
                                                            setConnectingPluginProvider(provider.id);
                                                            try {
                                                                const result = await apiClient.authenticatePluginProvider(provider.id);
                                                                if (result.success) {
                                                                    toast.success(i18n.t('settings.providersUi.authSuccess'));
                                                                    await refreshProviders();
                                                                } else if (!result.cancelled) {
                                                                    toast.error(result.error || i18n.t('settings.providersUi.authFailed'));
                                                                }
                                                            } catch (error) {
                                                                console.error('Authentication failed:', error);
                                                                toast.error(i18n.t('settings.providersUi.authFailed'));
                                                            } finally {
                                                                setConnectingPluginProvider(null);
                                                            }
                                                        }}
                                                    >
                                                        {connectingPluginProvider === provider.id ? (
                                                            <>
                                                                <Loader2 className="h-4 w-4 mr-2 animate-spin" />
                                                                {i18n.t('settings.providersUi.connecting')}
                                                            </>
                                                        ) : (
                                                            <>
                                                                <Zap className="h-4 w-4 mr-2" />
                                                                {i18n.t('settings.providersUi.connect')}
                                                            </>
                                                        )}
                                                    </Button>
                                                )}
                                            </div>
                                        </div>

                                        {/* Scrollable content area */}
                                        <div className="flex-1 min-h-0 overflow-y-auto mt-4 -mx-1 px-1">
                                            {provider.description && <p className="text-sm text-muted-foreground">{provider.description}</p>}

                                            {/* Icon picker */}
                                            <div className="mt-4">
                                                <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.icon')}</label>
                                                <ProviderIconPicker
                                                    value={provider.icon}
                                                    onChange={iconId => handleProviderIconChange(provider.id, iconId)}
                                                    defaultIcon={<Plug className="size-5 shrink-0 text-foreground/40" />}
                                                />
                                            </div>

                                            {/* Multi-Account Section */}
                                            {provider.supportsMultiAccount && provider.isAuthenticated && (
                                                <div className="mt-4 space-y-3">
                                                    <div className="flex items-center justify-between">
                                                        <label className="text-sm font-medium">
                                                            {i18n.t('settings.providersUi.connectedAccounts', { num: provider.accounts?.length || 0 })}
                                                        </label>
                                                        <div className="flex items-center gap-2">
                                                            <Button
                                                                variant="ghost"
                                                                size="sm"
                                                                disabled={refreshingQuotasProvider === provider.id}
                                                                onClick={async () => {
                                                                    setRefreshingQuotasProvider(provider.id);
                                                                    try {
                                                                        await apiClient.refreshProviderQuotas(provider.id);
                                                                        toast.success(i18n.t('settings.providersUi.quotasRefreshed'));
                                                                        await refreshProviders();
                                                                    } catch (error) {
                                                                        console.error('Failed to refresh quotas:', error);
                                                                        toast.error(i18n.t('settings.providersUi.refreshQuotasFailed'));
                                                                    } finally {
                                                                        setRefreshingQuotasProvider(null);
                                                                    }
                                                                }}
                                                                title={i18n.t('settings.providersUi.refreshQuotasTitle')}
                                                            >
                                                                <RefreshCw
                                                                    className={`h-4 w-4 ${refreshingQuotasProvider === provider.id ? 'animate-spin' : ''}`}
                                                                />
                                                            </Button>
                                                            <Button
                                                                variant="outline"
                                                                size="sm"
                                                                disabled={connectingPluginProvider === provider.id}
                                                                onClick={async () => {
                                                                    setConnectingPluginProvider(provider.id);
                                                                    try {
                                                                        const result = await apiClient.authenticatePluginProvider(provider.id);
                                                                        if (result.success) {
                                                                            toast.success(i18n.t('settings.providersUi.accountAdded'));
                                                                            await refreshProviders();
                                                                        } else if (!result.cancelled) {
                                                                            toast.error(result.error || i18n.t('settings.providersUi.addAccountFailed'));
                                                                        }
                                                                    } catch (error) {
                                                                        console.error('Failed to add account:', error);
                                                                        toast.error(i18n.t('settings.providersUi.addAccountFailed'));
                                                                    } finally {
                                                                        setConnectingPluginProvider(null);
                                                                    }
                                                                }}
                                                            >
                                                                {connectingPluginProvider === provider.id ? (
                                                                    <>
                                                                        <Loader2 className="h-4 w-4 mr-1 animate-spin" />
                                                                        {i18n.t('settings.providersUi.adding')}
                                                                    </>
                                                                ) : (
                                                                    <>
                                                                        <Plus className="h-4 w-4 mr-1" />
                                                                        {i18n.t('settings.providersUi.addAccount')}
                                                                    </>
                                                                )}
                                                            </Button>
                                                        </div>
                                                    </div>

                                                    {/* Account List */}
                                                    {provider.accounts && provider.accounts.length > 0 && (
                                                        <div className="space-y-2 max-h-[200px] overflow-y-auto">
                                                            {provider.accounts.map(account => (
                                                                <div
                                                                    key={account.id}
                                                                    className="flex items-center justify-between p-3 rounded-lg border bg-muted/30"
                                                                >
                                                                    <div className="flex items-center gap-3">
                                                                        {account.avatarUrl ? (
                                                                            <img
                                                                                src={account.avatarUrl}
                                                                                alt={account.email || account.label || account.id}
                                                                                referrerPolicy="no-referrer"
                                                                                className="h-8 w-8 rounded-full object-cover bg-primary/10"
                                                                                onError={e => {
                                                                                    const img = e.currentTarget;
                                                                                    img.style.display = 'none';
                                                                                    const fallback = img.nextElementSibling as HTMLElement | null;
                                                                                    if (fallback) fallback.style.display = 'flex';
                                                                                }}
                                                                            />
                                                                        ) : null}
                                                                        <div
                                                                            className="h-8 w-8 rounded-full bg-primary/10 flex items-center justify-center"
                                                                            style={account.avatarUrl ? { display: 'none' } : undefined}
                                                                        >
                                                                            <User className="h-4 w-4" />
                                                                        </div>
                                                                        <div className="min-w-0 flex-1">
                                                                            <p className="text-sm font-medium">
                                                                                {account.email ||
                                                                                    account.label ||
                                                                                    i18n.t('settings.providersUi.accountFallback', { id: account.id })}
                                                                            </p>
                                                                            {/* Show quota information if available - summary by default, full list on hover */}
                                                                            {account.quota?.models &&
                                                                                account.quota.models.length > 0 &&
                                                                                (() => {
                                                                                    const summary = summarizeQuotaByFamily(account.quota.models);
                                                                                    return (
                                                                                        <HoverCard openDelay={200} closeDelay={100}>
                                                                                            <HoverCardTrigger asChild>
                                                                                                <div className="mt-1 flex items-center gap-2 cursor-pointer">
                                                                                                    {summary.map(s => (
                                                                                                        <span
                                                                                                            key={s.family}
                                                                                                            className="text-xs flex items-center gap-0.5"
                                                                                                        >
                                                                                                            <span className="text-muted-foreground">
                                                                                                                {s.family}
                                                                                                            </span>
                                                                                                            <span
                                                                                                                className={`font-medium ${
                                                                                                                    s.minPercentage >= 50
                                                                                                                        ? 'text-emerald-400/70'
                                                                                                                        : s.minPercentage >= 20
                                                                                                                          ? 'text-amber-400/70'
                                                                                                                          : 'text-rose-400/70'
                                                                                                                }`}
                                                                                                            >
                                                                                                                {s.minPercentage}%
                                                                                                            </span>
                                                                                                        </span>
                                                                                                    ))}
                                                                                                </div>
                                                                                            </HoverCardTrigger>
                                                                                            <HoverCardContent className="w-80" align="start">
                                                                                                <div className="space-y-2">
                                                                                                    <p className="text-sm font-medium">
                                                                                                        {i18n.t('settings.providersUi.quotaDetails')}
                                                                                                    </p>
                                                                                                    <div className="space-y-1">
                                                                                                        {account.quota.models.map(model => (
                                                                                                            <div
                                                                                                                key={model.name}
                                                                                                                className="text-xs flex items-center justify-between gap-2"
                                                                                                            >
                                                                                                                <span
                                                                                                                    className="text-muted-foreground truncate max-w-[160px]"
                                                                                                                    title={model.name}
                                                                                                                >
                                                                                                                    {model.name.replace(/^models\//, '')}
                                                                                                                </span>
                                                                                                                <span className="flex items-center gap-1.5 shrink-0">
                                                                                                                    <span
                                                                                                                        className={`font-medium ${
                                                                                                                            model.percentage >= 50
                                                                                                                                ? 'text-emerald-400/70'
                                                                                                                                : model.percentage >= 20
                                                                                                                                  ? 'text-amber-400/70'
                                                                                                                                  : 'text-rose-400/70'
                                                                                                                        }`}
                                                                                                                    >
                                                                                                                        {model.percentage}%
                                                                                                                    </span>
                                                                                                                    <span className="text-muted-foreground">
                                                                                                                        {formatQuotaTimeRemaining(
                                                                                                                            model.resetTime
                                                                                                                        )}
                                                                                                                    </span>
                                                                                                                </span>
                                                                                                            </div>
                                                                                                        ))}
                                                                                                    </div>
                                                                                                </div>
                                                                                            </HoverCardContent>
                                                                                        </HoverCard>
                                                                                    );
                                                                                })()}
                                                                            {/* Fallback to old rate limit display if no quota data */}
                                                                            {account.isRateLimited &&
                                                                                (!account.quota?.models || account.quota.models.length === 0) && (
                                                                                    <p className="text-xs text-amber-500 flex items-center gap-1">
                                                                                        <Clock className="h-3 w-3" />
                                                                                        {i18n.t('settings.providersUi.rateLimited')}
                                                                                        {account.rateLimitResetAt && (
                                                                                            <span>
                                                                                                {i18n.t('settings.providersUi.rateLimitResets', {
                                                                                                    minutes: Math.ceil(
                                                                                                        (account.rateLimitResetAt - Date.now()) / 1000 / 60
                                                                                                    ),
                                                                                                })}
                                                                                            </span>
                                                                                        )}
                                                                                    </p>
                                                                                )}
                                                                        </div>
                                                                    </div>
                                                                    <Button
                                                                        variant="ghost"
                                                                        size="sm"
                                                                        onClick={async () => {
                                                                            try {
                                                                                await apiClient.removeProviderAccount(provider.id, account.id);
                                                                                toast.success(i18n.t('settings.providersUi.accountRemoved'));
                                                                                refreshProviders();
                                                                            } catch (error) {
                                                                                console.error('Failed to remove account:', error);
                                                                                toast.error(i18n.t('settings.providersUi.removeAccountFailed'));
                                                                            }
                                                                        }}
                                                                        disabled={(provider.accounts?.length || 0) <= 1}
                                                                        title={
                                                                            (provider.accounts?.length || 0) <= 1
                                                                                ? i18n.t('settings.providersUi.cannotRemoveOnlyAccount')
                                                                                : i18n.t('settings.providersUi.removeAccount')
                                                                        }
                                                                    >
                                                                        <Trash2 className="h-4 w-4 text-muted-foreground" />
                                                                    </Button>
                                                                </div>
                                                            ))}
                                                        </div>
                                                    )}
                                                </div>
                                            )}

                                            {/* Proxy Endpoints Section for plugin providers (OpenAI and OpenAI-compatible SDK types) */}
                                            {provider.isAuthenticated && (
                                                <div className="mt-4">
                                                    <ProxyEndpointsSection
                                                        providerId={provider.id}
                                                        providerName={provider.name}
                                                        providerType={provider.type}
                                                        enabledModels={provider.models}
                                                        sdkType={provider.sdkType}
                                                    />
                                                </div>
                                            )}

                                            {/* Models Section */}
                                            <div className="mt-6">
                                                <div className="flex items-center justify-between mb-2">
                                                    <label className="block text-sm font-medium">
                                                        {i18n.t('settings.providersUi.availableModels')}
                                                        {provider.availableModels && provider.availableModels.length > 0 && (
                                                            <span className="text-xs text-muted-foreground font-normal ml-2">
                                                                {i18n.t('settings.providersUi.showingModelsEnabledFirst', {
                                                                    num: filteredModels(provider.availableModels, provider.models || []).length,
                                                                })}
                                                            </span>
                                                        )}
                                                    </label>
                                                    <Button
                                                        variant="outline"
                                                        size="sm"
                                                        onClick={() => fetchProviderModels(provider.id)}
                                                        disabled={provider.isLoadingModels}
                                                    >
                                                        {provider.isLoadingModels ? (
                                                            <Loader2 className="h-4 w-4 animate-spin" />
                                                        ) : (
                                                            <Download className="h-4 w-4" />
                                                        )}
                                                        {i18n.t('settings.providersUi.fetch')}
                                                    </Button>
                                                </div>

                                                {provider.isLoadingModels && (
                                                    <div className="flex items-center justify-center py-4">
                                                        <RefreshCw className="h-5 w-5 animate-spin text-gray-400" />
                                                        <span className="ml-2 text-sm text-gray-600">{i18n.t('settings.providersUi.loadingModels')}</span>
                                                    </div>
                                                )}

                                                {provider.modelsError && (
                                                    <div className="text-red-600 text-sm py-2">
                                                        {i18n.t('settings.providersUi.errorLabel')} {provider.modelsError}
                                                        {provider.modelsErrorDetails && (
                                                            <div className="mt-1 text-xs text-red-500 whitespace-pre-wrap break-all">
                                                                {provider.modelsErrorDetails}
                                                            </div>
                                                        )}
                                                    </div>
                                                )}

                                                {(provider.availableModels?.length > 0 || (provider.models?.length ?? 0) > 0) && (
                                                    <div className="mb-3">
                                                        <div className="relative">
                                                            <Search className="absolute left-3 top-2.5 h-4 w-4 text-gray-400" />
                                                            <Input
                                                                placeholder={i18n.t('settings.providersUi.searchModelsPlaceholder')}
                                                                value={searchQuery}
                                                                onChange={e => setSearchQuery(e.target.value)}
                                                                className="pl-10"
                                                            />
                                                        </div>
                                                    </div>
                                                )}

                                                {!provider.isLoadingModels && provider.availableModels && provider.availableModels.length > 0 ? (
                                                    <VirtualModelsList
                                                        providerId={provider.id}
                                                        models={filteredModels(provider.availableModels, provider.models || [])}
                                                        enabledModels={provider.models || []}
                                                        modelsWithCapabilities={provider.availableModelsWithCapabilities || []}
                                                        onToggle={(modelId, enabled) => handleModelToggle(provider.id, modelId, enabled)}
                                                        onEditOptions={model => handleEditModelOptions(provider.id, model)}
                                                    />
                                                ) : !provider.isLoadingModels && !provider.modelsError ? (
                                                    <p className="text-sm text-muted-foreground">{i18n.t('settings.providersUi.noModelsConnectFirst')}</p>
                                                ) : null}
                                            </div>

                                            {/* Plugin Info */}
                                            {provider.pluginId && (
                                                <div className="mt-4 text-xs text-muted-foreground bg-muted/50 rounded-md p-3">
                                                    <p>
                                                        <strong>{i18n.t('settings.providersUi.pluginIdLabel')}</strong> {provider.pluginId}
                                                    </p>
                                                    <p>
                                                        <strong>{i18n.t('settings.providersUi.authTypeLabel')}</strong> {provider.authType || 'N/A'}
                                                    </p>
                                                </div>
                                            )}
                                        </div>
                                    </Card>
                                )}
                            </TabsContent>
                        );
                    })}
                </Tabs>
            </div>

            {/* Custom Provider Dialog */}
            <Dialog open={showCustomDialog} onOpenChange={setShowCustomDialog}>
                <DialogContent>
                    <DialogHeader>
                        <DialogTitle>{i18n.t('settings.providersUi.addCustomProvider')}</DialogTitle>
                    </DialogHeader>
                    <div className="space-y-4 px-6 pb-6">
                        <div>
                            <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.providerName')}</label>
                            <Input
                                value={customProvider.name}
                                onChange={e => setCustomProvider(prev => ({ ...prev, name: e.target.value }))}
                                placeholder={i18n.t('settings.providersUi.myCustomProviderPlaceholder')}
                            />
                        </div>
                        <div>
                            <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.icon')}</label>
                            <ProviderIconPicker value={customProvider.icon} onChange={iconId => setCustomProvider(prev => ({ ...prev, icon: iconId }))} />
                            <p className="text-xs text-muted-foreground mt-1.5">{i18n.t('settings.providersUi.iconPickHint')}</p>
                        </div>
                        <div>
                            <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.baseUrl')}</label>
                            <Input
                                value={customProvider.baseURL}
                                onChange={e => setCustomProvider(prev => ({ ...prev, baseURL: e.target.value }))}
                                placeholder="https://api.example.com/v1"
                            />
                            <BaseURLVersionHint url={customProvider.baseURL} />
                        </div>
                        <div>
                            <label className="block text-sm font-medium mb-2">
                                {i18n.t('settings.providersUi.apiKey')}
                                <span className="text-muted-foreground font-normal ml-1">({t('common.optional')})</span>
                            </label>
                            <Input
                                type="password"
                                value={customProvider.apiKey}
                                onChange={e => setCustomProvider(prev => ({ ...prev, apiKey: e.target.value }))}
                                placeholder="your-api-key"
                            />
                        </div>
                        <div>
                            <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.apiFormat')}</label>
                            <Select
                                value={customProvider.apiFormat}
                                onValueChange={value =>
                                    setCustomProvider(prev => ({ ...prev, apiFormat: value as 'openai-chat' | 'openai-responses' | 'anthropic' }))
                                }
                            >
                                <SelectTrigger>
                                    <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                    <SelectItem value="openai-chat">Chat Completions (/chat/completions)</SelectItem>
                                    <SelectItem value="openai-responses">Responses (/responses)</SelectItem>
                                    <SelectItem value="anthropic">Anthropic Messages (/v1/messages)</SelectItem>
                                </SelectContent>
                            </Select>
                            <p className="text-xs text-muted-foreground mt-1.5">{i18n.t('settings.providersUi.apiFormatHint')}</p>
                        </div>
                        {customProvider.apiFormat === 'openai-chat' && (
                            <div className="flex items-center justify-between">
                                <div>
                                    <p className="text-sm font-medium">{i18n.t('settings.providersUi.useMaxCompletionTokens')}</p>
                                    <p className="text-xs text-muted-foreground">{i18n.t('settings.providersUi.maxCompletionTokensHint')}</p>
                                </div>
                                <Switch
                                    checked={customProvider.useMaxCompletionTokens}
                                    onCheckedChange={checked => setCustomProvider(prev => ({ ...prev, useMaxCompletionTokens: checked }))}
                                />
                            </div>
                        )}
                        <div className="flex items-center justify-between rounded-md border border-border/60 p-3">
                            <div className="pr-4">
                                <p className="text-sm font-medium">{i18n.t('settings.providersUi.asyncImageGeneration')}</p>
                                <p className="text-xs text-muted-foreground">{i18n.t('settings.providersUi.asyncImageGenerationHint')}</p>
                            </div>
                            <Switch
                                checked={customProvider.imageGenerationMode === 'async'}
                                onCheckedChange={checked => setCustomProvider(prev => ({ ...prev, imageGenerationMode: checked ? 'async' : 'sync' }))}
                            />
                        </div>
                        <div className="mt-4 mb-2">
                            <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.customHeadersJson')}</label>
                            <Textarea
                                value={customProvider.customHeaders || ''}
                                onChange={e => setCustomProvider(prev => ({ ...prev, customHeaders: e.target.value }))}
                                placeholder={'{\n  "User-Agent": "claude-code/0.1.0"\n}'}
                                className="font-mono text-xs min-h-[80px]"
                            />
                            <p className="text-xs text-muted-foreground mt-1.5">{i18n.t('settings.providersUi.customHeadersHint')}</p>
                        </div>
                    </div>
                    <DialogFooter>
                        <Button variant="outline" onClick={() => setShowCustomDialog(false)}>
                            {i18n.t('settings.providersUi.cancel')}
                        </Button>
                        <Button onClick={createCustomProvider} disabled={!customProvider.name.trim() || !customProvider.baseURL.trim()}>
                            {i18n.t('settings.providersUi.addProvider')}
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>

            {/* Custom ACP Provider Dialog */}
            <Dialog open={showCustomACPDialog} onOpenChange={setShowCustomACPDialog}>
                <DialogContent>
                    <DialogHeader>
                        <DialogTitle>
                            <Terminal className="h-5 w-5 inline mr-2" />
                            {i18n.t('settings.providersUi.addCustomAcpProvider')}
                        </DialogTitle>
                    </DialogHeader>
                    <div className="space-y-4 px-6 pb-6">
                        <div>
                            <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.providerName')}</label>
                            <Input
                                value={customACPProvider.name}
                                onChange={e => setCustomACPProvider(prev => ({ ...prev, name: e.target.value }))}
                                placeholder={i18n.t('settings.providersUi.myCustomAcpProviderPlaceholder')}
                            />
                        </div>
                        <div>
                            <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.command')}</label>
                            <Input
                                value={customACPProvider.acpCommand}
                                onChange={e => setCustomACPProvider(prev => ({ ...prev, acpCommand: e.target.value }))}
                                placeholder={i18n.t('settings.providersUi.commandPlaceholder')}
                            />
                            <p className="text-xs text-muted-foreground mt-1.5">{i18n.t('settings.providersUi.cliCommandHint')}</p>
                        </div>
                        <div>
                            <label className="block text-sm font-medium mb-2">{i18n.t('settings.providersUi.argumentsOptional')}</label>
                            <Input
                                value={customACPProvider.acpArgs}
                                onChange={e => setCustomACPProvider(prev => ({ ...prev, acpArgs: e.target.value }))}
                                placeholder={i18n.t('settings.providersUi.argsPlaceholder')}
                            />
                            <p className="text-xs text-muted-foreground mt-1.5">{i18n.t('settings.providersUi.argsHint')}</p>
                        </div>
                        <div className="text-xs text-muted-foreground bg-muted/50 rounded-md p-3 space-y-1">
                            <p className="font-medium">{i18n.t('settings.providersUi.note')}</p>
                            <p>{i18n.t('settings.providersUi.acpNote')}</p>
                        </div>
                    </div>
                    <DialogFooter>
                        <Button variant="outline" onClick={() => setShowCustomACPDialog(false)}>
                            {i18n.t('settings.providersUi.cancel')}
                        </Button>
                        <Button onClick={createCustomACPProvider} disabled={!customACPProvider.name.trim() || !customACPProvider.acpCommand.trim()}>
                            {i18n.t('settings.providersUi.addCustomAcpProvider')}
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>

            {/* Model Provider Options Dialog */}
            <Dialog open={!!editingModelOptions} onOpenChange={open => !open && setEditingModelOptions(null)}>
                <DialogContent className="max-w-lg max-h-[90vh] overflow-y-auto">
                    <DialogHeader>
                        <DialogTitle className="flex items-center gap-2">
                            <Settings2 className="h-5 w-5" />
                            {i18n.t('settings.providersUi.modelOptions')}
                        </DialogTitle>
                    </DialogHeader>
                    <div className="space-y-6 px-6 pb-6">
                        <p className="text-sm text-muted-foreground">
                            {i18n.t('settings.providersUi.configureOptionsFor')}{' '}
                            <code className="text-foreground bg-muted px-1 rounded">
                                {editingModelOptions ? extractModelId(editingModelOptions.model.id) : ''}
                            </code>
                        </p>

                        {/* Model Capabilities Section */}
                        <div className="space-y-3">
                            <div className="flex items-center justify-between">
                                <label className="text-sm font-medium">{i18n.t('settings.providersUi.modelCapabilities')}</label>
                                {/* Show reset button when any value differs from auto-detected */}
                                {(editingCapabilities.vision !== autoDetectedCapabilities.vision ||
                                    editingCapabilities.imageOutput !== autoDetectedCapabilities.imageOutput ||
                                    editingCapabilities.functionCalling !== autoDetectedCapabilities.functionCalling ||
                                    editingCapabilities.reasoning !== autoDetectedCapabilities.reasoning ||
                                    !sameLevels(editingReasoningLevels, autoReasoningLevels) ||
                                    editingCapabilities.embedding !== autoDetectedCapabilities.embedding ||
                                    editingCapabilities.contextWindow !== autoDetectedCapabilities.contextWindow ||
                                    editingCapabilities.maxOutputTokens !== autoDetectedCapabilities.maxOutputTokens ||
                                    PRICING_KEYS.some(key => editingCapabilities.pricing?.[key] !== autoDetectedCapabilities.pricing?.[key])) && (
                                    <Button
                                        variant="ghost"
                                        size="sm"
                                        className="h-6 px-2 text-xs text-muted-foreground hover:text-foreground"
                                        onClick={() => setEditingCapabilities(autoDetectedCapabilities)}
                                    >
                                        <RotateCcw className="h-3 w-3 mr-1" />
                                        {i18n.t('settings.providersUi.resetToDefault')}
                                    </Button>
                                )}
                            </div>
                            <p className="text-xs text-muted-foreground">{i18n.t('settings.providersUi.overrideCapabilitiesHint')}</p>
                            <div className="grid grid-cols-2 gap-3">
                                <div className="flex items-center justify-between p-2 rounded-md bg-muted/50">
                                    <div className="flex items-center gap-2">
                                        <Eye className="h-3.5 w-3.5 text-muted-foreground" />
                                        <span className="text-sm">{i18n.t('settings.providersUi.capVision')}</span>
                                        {editingCapabilities.vision === autoDetectedCapabilities.vision && autoDetectedCapabilities.vision && (
                                            <span className="text-[10px] text-muted-foreground/60">{i18n.t('settings.providersUi.autoSuffix')}</span>
                                        )}
                                    </div>
                                    <Switch
                                        checked={editingCapabilities.vision ?? false}
                                        onCheckedChange={checked => setEditingCapabilities(prev => ({ ...prev, vision: checked }))}
                                    />
                                </div>
                                <div className="flex items-center justify-between p-2 rounded-md bg-muted/50">
                                    <div className="flex items-center gap-2">
                                        <ImageIcon className="h-3.5 w-3.5 text-muted-foreground" />
                                        <span className="text-sm">{i18n.t('settings.providersUi.imageOutput')}</span>
                                        {editingCapabilities.imageOutput === autoDetectedCapabilities.imageOutput && autoDetectedCapabilities.imageOutput && (
                                            <span className="text-[10px] text-muted-foreground/60">{i18n.t('settings.providersUi.autoSuffix')}</span>
                                        )}
                                    </div>
                                    <Switch
                                        checked={editingCapabilities.imageOutput ?? false}
                                        onCheckedChange={checked => setEditingCapabilities(prev => ({ ...prev, imageOutput: checked }))}
                                    />
                                </div>
                                <div className="flex items-center justify-between p-2 rounded-md bg-muted/50">
                                    <div className="flex items-center gap-2">
                                        <Wrench className="h-3.5 w-3.5 text-muted-foreground" />
                                        <span className="text-sm">{i18n.t('settings.providersUi.toolCalling')}</span>
                                        {editingCapabilities.functionCalling === autoDetectedCapabilities.functionCalling &&
                                            autoDetectedCapabilities.functionCalling && (
                                                <span className="text-[10px] text-muted-foreground/60">{i18n.t('settings.providersUi.autoSuffix')}</span>
                                            )}
                                    </div>
                                    <Switch
                                        checked={editingCapabilities.functionCalling ?? false}
                                        onCheckedChange={checked => setEditingCapabilities(prev => ({ ...prev, functionCalling: checked }))}
                                    />
                                </div>
                                <div className="flex items-center justify-between p-2 rounded-md bg-muted/50">
                                    <div className="flex items-center gap-2">
                                        <Brain className="h-3.5 w-3.5 text-muted-foreground" />
                                        <span className="text-sm">{i18n.t('settings.providersUi.capReasoning')}</span>
                                        {editingCapabilities.reasoning === autoDetectedCapabilities.reasoning && autoDetectedCapabilities.reasoning && (
                                            <span className="text-[10px] text-muted-foreground/60">{i18n.t('settings.providersUi.autoSuffix')}</span>
                                        )}
                                    </div>
                                    <Switch
                                        checked={editingCapabilities.reasoning ?? false}
                                        onCheckedChange={checked => setEditingCapabilities(prev => ({ ...prev, reasoning: checked }))}
                                    />
                                </div>
                                <div className="flex items-center justify-between p-2 rounded-md bg-muted/50">
                                    <div className="flex items-center gap-2">
                                        <Database className="h-3.5 w-3.5 text-muted-foreground" />
                                        <span className="text-sm">{i18n.t('settings.providersUi.capEmbedding')}</span>
                                        {editingCapabilities.embedding === autoDetectedCapabilities.embedding && autoDetectedCapabilities.embedding && (
                                            <span className="text-[10px] text-muted-foreground/60">{i18n.t('settings.providersUi.autoSuffix')}</span>
                                        )}
                                    </div>
                                    <Switch
                                        checked={editingCapabilities.embedding ?? false}
                                        onCheckedChange={checked => setEditingCapabilities(prev => ({ ...prev, embedding: checked }))}
                                    />
                                </div>
                            </div>
                            {editingCapabilities.reasoning && (
                                <div className="space-y-1.5">
                                    <div className="flex items-baseline justify-between gap-3">
                                        <label className="text-xs text-muted-foreground">{i18n.t('settings.providersUi.reasoningLevels')}</label>
                                        {sameLevels(editingReasoningLevels, autoReasoningLevels) && (
                                            <span className="text-[10px] text-muted-foreground/60">{i18n.t('settings.providersUi.autoSuffix')}</span>
                                        )}
                                    </div>
                                    <div className="flex flex-wrap gap-1.5">
                                        {CONFIGURABLE_REASONING_LEVELS.map(level => {
                                            const on = editingReasoningLevels.includes(level);
                                            return (
                                                <button
                                                    key={level}
                                                    type="button"
                                                    aria-pressed={on}
                                                    // Keep at least one level: an empty list would mean "the standard scale"
                                                    disabled={on && editingReasoningLevels.length === 1}
                                                    onClick={() =>
                                                        setEditingCapabilities(prev => {
                                                            const current = new Set(prev.reasoningLevels ?? autoReasoningLevels);
                                                            if (current.has(level)) current.delete(level);
                                                            else current.add(level);
                                                            return { ...prev, reasoningLevels: CONFIGURABLE_REASONING_LEVELS.filter(l => current.has(l)) };
                                                        })
                                                    }
                                                    className={cn(
                                                        'h-7 rounded-md border px-2.5 text-xs transition-colors disabled:cursor-not-allowed',
                                                        on
                                                            ? 'border-foreground/20 bg-foreground/[0.07] text-foreground'
                                                            : 'border-border/70 bg-transparent text-muted-foreground hover:bg-muted hover:text-foreground'
                                                    )}
                                                >
                                                    {REASONING_LEVEL_LABELS[level]}
                                                </button>
                                            );
                                        })}
                                    </div>
                                    <p className="text-xs text-muted-foreground/80">{i18n.t('settings.providersUi.reasoningLevelsHint')}</p>
                                    {editingReasoningLevels.length < CONFIGURABLE_REASONING_LEVELS.length && (
                                        <div className="space-y-1 pt-0.5">
                                            <p className="text-xs text-muted-foreground/80">{i18n.t('settings.providersUi.reasoningLevelsMapping')}</p>
                                            <div className="divide-y divide-border/50 rounded-md border border-border/60">
                                                {CONFIGURABLE_REASONING_LEVELS.filter(level => !editingReasoningLevels.includes(level)).map(level => (
                                                    <div key={level} className="flex items-center gap-2 px-2.5 py-1 text-xs">
                                                        <span className="w-14 text-left text-muted-foreground">{REASONING_LEVEL_LABELS[level]}</span>
                                                        <ArrowRight className="size-3 text-muted-foreground/60" />
                                                        <span className="text-foreground">
                                                            {REASONING_LEVEL_LABELS[snapReasoningLevel(level, editingReasoningLevels)]}
                                                        </span>
                                                    </div>
                                                ))}
                                            </div>
                                        </div>
                                    )}
                                </div>
                            )}
                            <div className="grid grid-cols-2 gap-3">
                                <div className="space-y-1">
                                    <label className="text-xs text-muted-foreground">{i18n.t('settings.providersUi.contextWindow')}</label>
                                    <Input
                                        type="number"
                                        placeholder={
                                            autoDetectedCapabilities.contextWindow
                                                ? i18n.t('settings.providersUi.autoValue', {
                                                      value: autoDetectedCapabilities.contextWindow.toLocaleString(),
                                                  })
                                                : 'e.g., 128000'
                                        }
                                        value={editingCapabilities.contextWindow || ''}
                                        onChange={e =>
                                            setEditingCapabilities(prev => ({
                                                ...prev,
                                                contextWindow: e.target.value ? parseInt(e.target.value, 10) : undefined,
                                            }))
                                        }
                                        className="h-8"
                                    />
                                </div>
                                <div className="space-y-1">
                                    <label className="text-xs text-muted-foreground">{i18n.t('settings.providersUi.maxOutputTokens')}</label>
                                    <Input
                                        type="number"
                                        placeholder={
                                            autoDetectedCapabilities.maxOutputTokens
                                                ? i18n.t('settings.providersUi.autoValue', {
                                                      value: autoDetectedCapabilities.maxOutputTokens.toLocaleString(),
                                                  })
                                                : 'e.g., 4096'
                                        }
                                        value={editingCapabilities.maxOutputTokens || ''}
                                        onChange={e =>
                                            setEditingCapabilities(prev => ({
                                                ...prev,
                                                maxOutputTokens: e.target.value ? parseInt(e.target.value, 10) : undefined,
                                            }))
                                        }
                                        className="h-8"
                                    />
                                </div>
                            </div>
                            {/* Unit prices — what the Usage page multiplies tokens by */}
                            <div className="space-y-1.5 pt-1">
                                <div className="flex items-baseline justify-between">
                                    <label className="text-xs text-muted-foreground">{i18n.t('settings.providersUi.pricing')}</label>
                                    <span className="text-[11px] text-muted-foreground/70">{i18n.t('settings.providersUi.pricingUnit')}</span>
                                </div>
                                <div className="grid grid-cols-4 gap-3">
                                    {PRICING_KEYS.map(key => {
                                        const autoPrice = autoDetectedCapabilities.pricing?.[key];
                                        const value = editingCapabilities.pricing?.[key];
                                        return (
                                            <div key={key} className="space-y-1">
                                                <label className="text-[11px] text-muted-foreground/80">{i18n.t(`settings.providersUi.pricing_${key}`)}</label>
                                                <Input
                                                    type="number"
                                                    min={0}
                                                    step="any"
                                                    inputMode="decimal"
                                                    placeholder={
                                                        autoPrice !== undefined
                                                            ? i18n.t('settings.providersUi.autoValue', { value: `$${autoPrice}` })
                                                            : i18n.t('settings.providersUi.pricingUnknown')
                                                    }
                                                    value={value ?? ''}
                                                    onChange={e => {
                                                        const raw = e.target.value;
                                                        const parsed = raw === '' ? undefined : Number(raw);
                                                        setEditingCapabilities(prev => {
                                                            const pricing = { ...prev.pricing };
                                                            if (parsed === undefined || !Number.isFinite(parsed) || parsed < 0) delete pricing[key];
                                                            else pricing[key] = parsed;
                                                            return { ...prev, pricing: Object.keys(pricing).length > 0 ? pricing : undefined };
                                                        });
                                                    }}
                                                    className="h-8"
                                                />
                                            </div>
                                        );
                                    })}
                                </div>
                            </div>
                        </div>

                        {editingCapabilities.imageOutput && (
                            <div className="space-y-2">
                                <label className="text-sm font-medium">{i18n.t('settings.providersUi.imageGenerationRequestMode')}</label>
                                <Select
                                    value={modelImageGenerationMode}
                                    onValueChange={value => setModelImageGenerationMode(value as 'inherit' | 'sync' | 'async')}
                                >
                                    <SelectTrigger>
                                        <SelectValue />
                                    </SelectTrigger>
                                    <SelectContent>
                                        <SelectItem value="inherit">{i18n.t('settings.providersUi.imageGenerationModeInherit')}</SelectItem>
                                        <SelectItem value="sync">{i18n.t('settings.providersUi.imageGenerationModeSync')}</SelectItem>
                                        <SelectItem value="async">{i18n.t('settings.providersUi.imageGenerationModeAsync')}</SelectItem>
                                    </SelectContent>
                                </Select>
                                <p className="text-xs text-muted-foreground">{i18n.t('settings.providersUi.imageGenerationRequestModeHint')}</p>
                            </div>
                        )}

                        {/* Provider Options JSON Section — not for plugin providers: the plugin
                            owns its request options, per-model JSON here is never applied. */}
                        {providers.find(p => p.id === editingModelOptions?.providerId)?.type !== 'plugin' && (
                            <div className="space-y-2">
                                <label className="text-sm font-medium">{i18n.t('settings.providersUi.providerOptionsJson')}</label>
                                <textarea
                                    className="w-full h-32 p-3 text-sm font-mono bg-muted border rounded-md resize-none focus:outline-none focus:ring-2 focus:ring-ring"
                                    value={modelOptionsJson}
                                    onChange={e => {
                                        setModelOptionsJson(e.target.value);
                                        setModelOptionsError(null);
                                    }}
                                    placeholder='{\n  "thinking": { "type": "disabled" }\n}'
                                    spellCheck={false}
                                />
                                {modelOptionsError && <p className="text-sm text-destructive">{modelOptionsError}</p>}
                                <p className="text-xs text-muted-foreground">
                                    {i18n.t('settings.providersUi.exampleLabel')} <code>{'{ "thinking": { "type": "disabled" } }'}</code>{' '}
                                    {i18n.t('settings.providersUi.disableReasoningExampleHint')}
                                </p>
                            </div>
                        )}

                        {/* Per-model Custom Headers + Extra Body — custom providers only:
                            that's the request path where they're applied. */}
                        {providers.find(p => p.id === editingModelOptions?.providerId)?.type === 'custom' && (
                            <>
                                <div className="space-y-2">
                                    <label className="text-sm font-medium">{i18n.t('settings.providersUi.customHeadersJson')}</label>
                                    <textarea
                                        className="w-full h-24 p-3 text-sm font-mono bg-muted border rounded-md resize-none focus:outline-none focus:ring-2 focus:ring-ring"
                                        value={modelHeadersJson}
                                        onChange={e => {
                                            setModelHeadersJson(e.target.value);
                                            setModelOptionsError(null);
                                        }}
                                        placeholder='{\n  "X-Custom-Header": "value"\n}'
                                        spellCheck={false}
                                    />
                                    <p className="text-xs text-muted-foreground">{i18n.t('settings.providersUi.perModelHeadersHint')}</p>
                                </div>

                                <div className="space-y-2">
                                    <label className="text-sm font-medium">{i18n.t('settings.providersUi.extraBodyJson')}</label>
                                    <textarea
                                        className="w-full h-24 p-3 text-sm font-mono bg-muted border rounded-md resize-none focus:outline-none focus:ring-2 focus:ring-ring"
                                        value={modelExtraBodyJson}
                                        onChange={e => {
                                            setModelExtraBodyJson(e.target.value);
                                            setModelOptionsError(null);
                                        }}
                                        placeholder='{\n  "chat_template_kwargs": { "enable_thinking": false }\n}'
                                        spellCheck={false}
                                    />
                                    <p className="text-xs text-muted-foreground">
                                        {i18n.t('settings.providersUi.extraBodyExampleBefore')}{' '}
                                        <code>{'{ "chat_template_kwargs": { "enable_thinking": false } }'}</code> {i18n.t('settings.providersUi.or')}{' '}
                                        <code>{'{ "reasoning_effort": "none" }'}</code> {i18n.t('settings.providersUi.extraBodyExampleAfter')}
                                    </p>
                                </div>
                            </>
                        )}
                    </div>
                    <DialogFooter>
                        <Button variant="outline" onClick={() => setEditingModelOptions(null)}>
                            {i18n.t('settings.providersUi.cancel')}
                        </Button>
                        <Button onClick={handleSaveModelOptions}>{i18n.t('settings.providersUi.save')}</Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>
        </div>
    );
}
