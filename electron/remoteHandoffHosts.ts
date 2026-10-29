/**
 * Remembered remote hosts for the project-handoff window (X request: "为什么每次连其他
 * 电脑都要手动粘贴那串密钥… 可以像 iOS 那样记住链接").
 *
 * Opt-in only. The handoff window itself stays an ephemeral partition; what is kept is
 * the pairing link, sealed with the OS keychain (safeStorage) in its own file. It is
 * NOT a Secret: secrets are injected into agent shells, a host key must never be.
 * Without OS encryption nothing is remembered, never a plaintext key on disk.
 */
import { createHash } from 'node:crypto';
import { parseRemoteHandoffPairing } from '../src/lib/remoteHandoff';

export interface SavedRemoteHost {
    id: string;
    label: string;
    /** Relay host only (e.g. relay.alma.now), shown to tell entries apart. */
    relayHost: string;
    savedAt: string;
    lastOpenedAt: string | null;
}

interface StoredRemoteHost extends SavedRemoteHost {
    /** base64 of the safeStorage-encrypted pairing link. */
    sealed: string;
}

export interface RemoteHostSealer {
    available(): boolean;
    seal(text: string): string;
    unseal(sealed: string): string;
}

export interface RemoteHostFiles {
    read(): string | null;
    write(text: string): void;
}

const MAX_LABEL = 60;
const MAX_HOSTS = 20;

export class RemoteHostStore {
    constructor(
        private readonly files: RemoteHostFiles,
        private readonly sealer: RemoteHostSealer,
        private readonly now: () => Date = () => new Date()
    ) {}

    canRemember(): boolean {
        return this.sealer.available();
    }

    list(): SavedRemoteHost[] {
        return this.load()
            .map(({ sealed: _sealed, ...meta }) => meta)
            .sort((a, b) => (b.lastOpenedAt ?? b.savedAt).localeCompare(a.lastOpenedAt ?? a.savedAt));
    }

    /** Saves (or refreshes) a host. The same pairing code always maps to one entry. */
    remember(link: string, label?: string): SavedRemoteHost {
        const pairing = parseRemoteHandoffPairing(link);
        if (!pairing) throw new Error('Not an end-to-end encrypted Alma pairing link.');
        if (!this.sealer.available()) throw new Error('This computer has no OS-level encryption, so the host was not remembered.');
        const id = createHash('sha256').update(pairing.code).digest('hex').slice(0, 16);
        const relayHost = new URL(pairing.relayOrigin).host;
        const hosts = this.load();
        const existing = hosts.find(h => h.id === id);
        const cleanLabel = (label ?? '').trim().slice(0, MAX_LABEL);
        const stamp = this.now().toISOString();
        const entry: StoredRemoteHost = {
            id,
            label: cleanLabel || existing?.label || relayHost,
            relayHost,
            savedAt: existing?.savedAt ?? stamp,
            lastOpenedAt: stamp,
            sealed: this.sealer.seal(link.trim()),
        };
        const next = [entry, ...hosts.filter(h => h.id !== id)].slice(0, MAX_HOSTS);
        this.save(next);
        const { sealed: _sealed, ...meta } = entry;
        return meta;
    }

    /** The pairing link of a saved host; marks it as just opened. */
    open(id: string): string {
        const hosts = this.load();
        const entry = hosts.find(h => h.id === id);
        if (!entry) throw new Error('This saved host no longer exists.');
        const link = this.sealer.unseal(entry.sealed);
        entry.lastOpenedAt = this.now().toISOString();
        this.save(hosts);
        return link;
    }

    /** The pairing link of a saved host, without marking it opened (a tunnel redialling). */
    link(id: string): string {
        const entry = this.load().find(h => h.id === id);
        if (!entry) throw new Error('This saved host no longer exists.');
        return this.sealer.unseal(entry.sealed);
    }

    rename(id: string, label: string): void {
        const clean = label.trim().slice(0, MAX_LABEL);
        if (!clean) return;
        const hosts = this.load();
        const entry = hosts.find(h => h.id === id);
        if (!entry) throw new Error('This saved host no longer exists.');
        entry.label = clean;
        this.save(hosts);
    }

    forget(id: string): void {
        this.save(this.load().filter(h => h.id !== id));
    }

    private load(): StoredRemoteHost[] {
        const text = this.files.read();
        if (!text) return [];
        try {
            const parsed: unknown = JSON.parse(text);
            if (!Array.isArray(parsed)) return [];
            return parsed.filter((h): h is StoredRemoteHost => !!h && typeof h.id === 'string' && typeof h.sealed === 'string' && typeof h.label === 'string');
        } catch {
            // A corrupt file only loses the remembered list; the user can paste the link again.
            return [];
        }
    }

    private save(hosts: StoredRemoteHost[]): void {
        this.files.write(JSON.stringify(hosts));
    }
}
