import type { ProviderIconMeta, ProviderIconSvg } from '@/components/ui/provider-icon-data';

export interface ProviderIconData {
    data: Record<string, ProviderIconSvg>;
    list: ProviderIconMeta[];
}

// Process-wide cache so the icon data module (plain SVG strings) is fetched once.
let cache: ProviderIconData | null = null;
let pending: Promise<ProviderIconData> | null = null;

export function loadProviderIconData(): Promise<ProviderIconData> {
    if (cache) return Promise.resolve(cache);
    if (!pending) {
        pending = import('@/components/ui/provider-icon-data').then(m => {
            cache = { data: m.PROVIDER_ICON_DATA, list: m.PROVIDER_ICON_LIST };
            return cache;
        });
    }
    return pending;
}

export function getCachedProviderIconData(): ProviderIconData | null {
    return cache;
}
