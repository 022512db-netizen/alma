// apiServer bridge — desktop spawns Express on a local port and returns its URL.
//
// On iOS the renderer gets a URL that depends on the user's chosen
// `BackendMode`:
//   - 'local'  (default): returns the LOCAL_BASE placeholder. Every
//              `${baseURL}/api/*` fetch is then caught by the in-process
//              router and answered locally — no network. App works
//              offline / on first launch without any setup.
//   - 'remote' (advanced): returns the user-configured URL pointing at a
//              running alma desktop backend, unlocking Terminal / CU /
//              MCP / git / etc.

import { getRemoteApiBaseURL } from '../lib/apiBase';
import { getBackendMode } from '../local-server/mode';
import { LOCAL_BASE } from '../local-server/constants';
import { ensureE2ELoaded, isE2EActiveSync } from '../relay-e2e/config';
import { E2E_SENTINEL_BASE } from '../relay-e2e/bridge';

export const apiServerShim = {
    async getInfo() {
        const mode = await getBackendMode();
        if (mode === 'remote') {
            // When paired with E2E, report a sentinel host that the bridge
            // catches and tunnels through the encrypted relay client — the
            // relay never sees the real URL or any plaintext. Await the
            // one-shot load so the very first getInfo doesn't race the cache.
            await ensureE2ELoaded();
            if (isE2EActiveSync()) {
                return { port: null, baseURL: E2E_SENTINEL_BASE };
            }
            const baseURL = await getRemoteApiBaseURL();
            return { port: null, baseURL };
        }
        return { port: null, baseURL: LOCAL_BASE };
    },
};
