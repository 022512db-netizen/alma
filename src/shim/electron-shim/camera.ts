// Camera + Photo Library bridge on iOS.
//
// Desktop alma reads file paths via window.getPathForFile or HTML <input>.
// On iOS we expose pickImage() and takePhoto() helpers via window.almaCamera
// so chat composers (or future iOS-specific buttons) can grab images without
// rolling their own <input type="file"> dance.

import { Camera, CameraResultType, CameraSource } from '@capacitor/camera';

export interface PickedImage {
    dataUrl: string;
    format: string;
    width?: number;
    height?: number;
}

export const cameraShim = {
    async pickImage(): Promise<PickedImage | null> {
        try {
            const photo = await Camera.getPhoto({
                source: CameraSource.Photos,
                resultType: CameraResultType.DataUrl,
                quality: 88,
                allowEditing: false,
                presentationStyle: 'popover',
            });
            return resultToPicked(photo);
        } catch (err) {
            return failQuietly(err, 'pickImage');
        }
    },
    async takePhoto(): Promise<PickedImage | null> {
        try {
            const photo = await Camera.getPhoto({
                source: CameraSource.Camera,
                resultType: CameraResultType.DataUrl,
                quality: 88,
                allowEditing: false,
                presentationStyle: 'fullscreen',
            });
            return resultToPicked(photo);
        } catch (err) {
            return failQuietly(err, 'takePhoto');
        }
    },
    async pickMany(maxCount = 8): Promise<PickedImage[]> {
        try {
            const result = await Camera.pickImages({
                quality: 88,
                limit: maxCount,
            });
            const out: PickedImage[] = [];
            for (const photo of result.photos ?? []) {
                if (photo.webPath) {
                    const dataUrl = await fetchAsDataURL(photo.webPath);
                    if (dataUrl) {
                        out.push({ dataUrl, format: photo.format ?? 'jpeg' });
                    }
                }
            }
            return out;
        } catch (err) {
            failQuietly(err, 'pickMany');
            return [];
        }
    },
};

function resultToPicked(photo: { dataUrl?: string | null; format?: string | null }): PickedImage | null {
    if (!photo.dataUrl) return null;
    return { dataUrl: photo.dataUrl, format: photo.format ?? 'jpeg' };
}

function failQuietly(err: unknown, where: string): null {
    const msg = err instanceof Error ? err.message : String(err);
    // User-cancelled picks throw — those are not real errors.
    if (/cancel/i.test(msg)) return null;
    console.warn(`[ios] cameraShim.${where} failed:`, msg);
    return null;
}

async function fetchAsDataURL(url: string): Promise<string | null> {
    try {
        const res = await fetch(url);
        const blob = await res.blob();
        return await new Promise<string>((resolve, reject) => {
            const reader = new FileReader();
            reader.onload = () => resolve(String(reader.result));
            reader.onerror = () => reject(reader.error ?? new Error('FileReader error'));
            reader.readAsDataURL(blob);
        });
    } catch {
        return null;
    }
}
