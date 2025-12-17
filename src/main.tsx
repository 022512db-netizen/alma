import React from 'react';
import ReactDOM from 'react-dom/client';
import '@/index.css';
import '@/lib/i18n';
import { initObservability } from '@/lib/observability';
import { App } from '@/App.tsx';

// Override navigator.clipboard.writeText to use Electron's clipboard API
// This fixes clipboard issues in Electron where Web Clipboard API may fail due to permissions
if (window.electronClipboard?.writeText) {
    const electronClipboard = window.electronClipboard;
    const originalWriteText = navigator.clipboard.writeText.bind(navigator.clipboard);
    navigator.clipboard.writeText = async (text: string): Promise<void> => {
        try {
            const success = await electronClipboard.writeText(text);
            if (success) return;
            // Fall back to original if Electron clipboard fails
            await originalWriteText(text);
        } catch {
            // Fall back to original on error
            await originalWriteText(text);
        }
    };
}

// Initialize react-scan in development mode to detect unnecessary re-renders
if (import.meta.env.DEV) {
    import('react-scan').then(({ scan }) => {
        scan({
            enabled: true,
            log: true,
        });
    });
}

// Initialize observability (Sentry + PostHog)
initObservability();

ReactDOM.createRoot(document.getElementById('root')!).render(
    <React.StrictMode>
        <App />
    </React.StrictMode>
);

// Use contextBridge
window.ipcRenderer.on('main-process-message', (_event, message) => {
    console.log(message);
});
