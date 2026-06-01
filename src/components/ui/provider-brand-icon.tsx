import { useEffect, useState, type ReactNode } from 'react';
import { getCachedProviderIconData, loadProviderIconData } from '@/components/ui/provider-icon-loader';
import type { ProviderIconSvg } from '@/components/ui/provider-icon-data';

interface ProviderBrandIconProps {
    iconId: string;
    className?: string;
    /** Rendered while the data loads or when the id is unknown. */
    fallback?: ReactNode;
}

// Renders a brand icon (by @lobehub id) from pre-extracted static SVG markup.
export function ProviderBrandIcon({ iconId, className, fallback = null }: ProviderBrandIconProps) {
    const [svg, setSvg] = useState<ProviderIconSvg | null>(() => getCachedProviderIconData()?.data[iconId] ?? null);

    useEffect(() => {
        let active = true;
        loadProviderIconData()
            .then(d => {
                if (active) setSvg(d.data[iconId] ?? null);
            })
            .catch(() => {
                if (active) setSvg(null);
            });
        return () => {
            active = false;
        };
    }, [iconId]);

    if (!svg) return <>{fallback}</>;
    return <svg viewBox={svg.vb} className={className} fill="currentColor" dangerouslySetInnerHTML={{ __html: svg.body }} />;
}
