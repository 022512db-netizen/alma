import { memo, useEffect, useMemo, useState } from 'react';
import { cn } from '@/lib/utils';
import { dataUrlToBlobUrlAsync, releaseBlobUrl } from '@/lib/imageBlobUrl';

// Natural size per image so a re-mount (virtual list scrolling back) can
// reserve the right box before the bitmap is back — no height pop-in.
const naturalSizeCache = new Map<string, { width: number; height: number }>();
const sizeKey = (base64: string) => `${base64.length}_${base64.slice(0, 64)}_${base64.slice(-64)}`;

interface ToolResultImageProps {
    base64: string;
    mime: string;
    alt: string;
    className?: string;
    /** Receives the full data URL (built lazily — only on click). */
    onClick?: (dataUrl: string) => void;
}

/**
 * Inline image for tool results (Read on an image, Screenshot, MCP image
 * content). Never hands the raw multi-MB `data:` URL to <img>: that made
 * Chromium base64-decode on the main thread at mount, which on screenshot-heavy
 * threads was a 100–200 ms stall for every card the virtual list mounted while
 * scrolling. The base64 is turned into a cached blob URL off the main thread
 * (see imageBlobUrl.ts) and the bitmap decodes asynchronously.
 */
export const ToolResultImage = memo(function ToolResultImage({ base64, mime, alt, className, onClick }: ToolResultImageProps) {
    const [blobUrl, setBlobUrl] = useState<string | null>(null);
    const key = useMemo(() => sizeKey(base64), [base64]);
    const [size, setSize] = useState(() => naturalSizeCache.get(key) ?? null);

    useEffect(() => {
        let cancelled = false;
        let acquired = false;
        const dataUrl = `data:${mime};base64,${base64}`;
        setBlobUrl(null);
        dataUrlToBlobUrlAsync(dataUrl).then(url => {
            if (!url) return;
            if (cancelled) {
                releaseBlobUrl(dataUrl);
                return;
            }
            acquired = true;
            setBlobUrl(url);
        });
        return () => {
            cancelled = true;
            if (acquired) releaseBlobUrl(dataUrl);
        };
    }, [base64, mime]);

    const reserved = size ? { aspectRatio: `${size.width} / ${size.height}` } : undefined;

    if (!blobUrl) {
        // Same box the image will occupy when its size is known; otherwise a
        // modest placeholder so the row has a stable height while decoding.
        return <div className={cn('animate-pulse rounded-lg bg-muted', className)} style={reserved ?? { width: 256, height: 192 }} />;
    }

    return (
        <img
            src={blobUrl}
            alt={alt}
            className={className}
            style={reserved}
            decoding="async"
            onLoad={e => {
                const img = e.currentTarget;
                if (img.naturalWidth && img.naturalHeight && !naturalSizeCache.has(key)) {
                    const next = { width: img.naturalWidth, height: img.naturalHeight };
                    naturalSizeCache.set(key, next);
                    setSize(next);
                }
            }}
            onClick={onClick ? () => onClick(`data:${mime};base64,${base64}`) : undefined}
        />
    );
});
