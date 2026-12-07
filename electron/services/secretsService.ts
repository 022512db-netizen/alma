/**
 * Secrets — a safeStorage-encrypted store for third-party API tokens the
 * agent needs at runtime (community request: only LLM provider keys had
 * encrypted storage).
 *
 * Contract (the whole point of the design):
 *  - Values are WRITE-ONLY through every user-facing surface. `alma secret
 *    list` and GET /api/secrets return names + notes, never values.
 *  - The agent consumes secrets by ENV INJECTION, not by reading: every
 *    local shell the tools spawn gets the enabled secrets as environment
 *    variables (decrypted in the main process only, see shellManager).
 *  - Anything a command prints is redacted before it reaches the model or
 *    the UI (`redactSecretValues`) — `echo $TOKEN` shows a placeholder.
 */
import * as electron from '../headless/electron-shim';
import type { SafeStorageLike } from '../headless/safe-storage';
import { databaseService } from '../database-sqlite';

export interface SecretMeta {
    name: string;
    note: string | null;
    /** Injected into agent shells as an env var when true. */
    env: boolean;
    createdAt: string;
    updatedAt: string;
    /** True when the value was stored with OS-level encryption. */
    encrypted: boolean;
}

/** Env-var-safe name: what every shell accepts, no ALMA_ squatting. */
export const SECRET_NAME_RE = /^[A-Z][A-Z0-9_]{0,63}$/;
export const RESERVED_SECRET_PREFIX = 'ALMA_';

/**
 * Electron's safeStorage in the Electron app. The headless server (the
 * native desktop app's backend) has none; its shim's keychainSafeStorage
 * seals with the key the native app keeps in the OS credential store, and
 * reports unavailable when it was started without one.
 */
const safeStorage: SafeStorageLike = (electron as unknown as { keychainSafeStorage?: SafeStorageLike }).keychainSafeStorage ?? electron.safeStorage;

const PLAIN_PREFIX = 'plain:';
const ENC_PREFIX = 'enc:';

/**
 * A value Electron Alma's own safeStorage sealed ("v10"/"v11"). It opens
 * only while the native app passes Electron's key (safe-storage.ts), so it
 * is resealed with the native key as soon as it has been read.
 */
function electronSealed(stored: string): boolean {
    if (!stored.startsWith(ENC_PREFIX)) return false;
    const prefix = Buffer.from(stored.slice(ENC_PREFIX.length, ENC_PREFIX.length + 4), 'base64').subarray(0, 3).toString('latin1');
    return prefix === 'v10' || prefix === 'v11';
}

class SecretsService {
    private cache: Map<string, { value: string; env: boolean }> | null = null;

    validateName(name: string): string | null {
        if (!SECRET_NAME_RE.test(name)) {
            return 'Secret names must be env-var style: A-Z, digits and _ , starting with a letter (e.g. GH_TOKEN).';
        }
        if (name.startsWith(RESERVED_SECRET_PREFIX)) {
            return 'The ALMA_ prefix is reserved for Alma itself.';
        }
        return null;
    }

    list(): SecretMeta[] {
        return databaseService.listSecrets().map(r => ({
            name: r.name,
            note: r.note,
            env: !!r.env,
            createdAt: r.createdAt,
            updatedAt: r.updatedAt,
            encrypted: r.encryptedValue.startsWith(ENC_PREFIX),
        }));
    }

    set(name: string, value: string, opts: { note?: string | null; env?: boolean } = {}): SecretMeta {
        const nameError = this.validateName(name);
        if (nameError) throw new Error(nameError);
        if (!value) throw new Error('Secret value must not be empty.');
        let stored = this.encryptValue(value);
        if (!stored) {
            // Same degradation the OAuth token stores use — better a working
            // secret than a refusal, but the flag is surfaced in list().
            stored = PLAIN_PREFIX + Buffer.from(value, 'utf8').toString('base64');
        }
        const existing = databaseService.getSecret(name);
        databaseService.upsertSecret({
            name,
            encryptedValue: stored,
            note: opts.note !== undefined ? opts.note : (existing?.note ?? null),
            env: (opts.env !== undefined ? opts.env : existing ? !!existing.env : true) ? 1 : 0,
        });
        this.cache = null;
        const meta = this.list().find(s => s.name === name);
        if (!meta) throw new Error('Failed to persist secret');
        return meta;
    }

