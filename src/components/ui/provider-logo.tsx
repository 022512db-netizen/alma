import { cn } from '@/lib/utils';
import type { ProviderConfig } from '@/services';

type ProviderType = ProviderConfig['type'];

// Get provider logo URL from models.dev
const getProviderLogoUrl = (providerType: ProviderType): string => {
    const logoMap: Record<ProviderType, string> = {
        openai: 'openai',
        anthropic: 'anthropic',
        google: 'google',
        openrouter: 'openrouter',
        deepseek: 'deepseek',
        copilot: 'github',
        custom: 'custom',
    };
    const logoName = logoMap[providerType];
    return `https://models.dev/logos/${logoName}.svg`;
};

// Preload all provider logos on module load
const PROVIDER_TYPES: ProviderType[] = ['openai', 'anthropic', 'google', 'openrouter', 'deepseek', 'copilot', 'custom'];
if (typeof window !== 'undefined') {
    PROVIDER_TYPES.forEach(type => {
        const link = document.createElement('link');
        link.rel = 'preload';
        link.as = 'image';
        link.href = getProviderLogoUrl(type);
        document.head.appendChild(link);
    });
}

interface ProviderLogoProps {
    providerType?: ProviderType;
    className?: string;
}

export function ProviderLogo({ providerType, className }: ProviderLogoProps) {
    if (!providerType) return null;
    const logoUrl = getProviderLogoUrl(providerType);
    return <img src={logoUrl} alt="" className={cn('size-4 shrink-0 opacity-35 dark:invert dark:opacity-40', className)} loading="eager" />;
}

export { type ProviderType };
