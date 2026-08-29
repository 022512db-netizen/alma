/**
 * data-URL → blob-URL conversion with a small LRU.
 *
 * Handing a multi-megabyte `data:` URL straight to an <img> makes Chromium
 * decode the base64 synchronously on the main thread when the element mounts
 * — on a tool-heavy thread whose Read/Screenshot results carry 1–2 MB
 * screenshots, every such card the virtual list mounted while scrolling was a
 * 100–200 ms stall. `fetch(dataUrl)` decodes off the main thread; the blob URL
 * is then a cheap reference the image pipeline can decode asynchronously.
 *
 * Virtuoso mounts/unmounts message cards as the user scrolls, so a plain
 * refcount scheme would revoke blob URLs the moment a card scrolled off-screen
 * and force a re-decode on the way back. Recently used blob URLs stay alive
 * after unmount and are only revoked once the cache exceeds
 * BLOB_URL_LRU_CAPACITY; refcounts still guarantee a rendered URL is never
 * revoked.
 */
const BLOB_URL_LRU_CAPACITY = 16;
const blobUrlCache = new Map<string, string>(); // insertion order = LRU order
const blobUrlRefCounts = new Map<string, number>();
const blobUrlConversions = new Map<string, Promise<string | null>>();

function getDataUrlCacheKey(dataUrl: string): string {
    // Include length plus head and tail slices so different images with
    // coincidentally-matching headers and lengths (e.g. several JPEGs from the
    // same upload pipeline) don't collide and swap content.
    const len = dataUrl.length;
    const head = dataUrl.slice(0, 96);
    const tail = len > 192 ? dataUrl.slice(len - 96) : '';
    return `${len}_${head}_${tail}`;
}

function touchLru(cacheKey: string, blobUrl: string): void {
    // Re-insert to move to the end (most-recently-used) of the Map's iteration order.
    blobUrlCache.delete(cacheKey);
    blobUrlCache.set(cacheKey, blobUrl);
}

function evictLruIfNeeded(): void {
    if (blobUrlCache.size <= BLOB_URL_LRU_CAPACITY) return;
    for (const [key, url] of blobUrlCache) {
        if ((blobUrlRefCounts.get(key) || 0) > 0) continue; // skip mounted ones
        URL.revokeObjectURL(url);
        blobUrlCache.delete(key);
        blobUrlRefCounts.delete(key);
        if (blobUrlCache.size <= BLOB_URL_LRU_CAPACITY) return;
    }
}

function acquireBlobUrlFromCache(cacheKey: string): string | null {
    const cached = blobUrlCache.get(cacheKey);
    if (!cached) return null;
    blobUrlRefCounts.set(cacheKey, (blobUrlRefCounts.get(cacheKey) || 0) + 1);
    touchLru(cacheKey, cached);
    return cached;
}

export async function dataUrlToBlobUrlAsync(dataUrl: string): Promise<string | null> {
    const cacheKey = getDataUrlCacheKey(dataUrl);
    const cached = acquireBlobUrlFromCache(cacheKey);
    if (cached) return cached;

    let conversion = blobUrlConversions.get(cacheKey);
    if (!conversion) {
        conversion = (async () => {
            try {
                // Use fetch() - more efficient than manual atob() + loop
                const response = await fetch(dataUrl);
                const blob = await response.blob();
                const blobUrl = URL.createObjectURL(blob);
                blobUrlCache.set(cacheKey, blobUrl);
                blobUrlRefCounts.set(cacheKey, 0);
                return blobUrl;
            } catch {
                return null;
            } finally {
                blobUrlConversions.delete(cacheKey);
            }
        })();
        blobUrlConversions.set(cacheKey, conversion);
    }

    const blobUrl = await conversion;
    if (!blobUrl) return null;
    const acquired = acquireBlobUrlFromCache(cacheKey);
    evictLruIfNeeded();
    return acquired;
}

export function releaseBlobUrl(dataUrl: string): void {
    const cacheKey = getDataUrlCacheKey(dataUrl);
    const refCount = blobUrlRefCounts.get(cacheKey) || 0;
    if (refCount > 1) {
        blobUrlRefCounts.set(cacheKey, refCount - 1);
        return;
    }
    // refCount <= 1: drop to zero but keep the blob URL in the LRU so a
    // re-mount during scrolling can pick it back up without re-decoding.
    blobUrlRefCounts.set(cacheKey, 0);
    evictLruIfNeeded();
}
