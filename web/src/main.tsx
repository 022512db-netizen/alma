import { installElectronShim } from '../../src/shim/electron-shim/install';
import { installConnectedWindowBridges } from '@/connected/windowBridges';
import { downloadHostFile, readHostFileAsDataUrl } from '@/connected/hostFiles';
import { pickHostFolder } from '@/connected/hostFolderPicker';
import { installConnectedApprovalBridge } from '@/connected/approvalBridge';
import { installConnectedQuestionBridge } from '@/connected/questionBridge';
import { apiClient } from '@/services/apiClient';
import { installRendererFetchTimeoutGuard } from '@/services/fetchWithTimeout';
import '@/index.css';
import '@/lib/i18n';
import '@/lib/clipboard-polyfill';

declare const __ALMA_VERSION__: string;

/**
 * The web UI of `alma-server`: the desktop renderer in a browser tab, served
 * by the headless server and talking to it same-origin (usually through an
 * SSH tunnel). It is a single-window client like the `connected` handoff
 * window, minus the relay: tool approvals and questions arrive over the
 * server's own handoff sockets, and server files download to this computer.
 */
async function boot() {
    const base = window.location.origin;
    window.apiServer = { getInfo: async () => ({ port: null, baseURL: base }) } as typeof window.apiServer;
    // 'connected' is the renderer's browser-window platform: native browser
    // chrome, no local windows, host files download instead of opening.
    window.platform = { get: async () => 'connected' };
    installElectronShim();
    installConnectedWindowBridges();
    installConnectedApprovalBridge(apiClient, base);
    installConnectedQuestionBridge(apiClient, base);
    installRendererFetchTimeoutGuard();
    window.systemFile.openInPreview = path => downloadHostFile(path, base);
    window.systemFile.readAsDataUrl = path => readHostFileAsDataUrl(path, base);
    // Folders to pick are the server's: browse them, not this computer's disk.
    window.selectDirectory = () => pickHostFolder(base);
    window.systemFile.openExternal = async url => !!window.open(url, '_blank', 'noopener,noreferrer');
    const almaApp = window.almaApp;
    window.almaApp = {
        ...almaApp,
        getInfo: async () => ({ ...(await almaApp.getInfo()), name: 'Alma', version: __ALMA_VERSION__, build: undefined, platform: 'web', arch: 'server' }),
    } as typeof window.almaApp;

    const [{ createRoot }, { App }, { setupDefaultGenerativeUIComponents }] = await Promise.all([
        import('react-dom/client'),
        import('@/App'),
        import('@/components/generative-ui'),
    ]);
    setupDefaultGenerativeUIComponents();
    createRoot(document.getElementById('root')!).render(<App />);
}

void boot().catch(error => {
    document.getElementById('root')!.textContent = `Alma failed to start: ${error instanceof Error ? error.message : String(error)}`;
});
