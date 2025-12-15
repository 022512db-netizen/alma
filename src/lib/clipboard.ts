/**
 * Clipboard utility that uses Electron's clipboard API when available,
 * falling back to the Web Clipboard API.
 *
 * This is needed because the Web Clipboard API sometimes fails in Electron
 * with permission errors, while Electron's native clipboard API works reliably.
 */

/**
 * Write text to the clipboard
 */
export async function writeTextToClipboard(text: string): Promise<boolean> {
    // Try Electron clipboard API first (more reliable in Electron)
    if (window.electronClipboard?.writeText) {
        try {
            return await window.electronClipboard.writeText(text);
        } catch (error) {
            console.warn('Electron clipboard failed, falling back to Web API:', error);
        }
    }

    // Fall back to Web Clipboard API
    try {
        await navigator.clipboard.writeText(text);
        return true;
    } catch (error) {
        console.error('Failed to write text to clipboard:', error);
        return false;
    }
}

/**
 * Read text from the clipboard
 */
export async function readTextFromClipboard(): Promise<string> {
    // Try Electron clipboard API first
    if (window.electronClipboard?.readText) {
        try {
            return await window.electronClipboard.readText();
        } catch (error) {
            console.warn('Electron clipboard failed, falling back to Web API:', error);
        }
    }

    // Fall back to Web Clipboard API
    try {
        return await navigator.clipboard.readText();
    } catch (error) {
        console.error('Failed to read text from clipboard:', error);
        return '';
    }
}

/**
 * Write an image (as data URL) to the clipboard
 */
export async function writeImageToClipboard(dataURL: string): Promise<boolean> {
    // Try Electron clipboard API first
    if (window.electronClipboard?.writeImage) {
        try {
            return await window.electronClipboard.writeImage(dataURL);
        } catch (error) {
            console.warn('Electron clipboard failed, falling back to Web API:', error);
        }
    }

    // Fall back to Web Clipboard API
    try {
        // Convert data URL to blob
        const response = await fetch(dataURL);
        const blob = await response.blob();
        const item = new ClipboardItem({ [blob.type]: blob });
        await navigator.clipboard.write([item]);
        return true;
    } catch (error) {
        console.error('Failed to write image to clipboard:', error);
        return false;
    }
}

/**
 * Convert an image URL to a PNG data URL
 */
async function imageUrlToDataUrl(url: string): Promise<string> {
    const response = await fetch(url);
    const blob = await response.blob();
    const objectUrl = URL.createObjectURL(blob);

    return new Promise((resolve, reject) => {
        const img = new Image();
        img.onload = () => {
            URL.revokeObjectURL(objectUrl);
            const canvas = document.createElement('canvas');
            canvas.width = img.naturalWidth;
            canvas.height = img.naturalHeight;
            const ctx = canvas.getContext('2d');
            if (!ctx) {
                reject(new Error('Failed to get canvas context'));
                return;
            }
            ctx.drawImage(img, 0, 0);
            resolve(canvas.toDataURL('image/png'));
        };
        img.onerror = () => {
            URL.revokeObjectURL(objectUrl);
            reject(new Error('Failed to load image'));
        };
        img.src = objectUrl;
    });
}

/**
 * Copy an image from a URL to the clipboard
 */
export async function copyImageFromUrlToClipboard(url: string): Promise<boolean> {
    try {
        const dataUrl = await imageUrlToDataUrl(url);

        // Try Electron clipboard API first
        if (window.electronClipboard?.writeImage) {
            try {
                return await window.electronClipboard.writeImage(dataUrl);
            } catch (error) {
                console.warn('Electron clipboard failed, falling back to Web API:', error);
            }
        }

        // Fall back to Web Clipboard API
        // Convert data URL to blob for ClipboardItem
        const response = await fetch(dataUrl);
        const blob = await response.blob();
        const item = new ClipboardItem({ 'image/png': blob });
        await navigator.clipboard.write([item]);
        return true;
    } catch (error) {
        console.error('Failed to copy image to clipboard:', error);
        return false;
    }
}
