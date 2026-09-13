import { parseRemoteHandoffPairing, remoteHandoffHash } from '@/lib/remoteHandoff';

const key = 'alma-private-handoff-pairing';
/** The BrowserWindow's non-persistent partition owns this sessionStorage.
 * It survives a reload, never enters preferences, and is discarded on close. */
export function consumeConnectedPairing(storage: Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>, hash: string) {
    const incoming = hash.startsWith('#connect?');
    const fragment = incoming ? hash.slice(1) : storage.getItem(key);
    const pairing = fragment?.startsWith('connect?') ? parseRemoteHandoffPairing(`alma://connect?${fragment.slice('connect?'.length)}`) : null;
    if (pairing) storage.setItem(key, remoteHandoffHash(pairing).replace(/^#/, ''));
    else storage.removeItem(key);
    return pairing;
}
