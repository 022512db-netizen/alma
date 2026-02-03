import React from 'react';
import ReactDOM from 'react-dom/client';
import '@/index.css';
import '@/lib/i18n';
import '@/lib/clipboard-polyfill'; // Must be imported early to override navigator.clipboard
import { initObservability } from '@/lib/observability';
import { App } from '@/App.tsx';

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
window.ipcRenderer?.on('main-process-message', (_event, message) => {
    console.log(message);
});
