import { installElectronShim } from '../../ios/src/electron-shim/install';
import { installE2EBridge, E2E_SENTINEL_BASE } from '../../ios/src/relay-e2e/bridge';
import { setSessionE2EConfig } from '../../ios/src/relay-e2e/config';
import { consumeConnectedDirect, consumeConnectedPairing } from './pairing';
import { installRendererFetchTimeoutGuard } from '@/services/fetchWithTimeout';
import '@/index.css';
import { installConnectedWindowBridges } from './windowBridges';
import { downloadHostFile, readHostFileAsDataUrl } from './hostFiles';
import { pickHostFolder } from './hostFolderPicker';
import { installConnectedApprovalBridge } from './approvalBridge';
import { apiClient } from '@/services/apiClient';
import { installConnectedQuestionBridge } from './questionBridge';
import { installConnectionNotice } from './connectionNotice';

async function boot() {
    const initialHash = window.location.hash;
    const pairing = consumeConnectedPairing(window.sessionStorage, initialHash);
    const directUrl = pairing ? consumeConnectedDirect(window.sessionStorage, initialHash) : undefined;
    // Scrub before App/analytics imports. The secret never enters a request URL,
    // browser history or persistent preferences (the partition is ephemeral).
    window.history.replaceState(null, '', `${window.location.pathname}${initialHash.startsWith('#connect?') ? '#/' : initialHash || '#/'}`);
    if (!pairing) throw new Error('Invalid encrypted pairing link. Reconnect from Remote Access settings.');
    window.apiServer = { getInfo: async () => ({ port: null, baseURL: E2E_SENTINEL_BASE }) } as typeof window.apiServer;
    window.platform = { get: async () => 'connected' };
    installElectronShim();
    installConnectedWindowBridges();
    setSessionE2EConfig(pairing.relayOrigin, pairing.code, directUrl);
    installE2EBridge();
    // Never a blank window while the tunnel is down: say so, and offer a retry.
    installConnectionNotice();
    installConnectedApprovalBridge(apiClient, E2E_SENTINEL_BASE);
    installConnectedQuestionBridge(apiClient, E2E_SENTINEL_BASE);
    installRendererFetchTimeoutGuard();
    // A host file must be downloaded to THIS PC, never opened as if its path
    // belonged to the office machine. Fetch bytes over the encrypted tunnel.
    window.systemFile.openInPreview = path => downloadHostFile(path, E2E_SENTINEL_BASE);
    window.systemFile.readAsDataUrl = path => readHostFileAsDataUrl(path, E2E_SENTINEL_BASE);
    // Folders to pick are the host's: browse them, not this computer's disk.
    window.selectDirectory = () => pickHostFolder(E2E_SENTINEL_BASE);
    // This is the SAME renderer against the home backend, not a replica of
    // its projects/configs. Generations and MCP/skills keep running at home.
    const [{ createRoot }, { App }, { setupDefaultGenerativeUIComponents }] = await Promise.all([
        import('react-dom/client'),
        import('@/App'),
        import('@/components/generative-ui'),
    ]);
    setupDefaultGenerativeUIComponents();
    createRoot(document.getElementById('root')!).render(<App />);
}
void boot().catch(error => {
    const root = document.getElementById('root')!;
    root.textContent = `Connection failed: ${error instanceof Error ? error.message : String(error)}`;
});
