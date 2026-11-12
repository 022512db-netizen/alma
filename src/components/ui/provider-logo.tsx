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

    // Magpie's own gateway (the Magpie preset), not a custom provider borrowing a brand: no "*".
    if (providerType === 'custom' && icon === 'magpie') {
        return (
            <svg viewBox="0 0 44 44" fill="currentColor" className={iconClassName}>
                <path fillRule="evenodd" d={MAGPIE_PATH} />
            </svg>
        );
    }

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

// Magpie's mark (magpie build/icon/magpie-small.svg); also provMagpiePath in desktop-native.
const MAGPIE_PATH =
    'M1.5 5.5C1.3 5.7 1.2 6.5 1.2 6.9C1.2 6.9 1.2 7 1.2 7.1C1.1 7.4 1.3 8 1.4 8.3C1.4 8.4 1.5 8.5 1.5 8.7C1.5 8.9 1.7 9 1.8 9.3C2.2 9.9 2.2 10 2.3 10.1C2.4 10.2 2.5 10.3 2.6 10.5C2.8 10.8 3 11.1 3.2 11.3C3.3 11.3 3.4 11.6 3.6 11.8C3.8 12 4.1 12.4 4.2 12.5C4.7 13 5.2 13.7 5.4 13.9C6 14.5 6.5 15.1 6.7 15.3C6.7 15.4 6.9 15.5 6.9 15.7C7.3 15.9 7.7 16.5 7.9 16.8C7.9 16.8 8 16.9 8 16.9C8.1 16.9 8.2 17.2 8.2 17.3C8.2 17.3 8.1 17.2 8.1 17.1C7.9 16.9 7.9 16.9 7.6 16.6C7.5 16.5 7.4 16.5 7.4 16.3C7.2 16.2 6.7 15.7 6.3 15.2C6.1 15.1 6 14.9 6 14.9C5.9 14.8 5.7 14.7 5.7 14.6C5.6 14.5 5.4 14.3 5.3 14.2C5.1 14.1 4.9 13.8 4.7 13.5C4.5 13.3 4.2 13.1 4.1 12.9C4.1 12.9 3.8 12.7 3.8 12.5C3.5 12.3 3 11.8 2.8 11.4C1.8 10.5 0.9 9.6 0.7 9.6C0.6 9.7 0.6 9.8 0.5 10C0.5 10.1 0.6 10.2 0.5 10.3C0.5 10.4 0.6 10.5 0.6 10.6C0.5 10.7 0.5 10.9 0.6 11C0.5 11.1 0.6 11.4 0.6 11.5C0.9 12.9 1.3 13.8 2.8 14.9C2.9 15.1 3.3 15.3 3.4 15.4C3.4 15.5 3.6 15.6 3.7 15.7C4.2 16 6.4 17.8 7 18.4C7.4 18.8 7.4 18.8 7.5 18.9C7.6 19 7.7 19 7.7 19.1C7.7 19.2 7.8 19.2 7.9 19.2C7.9 19.3 8.1 19.4 8.1 19.5C8.2 19.6 8.2 19.7 8.3 19.7C8.3 19.7 8.3 19.7 8.2 19.7C8.2 19.6 8.1 19.6 8 19.6C7.9 19.5 7.9 19.4 7.8 19.4C7.7 19.3 7.6 19.2 7.6 19.2C7.6 19.1 7.5 19 7.3 18.9C7.2 18.9 6.9 18.6 6.7 18.4C6.1 17.8 4.5 16.6 3.5 16C3.4 15.8 3 15.6 2.9 15.5C2.6 15.3 1.5 14.6 0.9 14.3C0.7 14.1 0.6 14.1 0.6 14.2C0.5 14.5 0.8 15.9 0.9 16.1C0.9 16.2 1 16.2 0.9 16.3C1.2 16.8 1.9 17.6 2.7 18.3C2.8 18.5 4 19.2 4.7 19.5C6.2 20.5 6.6 20.7 7.4 21.5C8.2 22.2 8.7 22.7 9.3 23.6C9.5 24.1 9.9 24.4 10.3 25.3C10.4 25.5 10.5 25.8 10.5 25.8C10.7 25.8 10.8 25.7 11 25.4C11.6 25 11.9 24.6 12.3 24.3C12.8 24 13 23.8 13 23.7C13.1 23.7 13.1 23.8 13 24C12 24.8 11 26 10.2 26.9C10.1 27.1 9.9 27.5 9.7 27.7C9.5 27.8 9.4 28 9.4 28C9.4 28 9.3 28.3 9.1 28.5C8.6 29.2 7.7 30.8 7.7 30.9C7.7 31 7.8 31 8.3 30.8C9 30.4 9.5 30.2 10.4 30C11.7 29.6 12.5 29.6 11.6 30C10.5 30.2 9.7 30.6 9.2 31.2C8.8 31.7 8.8 31.7 9.3 31.7C10.1 31.8 10.9 31.9 11.6 32.2C12.8 32.7 13.5 33.1 15.5 34.8C16.4 35.5 17.3 36.2 17.8 36.4C17.9 36.5 18.1 36.7 18.2 36.8C19.1 37.3 21.2 38.1 22.3 38.3C22.4 38.3 22.7 38.3 22.8 38.3C22.8 38.5 23 38.5 23 38.5C23.1 38.5 23.2 38.5 23.3 38.5C23.6 38.6 25.9 38.6 26.1 38.5C26.2 38.5 26.3 38.5 26.4 38.5C26.5 38.5 26.6 38.5 26.7 38.3C26.7 38.3 27 38.3 27.1 38.3C28.3 38.1 30.2 37.3 31.4 36.7C31.5 36.7 31.7 36.4 31.8 36.4C32.2 36.2 33.2 35.4 33.4 35.2C34.2 34.5 35.5 33 35.8 32.6C35.8 32.5 36 32.2 36.1 32C36.4 31.8 36.6 31.4 36.6 31.2C36.7 31.1 36.8 30.9 36.9 30.8C37.2 30.4 37.5 29.6 37.7 29.2C37.7 29.1 37.8 28.7 37.9 28.7C38.1 28.5 38.4 27.1 38.5 26.8C39 25.2 39.1 23.7 39 22.4C39 22.2 38.9 21.9 38.9 21.8C38.9 21.7 38.9 21.6 38.9 21.4C38.6 20.5 38.5 19.9 38.2 19C37.9 18.5 37.5 17.5 37.3 17.2C37 16.8 36.8 15.8 36.8 15.2C36.8 13.8 37.7 12.7 39.6 12.2C40.1 12.1 41.3 11.8 42.1 11.7C43.5 11.5 43.5 11.5 43.4 11.3C42.9 10.7 40.9 9.9 39.2 9.7C37.9 9.5 38.1 9.5 37.6 9C37 8.6 36.4 8 36 7.9C36 7.8 35.8 7.8 35.7 7.7C35.1 7.3 34.2 7 33.1 6.9C32.6 6.7 31.6 6.9 31 7C29.6 7.3 28.3 8 27.3 9.2C26.7 9.8 26.2 10.8 25.7 11.7C25.5 12.1 24.8 13.4 24.7 13.7C24.6 13.9 24.5 14.1 24.1 14.7C23.5 15.7 22.1 16.9 20.6 17.8C20.5 18 20.3 18.2 20.1 18.3C19.7 18.5 19.4 18.8 19.1 19C18.9 19.1 18.7 19.3 18.5 19.4C18 19.8 17.2 20.3 17 20.5C16.9 20.5 16.8 20.6 16.7 20.7C16.3 20.8 16.1 20.9 16 20.9C15.5 20.8 14.9 20.5 14.2 20.2C13.7 19.8 12.7 18.9 12.4 18.6C12.3 18.5 12.2 18.4 12.1 18.2C11.9 18 11.2 17.1 11 16.6C10.9 16.5 10.8 16.4 10.7 16.3C10.7 16.2 10.6 16.1 10.6 15.9C10.5 15.9 10.4 15.7 10.4 15.6C10.3 15.5 10.2 15.2 10.1 15C10 14.8 9.8 14.4 9.7 14.2C9.6 14 9.5 13.7 9.4 13.6C9.4 13.4 9.3 13.2 9.2 13C9.2 12.8 9 12.6 9 12.5C8.9 12.3 8.7 12.1 8.7 12C8.7 12 8.5 11.7 8.5 11.7C8.3 11.2 8.2 10.9 7.5 10C6.4 8.3 4.2 6.4 2.7 5.8C2 5.5 1.6 5.4 1.5 5.5ZM28.4 16.7C29.2 16.9 29.7 17.2 29.9 17.7C30.1 18.2 30 18.9 29.6 19.4C29.2 19.9 28.2 20.9 27.6 21.2C26.8 21.7 25.3 22.4 24.2 22.7C23.9 22.8 23.6 22.9 23.5 22.9C22.8 23.2 20.7 23.7 19.6 24C19 24.2 18.4 24.3 18.1 24.4C17.9 24.4 16.1 24.9 15.3 25.1C14.6 25.2 14.7 25.1 15.7 23.6C16.4 22.7 18.5 20.6 19.4 19.9C20.8 18.8 21.4 18.4 23.2 17.6C23.8 17.4 25.6 16.8 25.9 16.8C25.9 16.8 26.3 16.8 26.6 16.7C26.8 16.7 28.2 16.7 28.4 16.7ZM30.4 20.2C30.5 20.3 30.6 20.6 30.6 20.7C31.7 23.1 33.4 24.6 35.6 25.3C36.1 25.5 36.7 25.7 37.2 25.8C37.7 25.8 37.8 25.9 37.8 26.1C37.7 26.2 37.7 26.3 37.7 26.5C37.7 26.6 37.7 26.8 37.6 27C37.4 28.5 36.8 29.9 36.1 31C36.1 31.2 35.9 31.4 35.9 31.6C35.7 31.9 35.2 32.6 34.7 33.3C32.6 35.6 29.7 37.3 26.6 37.8C26.5 37.8 26.3 37.9 26.2 37.9C25.8 37.9 23.7 37.9 23.3 37.9C23.2 37.9 23 37.8 22.9 37.8C21.1 37.6 19.3 36.8 18 35.7C17.7 35.4 17 34.7 16.8 34.5C16.3 33.8 16.1 33 16.3 32.5C16.5 31.8 16.8 31.6 17.9 31.1C19.1 30.5 19.4 30.4 20.2 30C21.4 29.4 23.2 28.4 23.9 27.9C23.9 27.8 24.2 27.7 24.5 27.6C26.3 26.3 28 24.6 28.9 22.9C29.5 22.2 29.7 21.6 29.9 20.7C30.1 20 30.2 19.9 30.4 20.2Z';
