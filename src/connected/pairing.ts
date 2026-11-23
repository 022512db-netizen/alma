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

const directKey = 'alma-private-handoff-direct';
const directRE = /^ws:\/\/[^/?#\s]+\/__alma_e2e__$/;
/** The host's LAN-direct tunnel socket the native app found answering
 * (`&d=`), kept beside the pairing for a reload. Anything but such a socket
 * is dropped: the relay is the road then. */
export function consumeConnectedDirect(storage: Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>, hash: string): string | undefined {
    if (hash.startsWith('#connect?')) {
        const d = new URLSearchParams(hash.slice('#connect?'.length)).get('d') ?? '';
        if (directRE.test(d)) storage.setItem(directKey, d);
        else storage.removeItem(directKey);
        return directRE.test(d) ? d : undefined;
    }
    const kept = storage.getItem(directKey) ?? '';
    return directRE.test(kept) ? kept : undefined;
}
