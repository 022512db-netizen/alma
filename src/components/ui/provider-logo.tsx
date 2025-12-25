import { cn } from '@/lib/utils';
import { Blocks, Terminal } from 'lucide-react';
import OpenAIMono from '@lobehub/icons/es/OpenAI/components/Mono';
import AnthropicMono from '@lobehub/icons/es/Anthropic/components/Mono';
import ClaudeMono from '@lobehub/icons/es/Claude/components/Mono';
import GeminiMono from '@lobehub/icons/es/Gemini/components/Mono';
import AiHubMixMono from '@lobehub/icons/es/AiHubMix/components/Mono';
import OpenRouterMono from '@lobehub/icons/es/OpenRouter/components/Mono';
import DeepSeekMono from '@lobehub/icons/es/DeepSeek/components/Mono';
import GithubCopilotMono from '@lobehub/icons/es/GithubCopilot/components/Mono';
import AzureAIMono from '@lobehub/icons/es/AzureAI/components/Mono';
import MoonshotMono from '@lobehub/icons/es/Moonshot/components/Mono';
import type { ProviderConfig } from '@/services';

type ProviderType = ProviderConfig['type'];

interface ProviderLogoProps {
    providerType?: ProviderType;
    className?: string;
}

export function ProviderLogo({ providerType, className }: ProviderLogoProps) {
    if (!providerType) return null;

    const iconClassName = cn('size-4 shrink-0 text-foreground/40', className);

    switch (providerType) {
        case 'openai':
            return <OpenAIMono className={iconClassName} />;
        case 'anthropic':
            return <AnthropicMono className={iconClassName} />;
        case 'google':
            return <GeminiMono className={iconClassName} />;
        case 'aihubmix':
            return <AiHubMixMono className={iconClassName} />;
        case 'openrouter':
            return <OpenRouterMono className={iconClassName} />;
        case 'deepseek':
            return <DeepSeekMono className={iconClassName} />;
        case 'copilot':
            return <GithubCopilotMono className={iconClassName} />;
        case 'azure':
            return <AzureAIMono className={iconClassName} />;
        case 'moonshot':
            return <MoonshotMono className={iconClassName} />;
        case 'acp':
            return <Terminal className={iconClassName} />;
        case 'claude-subscription':
            return <ClaudeMono className={iconClassName} />;
        case 'custom':
        default:
            return <Blocks className={iconClassName} />;
    }
}

export { type ProviderType };
