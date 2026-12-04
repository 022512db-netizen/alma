// systemFile bridge — desktop opens files via shell. On iOS we route external
// URLs through Capacitor Browser (in-app SFSafariViewController). File-system
// operations (openInPreview, showItemInFolder) are not meaningful in the iOS
// sandbox and degrade to no-ops with a console warning.

import { Browser } from '@capacitor/browser';
import { Share } from '@capacitor/share';

export const systemFileShim = {
    async openInPreview(_filePath: string) {
        console.warn('[ios] systemFile.openInPreview is not supported on iOS');
        return false;
    },
    async openExternal(url: string) {
        try {
            await Browser.open({ url });
            return true;
        } catch (err) {
            console.error('[ios] Browser.open failed', err);
            return false;
        }
    },
    async showItemInFolder(_filePath: string) {
        console.warn('[ios] systemFile.showItemInFolder is not supported on iOS');
        return false;
    },
    async share(payload: { title?: string; text?: string; url?: string; dialogTitle?: string }): Promise<boolean> {
        try {
            await Share.share(payload);
            return true;
        } catch (err) {
            console.error('[ios] Share.share failed', err);
            return false;
        }
    },
    async readAsDataUrl(fileUrl: string): Promise<{ success: boolean; dataUrl?: string; error?: string }> {
        try {
            const res = await fetch(fileUrl);
            if (!res.ok) return { success: false, error: `HTTP ${res.status}` };
            const blob = await res.blob();
            const dataUrl = await new Promise<string>((resolve, reject) => {
                const reader = new FileReader();
                reader.onload = () => resolve(String(reader.result));
                reader.onerror = () => reject(reader.error ?? new Error('FileReader error'));
                reader.readAsDataURL(blob);
            });
            return { success: true, dataUrl };
        } catch (err) {
            return { success: false, error: err instanceof Error ? err.message : String(err) };
        }
    },
};
