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
import { safeStorage } from 'electron';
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

const PLAIN_PREFIX = 'plain:';
const ENC_PREFIX = 'enc:';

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
        let stored: string;
        if (safeStorage.isEncryptionAvailable()) {
            stored = ENC_PREFIX + safeStorage.encryptString(value).toString('base64');
        } else {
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

    private loadCache(): Map<string, { value: string; env: boolean }> {
        if (this.cache) return this.cache;
        const map = new Map<string, { value: string; env: boolean }>();
        try {
            for (const row of databaseService.listSecrets()) {
                const value = this.decrypt(row.encryptedValue);
                if (value) map.set(row.name, { value, env: !!row.env });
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
