/**
 * Bundled Window Capture backgrounds — real photographs from the Unsplash
 * dataset (photographer credits in public/capture-backgrounds/SOURCES.md).
 * Kept out of windowCapture.ts so the pure composition/geometry module stays
 * asset-free and unit-testable; anything that renders or composes imports
 * the images from here.
 *
 * Imported (never referenced by absolute /path) so the assets survive
 * file:// packaging — same rule as public/AppIcons (see .eslintrc.cjs).
 */
import seaUrl from '@/../public/capture-backgrounds/sea.jpg';
import canyonUrl from '@/../public/capture-backgrounds/canyon.jpg';
import mistUrl from '@/../public/capture-backgrounds/mist.jpg';
import highlandUrl from '@/../public/capture-backgrounds/highland.jpg';
import oceanUrl from '@/../public/capture-backgrounds/ocean.jpg';
import { CAPTURE_PRESET_IDS } from '@/lib/windowCapture';

const PRESET_URLS: Record<(typeof CAPTURE_PRESET_IDS)[number], string> = {
    sea: seaUrl,
    canyon: canyonUrl,
    mist: mistUrl,
    highland: highlandUrl,
    ocean: oceanUrl,
};

export const CAPTURE_PRESET_BACKGROUNDS: ReadonlyArray<{ id: string; url: string }> = CAPTURE_PRESET_IDS.map(id => ({ id, url: PRESET_URLS[id] }));

const presetImageCache = new Map<string, Promise<HTMLImageElement>>();

export function loadPresetBackgroundImage(id: string): Promise<HTMLImageElement | null> {
    const url = PRESET_URLS[id as (typeof CAPTURE_PRESET_IDS)[number]];
    if (!url) return Promise.resolve(null);
    let pending = presetImageCache.get(id);
    if (!pending) {
        pending = new Promise<HTMLImageElement>((resolve, reject) => {
            const image = new Image();
            image.onload = () => resolve(image);
            image.onerror = () => reject(new Error(`Failed to load capture background '${id}'`));
            image.src = url;
        });
        presetImageCache.set(id, pending);
    }
    return pending.catch(() => {
        // Drop the failed promise so a later attempt can retry.
        presetImageCache.delete(id);
        return null;
    });
}
