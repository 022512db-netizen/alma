import { cn } from '@/lib/utils';
import { Blocks, Plug, Terminal } from 'lucide-react';
import { ProviderBrandIcon } from '@/components/ui/provider-brand-icon';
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
import VolcengineMono from '@lobehub/icons/es/Volcengine/components/Mono';
import OllamaMono from '@lobehub/icons/es/Ollama/components/Mono';
import type { ProviderConfig } from '@/services';

// Kimi Coding Plan custom icon (based on opencode's kimi-for-coding icon)
function KimiCodingPlanIcon({ className }: { className?: string }) {
    return (
        <svg className={className} fill="currentColor" viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg">
            <path d="M3.51531 15.81L10.908 17.7878C10.8981 18.3134 10.9136 18.8392 10.9545 19.3633L15.5704 20.5979C14.2013 21.163 12.7171 21.3928 11.2413 21.2683L11.1018 21.2559L11.0677 21.2528L11.0026 21.2458L10.9297 21.238C10.8891 21.2332 10.8486 21.228 10.808 21.2225L10.7251 21.2117L10.6399 21.1993C10.557 21.1872 10.4743 21.1741 10.3919 21.1598L10.3012 21.1435L10.2183 21.128L10.0919 21.1016L9.96019 21.0737L9.81216 21.0389L9.69126 21.0086L9.54789 20.9707L9.39986 20.9296L9.28671 20.8947L9.13326 20.8467L9.02631 20.8118L8.87131 20.7575L8.74034 20.7095L8.63417 20.6692L8.49854 20.6149L8.36369 20.5591L8.26604 20.5165C8.25543 20.5119 8.24484 20.5073 8.23427 20.5026L8.10329 20.4429L7.98859 20.3886L7.87544 20.3344L7.73672 20.2639L7.61659 20.2003L7.49182 20.1321L7.37247 20.0647L7.27714 20.0097L7.14152 19.9275L7.03612 19.8616L6.92762 19.7927L6.8323 19.7291C6.81831 19.7199 6.80436 19.7106 6.79045 19.7012L6.69125 19.633L6.58817 19.5602L6.47735 19.4796L6.37505 19.4028L6.2495 19.3052L6.16502 19.2378L6.0387 19.1347L5.93407 19.0456L5.85192 18.9735L5.74497 18.8789L5.645 18.786L5.53572 18.6821C5.51002 18.6572 5.48444 18.6321 5.459 18.6069L5.35128 18.4984L5.27378 18.4178C5.2295 18.3724 5.18609 18.3262 5.14358 18.2791L5.08158 18.2109L4.9785 18.0947L4.90488 18.0086L4.82428 17.9125C4.81728 17.904 4.8103 17.8955 4.80335 17.887L4.71733 17.7808L4.6468 17.6909L4.6313 17.6715C4.18786 17.0967 3.81331 16.4719 3.51531 15.81ZM2.72481 11.3196L11.5234 13.6733C11.3761 14.1864 11.2547 14.7065 11.1599 15.2318L19.543 17.4747C19.1266 18.0449 18.6469 18.5662 18.1132 19.0285L3.20918 15.0404L3.19678 15.0047L3.16966 14.9241C3.15647 14.8847 3.14356 14.8452 3.13091 14.8056L3.12548 14.7877C3.06583 14.5981 3.01233 14.4066 2.96506 14.2135L2.94181 14.1158L2.91158 13.9786L2.88368 13.8461L2.85656 13.7082C2.83641 13.5989 2.81781 13.4888 2.80153 13.378L2.78836 13.2866L2.76976 13.1432C2.76457 13.1016 2.75966 13.06 2.75503 13.0184L2.75116 12.982C2.69326 12.4297 2.68444 11.8734 2.72481 11.3196ZM3.95938 7.32839L13.2191 9.80528C12.9339 10.2742 12.6727 10.7593 12.4363 11.2584L21.1899 13.6004C21.0799 14.2359 20.9047 14.8497 20.6722 15.4333L11.721 13.0386L2.79611 10.6516L2.80773 10.5741L2.82168 10.4842L2.84726 10.3408C2.86741 10.2261 2.89066 10.1122 2.91546 9.99825L2.95266 9.83628L2.97126 9.7611C2.98831 9.69135 3.00613 9.6216 3.02551 9.5534L3.06503 9.41003L3.10766 9.26898L3.15106 9.13103L3.17508 9.05741C3.37577 8.45541 3.63808 7.87573 3.95783 7.32761L3.95938 7.32839ZM7.40192 3.9184L16.1478 6.25734C15.6862 6.67623 15.2494 7.12157 14.8396 7.59111L20.9024 9.21318C21.1093 9.87348 21.2449 10.5648 21.3 11.2785L4.33215 6.74016L4.36703 6.68979L4.4546 6.56579L4.53908 6.45109L4.62743 6.33406L4.71423 6.22324L4.80335 6.11241L4.89558 6.00159L4.9878 5.89542L5.08468 5.78537L5.17845 5.68307L5.27998 5.57612L5.3288 5.52419L5.459 5.39244L5.5365 5.31649L5.64112 5.21807C6.17525 4.71752 6.76621 4.28132 7.40192 3.9184ZM12.0132 2.7001H12.0883L12.2054 2.70165L12.2999 2.70475L12.3945 2.70785L12.5192 2.71328L12.668 2.72258L12.8478 2.73653L12.9416 2.74583L13.0416 2.7559L13.1594 2.76985L13.3059 2.78845L13.3888 2.80085L13.5492 2.82565L13.6538 2.84348L13.7623 2.86363L13.8336 2.87758L13.9545 2.90237L14.0444 2.92252L14.125 2.94035L14.2134 2.96127L14.3428 2.99305L14.4296 3.0163L14.5172 3.03955L14.6047 3.06435L14.6977 3.09147L14.8148 3.1279L14.8923 3.1527L14.9512 3.17207L15.0279 3.19765L15.1441 3.23872L15.2658 3.2829L15.3511 3.31467L15.441 3.34955L15.5549 3.39605L15.6332 3.4286L15.713 3.4627L15.8424 3.51927L15.9199 3.55492L16.0354 3.60995L16.1532 3.6673L16.2237 3.70217L16.3438 3.76417L16.4175 3.80292L16.4957 3.84555L16.6042 3.90677L16.6864 3.95327L16.798 4.01915L16.9135 4.08967L17.0576 4.18035L17.1351 4.23072L17.2312 4.29505L17.3273 4.36092L17.3451 4.3741C17.387 4.40277 17.4288 4.43222 17.4699 4.46244L17.5342 4.50894L17.628 4.57947L17.6947 4.62984L17.7892 4.70269L17.8946 4.78794L17.9558 4.83832L18.0217 4.89334C18.5735 5.35834 19.0703 5.88767 19.5012 6.46736L8.29704 3.47045L8.39547 3.42782L8.52489 3.37435C8.61247 3.33947 8.70082 3.3046 8.78916 3.27282L8.93564 3.22012L9.07514 3.17285C9.14256 3.1496 9.21154 3.1279 9.27974 3.10697L9.41691 3.06667L9.56184 3.0256L9.70599 2.98685L9.84626 2.95197L9.98964 2.91942L10.1361 2.88765L10.281 2.85975L10.4291 2.8334L10.5763 2.80938L10.7228 2.78768L10.8724 2.7683L11.0235 2.75125L11.1049 2.7435C11.1769 2.73575 11.249 2.72955 11.3219 2.7249L11.4738 2.71483L11.6311 2.70708L11.7838 2.70243L12.0132 2.69933V2.7001Z" />
        </svg>
    );
}

