import { memo, useEffect, useMemo, useRef, useState } from 'react';
import { cn } from '@/lib/utils';
import { dataUrlToBlobUrlAsync, releaseBlobUrl } from '@/lib/imageBlobUrl';
import { readImageDimensionsFromBase64, recallImageDimensions, rememberImageDimensions, reservedImageBox } from '@/lib/imageDimensions';

interface ToolResultImageProps {
    base64?: string;
    url?: string;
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
export const ToolResultImage = memo(function ToolResultImage({ base64, url, mime, alt, className, maxHeight = '60vh', onClick }: ToolResultImageProps) {
    const [blobUrl, setBlobUrl] = useState<string | null>(null);
    const [isNearViewport, setIsNearViewport] = useState(false);
    const [learnedDims, setLearnedDims] = useState<{ width: number; height: number } | null>(null);
    const containerRef = useRef<HTMLSpanElement>(null);
    const key = useMemo(() => (base64 ? sizeKey(base64) : url || ''), [base64, url]);
    const cachedDims = useMemo(
        () => (base64 ? (readImageDimensionsFromBase64(base64) ?? recallImageDimensions(key)) : recallImageDimensions(key)),
        [base64, key]
    );
    const dims = cachedDims ?? learnedDims;

    useEffect(() => {
        setLearnedDims(null);
        const node = containerRef.current;
        if (!node || typeof IntersectionObserver === 'undefined') {
            setIsNearViewport(true);
            return;
        }
        setIsNearViewport(false);
        const observer = new IntersectionObserver(entries => setIsNearViewport(entries[0]?.isIntersecting ?? false), {
            // Preload roughly one screen above/below. A single tool message can
            // contain dozens of full-resolution screenshots, so mounting them
            // all at once retained ~1GB of decoded bitmaps in field data.
            rootMargin: '800px 0px',
        });
        observer.observe(node);
        return () => observer.disconnect();
    }, [key]);

    useEffect(() => {
        if (!isNearViewport) {
            setBlobUrl(null);
            return;
        }
        if (!base64) {
            setBlobUrl(url || null);
            return;
        }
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
    }, [base64, isNearViewport, mime, url]);

    const handleClick = onClick && blobUrl ? () => onClick(url || `data:${mime};base64,${base64}`) : undefined;

    if (!dims) {
        // Unknown size: fixed placeholder, then the image (only path that can still shift).
        return (
            <span ref={containerRef} className={cn('block overflow-hidden rounded-lg bg-muted', className)} style={{ width: 256, height: 192, maxHeight }}>
                {blobUrl && (
                    <img
                        src={blobUrl}
                        alt={alt}
                        className="block h-full w-full object-contain"
                        decoding="async"
                        onLoad={e => {
                            const nextDims = { width: e.currentTarget.naturalWidth, height: e.currentTarget.naturalHeight };
                            rememberImageDimensions(key, nextDims);
                            setLearnedDims(nextDims);
                        }}
                        onClick={handleClick}
                    />
                )}
            </span>
        );
    }

    // Wrapper owns the exact final box; the <img> just fills it.
    return (
        <span ref={containerRef} className={cn('block overflow-hidden bg-muted/40', className)} style={reservedImageBox(dims, maxHeight)} onClick={handleClick}>
            {blobUrl && <img src={blobUrl} alt={alt} className="block h-full w-full object-contain" decoding="async" />}
        </span>
    );
});
