// e2e stub of origin electron/network.ts: no proxy, plain fetch.
import type { Agent } from 'node:http';
export function applyProxyToSession(_session: unknown): Promise<void> {
    return Promise.resolve();
}
export function getNetworkSettings() {
    return { proxy: { enabled: false, username: '', password: '' } };
}
export function getProxyNodeAgent(_url?: string): Agent | undefined {
    return undefined;
}
export function networkFetch(input: string | URL, init?: RequestInit): Promise<Response> {
    return fetch(input, init);
}
export function onNetworkSettingsChanged(_cb: () => void): () => void {
    return () => {};
}