// Z.AI Coding Plan custom icon (based on opencode's icon)
function ZAICodingPlanIcon({ className }: { className?: string }) {
    return (
        <svg className={className} fill="currentColor" viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg">
            <path d="M12.105 2L9.927 4.953H.653L2.83 2h9.276zM23.254 19.048L21.078 22h-9.242l2.174-2.952h9.244zM24 2L9.264 22H0L14.736 2H24z" />
        </svg>
    );
}

// Official OpenCode square mark from https://opencode.ai/brand.
function OpenCodeIcon({ className }: { className?: string }) {
    return (
        <svg className={className} fill="none" viewBox="0 0 300 300" xmlns="http://www.w3.org/2000/svg">
            <g transform="translate(30)">
                <path d="M180 240H60V120H180V240Z" fill="currentColor" opacity="0.35" />
                <path d="M180 60H60V240H180V60ZM240 300H0V0H240V300Z" fill="currentColor" />
            </g>
        </svg>
    );
}

type ProviderType = ProviderConfig['type'];

interface ProviderLogoProps {
    providerType?: ProviderType;
    className?: string;
    /** For custom providers: an @lobehub/icons brand id chosen by the user. */
    icon?: string | null;
}

export function ProviderLogo({ providerType, className, icon }: ProviderLogoProps) {
    if (!providerType) return null;

    const iconClassName = cn('size-4 shrink-0 text-foreground/40', className);

    // Custom and plugin providers get a user-selectable brand icon plus a "*" marker that
    // distinguishes them from the official provider whose icon they may borrow. They differ
    // only in the fallback glyph shown when no icon is set.
    if (providerType === 'custom' || providerType === 'plugin') {
        const fallback = providerType === 'plugin' ? <Plug className={iconClassName} /> : <Blocks className={iconClassName} />;
        const base = icon ? <ProviderBrandIcon iconId={icon} className={iconClassName} fallback={fallback} /> : fallback;
        return (
            <span className="relative inline-flex shrink-0">
                {base}
                <span aria-hidden className="pointer-events-none absolute -right-1 -top-1.5 select-none text-[11px] font-bold leading-none text-foreground/45">
                    *
                </span>
            </span>
        );
    }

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
        case 'volcengine':
            return <VolcengineMono className={iconClassName} />;
        case 'ollama':
            return <OllamaMono className={iconClassName} />;
        case 'acp':
            return <Terminal className={iconClassName} />;
        case 'claude-subscription':
            return <ClaudeMono className={iconClassName} />;
        case 'zai-coding-plan':
            return <ZAICodingPlanIcon className={iconClassName} />;
        case 'kimi-coding-plan':
            return <KimiCodingPlanIcon className={iconClassName} />;
        case 'opencode-go':
            return <OpenCodeIcon className={iconClassName} />;
        default:
            return <Blocks className={iconClassName} />;
    }
}

export { type ProviderType };
