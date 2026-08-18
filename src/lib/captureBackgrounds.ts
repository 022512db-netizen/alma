/**
 * Bundled Window Capture backgrounds — five real photographs from the
 * Unsplash dataset plus five generated soft color fields (Raycast-style
 * blurred abstracts). Credits and provenance live in
 * public/capture-backgrounds/SOURCES.md. Kept out of windowCapture.ts so the
 * pure composition/geometry module stays asset-free and unit-testable;
 * anything that renders or composes imports the images from here.
 *
 * Imported (never referenced by absolute /path) so the assets survive
 * file:// packaging — same rule as public/AppIcons (see .eslintrc.cjs).
 */
import seaUrl from '@/../public/capture-backgrounds/sea.jpg';
import canyonUrl from '@/../public/capture-backgrounds/canyon.jpg';
import mistUrl from '@/../public/capture-backgrounds/mist.jpg';
import highlandUrl from '@/../public/capture-backgrounds/highland.jpg';
import oceanUrl from '@/../public/capture-backgrounds/ocean.jpg';
import silverUrl from '@/../public/capture-backgrounds/field-silver.jpg';
import azureUrl from '@/../public/capture-backgrounds/field-azure.jpg';
import indigoUrl from '@/../public/capture-backgrounds/field-indigo.jpg';
import emberUrl from '@/../public/capture-backgrounds/field-ember.jpg';
import graphiteUrl from '@/../public/capture-backgrounds/field-graphite.jpg';
import { CAPTURE_PRESET_IDS } from '@/lib/windowCapture';

type PresetId = (typeof CAPTURE_PRESET_IDS)[number];

const PRESET_URLS: Record<PresetId, string> = {
    sea: seaUrl,
    canyon: canyonUrl,
    mist: mistUrl,
    highland: highlandUrl,
    ocean: oceanUrl,
    silver: silverUrl,
    azure: azureUrl,
    indigo: indigoUrl,
    ember: emberUrl,
    graphite: graphiteUrl,
};

const PHOTO_IDS: readonly PresetId[] = ['sea', 'canyon', 'mist', 'highland', 'ocean'];
const COLOR_FIELD_IDS: readonly PresetId[] = ['silver', 'azure', 'indigo', 'ember', 'graphite'];

/** Real photographs — the dialog's first swatch row. */
export const CAPTURE_PHOTO_BACKGROUNDS: ReadonlyArray<{ id: string; url: string }> = PHOTO_IDS.map(id => ({ id, url: PRESET_URLS[id] }));

/** Soft color fields — the "preset colors" row. */
export const CAPTURE_COLOR_BACKGROUNDS: ReadonlyArray<{ id: string; url: string }> = COLOR_FIELD_IDS.map(id => ({ id, url: PRESET_URLS[id] }));

const presetImageCache = new Map<string, Promise<HTMLImageElement>>();

export function loadPresetBackgroundImage(id: string): Promise<HTMLImageElement | null> {
    const url = PRESET_URLS[id as PresetId];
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
