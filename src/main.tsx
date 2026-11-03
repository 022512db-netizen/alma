import ReactDOM from 'react-dom/client';
import '@/index.css';
import '@/lib/i18n';
import '@/lib/clipboard-polyfill'; // Must be imported early to override navigator.clipboard
import { initObservability } from '@/lib/observability';
import { setupDefaultGenerativeUIComponents } from '@/components/generative-ui';
import { App } from '@/App.tsx';
import { installRendererFetchTimeoutGuard } from '@/services/fetchWithTimeout';
import { installAmbientMotion } from '@/lib/ambientMotion';

// Install before React mounts so page-level calls that bypass an API client
// still have a finite failure boundary instead of an eternal loading state.
installRendererFetchTimeoutGuard();

// Keep shimmer labels in phase and quiet looping decorations while the
// window is in the background (src/lib/ambientMotion.ts).
installAmbientMotion();

// Register built-in generative UI components (widgetRenderer, pieChart, barChart)
setupDefaultGenerativeUIComponents();

// Initialize observability (Sentry + PostHog)
initObservability();

ReactDOM.createRoot(document.getElementById('root')!).render(<App />);

// Use contextBridge
window.ipcRenderer?.on('main-process-message', (_event, message) => {
    console.log(message);
});