    updateMeta(name: string, patch: { note?: string | null; env?: boolean }): SecretMeta {
        const existing = databaseService.getSecret(name);
        if (!existing) throw new Error(`No secret named ${name}`);
        databaseService.upsertSecret({
            name,
            encryptedValue: existing.encryptedValue,
            note: patch.note !== undefined ? patch.note : existing.note,
            env: (patch.env !== undefined ? patch.env : !!existing.env) ? 1 : 0,
        });
        this.cache = null;
        const meta = this.list().find(s => s.name === name);
        if (!meta) throw new Error('Failed to persist secret');
        return meta;
    }

    remove(name: string): boolean {
        const removed = databaseService.deleteSecret(name);
        this.cache = null;
        return removed;
    }

    /**
     * Seals every plain value now that OS encryption is available (a no-op
     * without it). Run once at startup; loadCache does it as it reads.
     */
    encryptStoredSecrets(): void {
        if (!safeStorage.isEncryptionAvailable()) return;
        this.cache = null;
        this.loadCache();
    }

    /** The Go server wrote the table (go-bridge(secrets-written), B52). */
    invalidate(): void {
        this.cache = null;
    }

    private decrypt(stored: string): string | null {
        try {
            if (stored.startsWith(ENC_PREFIX)) {
                if (!safeStorage.isEncryptionAvailable()) return null;
                return safeStorage.decryptString(Buffer.from(stored.slice(ENC_PREFIX.length), 'base64'));
            }
            if (stored.startsWith(PLAIN_PREFIX)) {
                return Buffer.from(stored.slice(PLAIN_PREFIX.length), 'base64').toString('utf8');
            }
            return null;
        } catch (err) {
            console.error('[Secrets] decrypt failed:', err instanceof Error ? err.message : err);
            return null;
        }
    }

    /**
     * A value stored before OS encryption was available (the native app's
     * server had none until it got the keychain key), or sealed by Electron
     * Alma's safeStorage, is sealed with the native key now. The sealed form
     * is checked to open to the same value before it replaces the old one,
     * so a secret is never traded for one that can't be read back.
     */
    private encryptValue(value: string): string | null {
        if (!safeStorage.isEncryptionAvailable()) return null;
        const sealed = ENC_PREFIX + safeStorage.encryptString(value).toString('base64');
        return this.decrypt(sealed) === value ? sealed : null;
    }

    private migratePlain(row: { name: string; note: string | null; env: number }, value: string): void {
        try {
            const sealed = this.encryptValue(value);
            if (!sealed) return;
            databaseService.upsertSecret({ name: row.name, encryptedValue: sealed, note: row.note, env: row.env ? 1 : 0 });
        } catch (err) {
            console.error('[Secrets] encrypting a stored secret failed:', err instanceof Error ? err.message : err);
        }
    }

    private loadCache(): Map<string, { value: string; env: boolean }> {
        if (this.cache) return this.cache;
        const map = new Map<string, { value: string; env: boolean }>();
        try {
            for (const row of databaseService.listSecrets()) {
                const value = this.decrypt(row.encryptedValue);
                if (value) {
                    map.set(row.name, { value, env: !!row.env });
                    if (row.encryptedValue.startsWith(PLAIN_PREFIX) || electronSealed(row.encryptedValue)) this.migratePlain(row, value);
                }
            }
        } catch (err) {
            console.error('[Secrets] load failed:', err instanceof Error ? err.message : err);
        }
        this.cache = map;
        return map;
    }

    /** Env vars to inject into LOCAL agent-spawned processes. Main process only. */
    getEnvSecrets(): Record<string, string> {
        const out: Record<string, string> = {};
        for (const [name, s] of this.loadCache()) {
            if (s.env) out[name] = s.value;
        }
        return out;
    }

    /**
     * Redact every stored secret value from a piece of tool output. Applied to
     * shell stdout/stderr before the text reaches the model, the DB or the UI:
     * the values must never enter the context window (`echo $TOKEN`, verbose
     * curl traces, .env dumps…). Values shorter than 6 chars are skipped —
     * redacting those would riddle ordinary output with false positives.
     */
    redactSecretValues(text: string): string {
        if (!text) return text;
        let out = text;
        for (const [name, s] of this.loadCache()) {
            if (s.value.length < 6) continue;
            if (out.includes(s.value)) {
                out = out.split(s.value).join(`[REDACTED:${name}]`);
            }
        }
        return out;
    }
}

export const secretsService = new SecretsService();
