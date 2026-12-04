// electronClipboard bridge — desktop uses Electron's clipboard module.
// iOS routes to Capacitor Clipboard plugin (which calls UIPasteboard natively).

import { Clipboard } from '@capacitor/clipboard';

export const clipboardShim = {
    async readText(): Promise<string> {
        try {
            const { value } = await Clipboard.read();
            return value ?? '';
        } catch {
            return '';
        }
    },
    async writeText(text: string): Promise<void> {
        await Clipboard.write({ string: text });
    },
    async writeImage(_dataUrl: string): Promise<boolean> {
        try {
            await Clipboard.write({ image: _dataUrl });
            return true;
        } catch {
            return false;
        }
    },
};
