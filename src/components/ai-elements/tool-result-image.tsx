import { memo, useEffect, useMemo, useState } from 'react';
import { cn } from '@/lib/utils';
import { dataUrlToBlobUrlAsync, releaseBlobUrl } from '@/lib/imageBlobUrl';
import { readImageDimensionsFromBase64, recallImageDimensions, rememberImageDimensions, reservedImageBox } from '@/lib/imageDimensions';

interface ToolResultImageProps {
    base64: string;
    mime: string;
    alt: string;
    className?: string;
    /** CSS length the image must not exceed in height (mirrors the old `max-h-*` utility). */
    maxHeight?: string;
    /** Receives the full data URL (built lazily — only on click). */
    onClick?: (dataUrl: string) => void;
}

const sizeKey = (base64: string) => `${base64.length}_${base64.slice(0, 64)}_${base64.slice(-64)}`;

/**
 * Inline image for tool results (Read on an image, Screenshot, MCP image
 * content).
 *
 * 1. Never hands the raw multi-MB `data:` URL to <img>: that made Chromium
 *    base64-decode on the main thread at mount (a 100–200 ms stall per card the
 *    virtual list mounted). The base64 becomes a cached blob URL off the main
 *    thread (imageBlobUrl.ts) and the bitmap decodes asynchronously.
 * 2. The box is reserved at its FINAL size before the first paint: the natural
 *    size is sniffed from the image header synchronously, so the row never
 *    grows when the bitmap arrives — no content gets pushed out from under the
 *    reader. (Formats we can't sniff fall back to a fixed placeholder.)
 */
export const ToolResultImage = memo(function ToolResultImage({ base64, mime, alt, className, maxHeight = '60vh', onClick }: ToolResultImageProps) {
    const [blobUrl, setBlobUrl] = useState<string | null>(null);
    const key = useMemo(() => sizeKey(base64), [base64]);
    const dims = useMemo(() => readImageDimensionsFromBase64(base64) ?? recallImageDimensions(key), [base64, key]);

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

    const handleClick = onClick ? () => onClick(`data:${mime};base64,${base64}`) : undefined;

    if (!dims) {
        // Unknown size: fixed placeholder, then the image (only path that can still shift).
        if (!blobUrl) return <div className={cn('rounded-lg bg-muted', className)} style={{ width: 256, height: 192 }} />;
        return (
            <img
                src={blobUrl}
                alt={alt}
                className={className}
                style={{ maxHeight }}
                decoding="async"
                onLoad={e => rememberImageDimensions(key, { width: e.currentTarget.naturalWidth, height: e.currentTarget.naturalHeight })}
                onClick={handleClick}
            />
        );
    }

    // Wrapper owns the exact final box; the <img> just fills it.
    return (
        <span className={cn('block overflow-hidden bg-muted/40', className)} style={reservedImageBox(dims, maxHeight)} onClick={handleClick}>
            {blobUrl && <img src={blobUrl} alt={alt} className="block h-full w-full object-contain" decoding="async" />}
        </span>
    );
});
