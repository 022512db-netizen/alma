import React from 'react';
import ReactDOM from 'react-dom/client';
import '@/index.css';
import '@/lib/i18n';
import { initObservability } from '@/lib/observability';
import { App } from '@/App.tsx';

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
