/**
 * Polyfill for navigator.clipboard to use Electron's native clipboard API
 * This fixes clipboard permission issues in Electron where Web Clipboard API may fail.
 *
 * Import this module at the top of each entry point (main.tsx, settings.tsx, etc.)
 * to ensure clipboard operations work correctly in all windows.
 */

// Override navigator.clipboard.writeText to use Electron's clipboard API
if (window.electronClipboard?.writeText) {
    const electronClipboard = window.electronClipboard;
    const originalWriteText = navigator.clipboard.writeText.bind(navigator.clipboard);
    navigator.clipboard.writeText = async (text: string): Promise<void> => {
        try {
            const success = await electronClipboard.writeText(text);
            if (success) return;
            // Fall back to original if Electron clipboard fails
            // Wrap in try-catch to prevent Web API permission errors from propagating
            try {
                await originalWriteText(text);
            } catch (fallbackError) {
                console.warn('Clipboard fallback failed:', fallbackError);
                // Don't throw - Electron clipboard should have worked
            }
        } catch (error) {
            // Fall back to original on error
            // Wrap in try-catch to prevent Web API permission errors from propagating
            try {
                await originalWriteText(text);
            } catch (fallbackError) {
                console.warn('Clipboard fallback failed:', fallbackError);
                // Don't throw - silently fail rather than break the UI
            }
        }
    };
}

// Override navigator.clipboard.write to use Electron's clipboard API
// This fixes clipboard issues with ClipboardItem (used by streamdown for table copy)
if (window.electronClipboard?.write) {
    const electronClipboard = window.electronClipboard;
    const originalWrite = navigator.clipboard.write.bind(navigator.clipboard);
    navigator.clipboard.write = async (items: ClipboardItem[]): Promise<void> => {
        try {
            // Extract text/plain and text/html from the first ClipboardItem
            const item = items[0];
            if (!item) {
                try {
                    await originalWrite(items);
                } catch (fallbackError) {
                    console.warn('Clipboard fallback failed:', fallbackError);
                }
                return;
            }

            const data: { text?: string; html?: string } = {};

            // Get text/plain if available
            if (item.types.includes('text/plain')) {
                const blob = await item.getType('text/plain');
                data.text = await blob.text();
            }

            // Get text/html if available
            if (item.types.includes('text/html')) {
                const blob = await item.getType('text/html');
                data.html = await blob.text();
            }

            const success = await electronClipboard.write(data);
            if (success) return;

            // Fall back to original if Electron clipboard fails
            // Wrap in try-catch to prevent Web API permission errors from propagating
            try {
                await originalWrite(items);
            } catch (fallbackError) {
                console.warn('Clipboard fallback failed:', fallbackError);
            }
        } catch {
            // Fall back to original on error
            // Wrap in try-catch to prevent Web API permission errors from propagating
            try {
                await originalWrite(items);
            } catch (fallbackError) {
                console.warn('Clipboard fallback failed:', fallbackError);
            }
        }
    };
}
