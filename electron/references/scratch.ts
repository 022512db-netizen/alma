/**
 * Temporary references — 「加入参考」.
 *
 * Material the user wants on the table for the discussion at hand without
 * filing it: a passage, a file, an image, a web page, a media file. Each is a
 * real `alma://scratch/<id>` object (so it @-mentions, resolves and renders
 * like any other reference) that lives 30 minutes from capture. One reminder
 * fires in the last 3 minutes; anything worth keeping is promoted by the USER
 * to a permanent object (a snippet, or the file it already was). The model may
 * only suggest keeping — there is deliberately no CLI verb for promotion.
 *
 * Expiry does not delete the row: the payload is emptied and `expired_at` is
 * set, so an old `@` in the history resolves to "expired" (and says so to the
 * model) instead of disappearing.
 *
 * A reference the user SENT — a message @-mentions it — is different: it is
 * part of the conversation record, not just material on the table. At expiry
 * (or when removed from the tray) it leaves the tray like any other, but its
 * content stays (`cited_at`), so the message still reads and the model still
 * sees what was quoted. Otherwise the 30-minute clock quietly erased what the
 * person had said (Been).
 */
import crypto from 'crypto';
import fs from 'fs/promises';
import path from 'path';
import { app } from '../headless/electron-shim';
import { databaseService, type ScratchReferenceRow } from '../database-sqlite';
import {
    SCRATCH_REFERENCE_REMIND_BEFORE_MS,
    SCRATCH_REFERENCE_TTL_MS,
    formatReferenceUri,
    parseReferenceUri,
    type ReferenceCandidate,
    type ScratchReference,
    type ScratchReferenceKind,
    type ScratchReferencePayload,
} from '../../shared/lib/references/core';
import { clip, fuzzyScore, invalidateResolveCache, rankCandidates, resolveReference, type ReferenceProvider } from './registry';
import { createSnippetReference } from './providers';

const SCRATCH_KINDS: ScratchReferenceKind[] = ['text', 'file', 'image', 'web', 'media'];
const MAX_TEXT_CHARS = 50_000;
const MAX_LABEL_CHARS = 80;
/** A stored image/media copy is capped so a capture can never fill the disk. */
const MAX_STORED_BYTES = 25 * 1024 * 1024;

function scratchDir(): string {
    return path.join(app.getPath('userData'), 'scratch-references');
}

function parsePayload(row: ScratchReferenceRow): ScratchReferencePayload {
    try {
        const v = JSON.parse(row.payload);
        return v && typeof v === 'object' ? (v as ScratchReferencePayload) : {};
    } catch {
        return {};
    }
}

export function toScratchReference(row: ScratchReferenceRow): ScratchReference {
    return {
        id: row.id,
        uri: formatReferenceUri('scratch', row.id),
        kind: (SCRATCH_KINDS.includes(row.kind as ScratchReferenceKind) ? row.kind : 'text') as ScratchReferenceKind,
        label: row.label,
        payload: parsePayload(row),
        threadId: row.thread_id,
        workspaceId: row.workspace_id,
        createdAt: row.created_at,
        expiresAt: row.expires_at,
        expiredAt: row.expired_at,
        promotedUri: row.promoted_uri,
        citedAt: row.cited_at ?? null,
    };
}

/** Sent in a message: the content outlives the tray. */
function isCited(row: ScratchReferenceRow): boolean {
    return !!row.cited_at || databaseService.isScratchReferenceCited(formatReferenceUri('scratch', row.id), row.created_at);
}

/**
 * Take a row off the table. Cited by a sent message → it only leaves the tray
 * (`expired_at` + `cited_at`), content and stored copy intact; otherwise the
 * payload is emptied and the copy dropped — or the row removed when `hard`.
 */
async function retireScratchReference(row: ScratchReferenceRow, now: number, options: { hard?: boolean } = {}): Promise<ScratchReferenceRow | undefined> {
    const at = new Date(now).toISOString();
    if (isCited(row)) {
        return databaseService.updateScratchReference(row.id, { expired_at: at, cited_at: row.cited_at ?? at });
    }
    await removeCopy(row);
    if (options.hard) {
        databaseService.deleteScratchReference(row.id);
        return undefined;
    }
    return databaseService.updateScratchReference(row.id, { expired_at: at, payload: '{}' });
}

function normalizeLabel(raw: string | null | undefined, fallback: string): string {
    const label = (raw ?? '').replace(/\s+/g, ' ').trim() || fallback.replace(/\s+/g, ' ').trim() || 'reference';
    return label.length > MAX_LABEL_CHARS ? label.slice(0, MAX_LABEL_CHARS - 1).trimEnd() + '…' : label;
}

function extensionFor(url: string, filename?: string, mediaType?: string): string {
    const fromName = filename ? path.extname(filename) : '';
    if (fromName) return fromName.toLowerCase();
    try {
        const ext = path.extname(new URL(url).pathname);
        if (ext && ext.length <= 6) return ext.toLowerCase();
    } catch {
        const ext = path.extname(url);
        if (ext && ext.length <= 6) return ext.toLowerCase();
    }
    const byMime: Record<string, string> = { 'image/png': '.png', 'image/jpeg': '.jpg', 'image/gif': '.gif', 'image/webp': '.webp', 'image/svg+xml': '.svg' };
    return (mediaType && byMime[mediaType]) || '';
}

/**
 * Copy the bytes behind an image/media URL into the scratch store so the
 * model can Read them by path while the reference lives. http(s), file://,
 * data: and bare absolute paths are accepted; anything else stays a URL-only
 * reference (the payload keeps `url`, the card says the copy is absent).
 */
async function storeCopy(id: string, url: string, filename?: string, mediaType?: string): Promise<{ path: string; mediaType?: string } | null> {
    const ext = extensionFor(url, filename, mediaType);
    const target = path.join(scratchDir(), `${id}${ext}`);
    await fs.mkdir(scratchDir(), { recursive: true });
    if (url.startsWith('data:')) {
        const m = /^data:([^;,]+)?(;base64)?,(.*)$/s.exec(url);
        if (!m) return null;
        const bytes = m[2] ? Buffer.from(m[3], 'base64') : Buffer.from(decodeURIComponent(m[3]), 'utf8');
        if (bytes.length > MAX_STORED_BYTES) return null;
        await fs.writeFile(target, bytes);
        return { path: target, mediaType: m[1] || mediaType };
    }
    let source = url;
    if (source.startsWith('file://')) {
        try {
            source = decodeURIComponent(new URL(source).pathname);
        } catch {
            return null;
        }
    }
    if (path.isAbsolute(source)) {
        const stat = await fs.stat(source).catch(() => null);
        if (!stat || !stat.isFile() || stat.size > MAX_STORED_BYTES) return null;
        await fs.copyFile(source, target);
        return { path: target, mediaType };
    }
    if (/^https?:\/\//i.test(source)) {
        const res = await fetch(source, { signal: AbortSignal.timeout(20_000) }).catch(() => null);
        if (!res || !res.ok) return null;
        const declared = Number(res.headers.get('content-length') || 0);
        if (declared > MAX_STORED_BYTES) return null;
        const buf = Buffer.from(await res.arrayBuffer());
        if (buf.length > MAX_STORED_BYTES) return null;
        await fs.writeFile(target, buf);
        return { path: target, mediaType: res.headers.get('content-type')?.split(';')[0] || mediaType };
    }
    return null;
}

async function removeCopy(row: ScratchReferenceRow): Promise<void> {
    const p = parsePayload(row).path;
    if (!p || !p.startsWith(scratchDir())) return;
    await fs.rm(p, { force: true }).catch(() => {});
}

export interface CreateScratchInput {
    kind: ScratchReferenceKind;
    label?: string | null;
    payload: ScratchReferencePayload;
    threadId?: string | null;
    workspaceId?: string | null;
}

export async function createScratchReference(input: CreateScratchInput): Promise<ScratchReference> {
    if (!SCRATCH_KINDS.includes(input.kind)) throw new Error(`Unknown scratch kind "${input.kind}"`);
    const id = `scr-${crypto.randomBytes(5).toString('hex')}`;
    const payload: ScratchReferencePayload = {};
    let fallbackLabel = '';
    switch (input.kind) {
        case 'text': {
            const text = (input.payload.text ?? '').replace(/\r\n/g, '\n').trim();
            if (!text) throw new Error('Nothing to add: the text is empty');
            payload.text = text.length > MAX_TEXT_CHARS ? text.slice(0, MAX_TEXT_CHARS) : text;
            if (input.payload.url) payload.url = input.payload.url;
            if (input.payload.title) payload.title = input.payload.title;
            fallbackLabel = text.split('\n')[0].slice(0, 40);
            break;
        }
        case 'web': {
            const url = (input.payload.url ?? '').trim();
            if (!/^https?:\/\//i.test(url)) throw new Error('A web reference needs an http(s) URL');
            payload.url = url;
            payload.title = (input.payload.title ?? '').trim() || undefined;
            const text = (input.payload.text ?? '').replace(/\r\n/g, '\n').trim();
            payload.text = text.length > MAX_TEXT_CHARS ? text.slice(0, MAX_TEXT_CHARS) : text || undefined;
            fallbackLabel = payload.title || url;
            break;
        }
        case 'file': {
            const ref = input.payload.fileUri ? parseReferenceUri(input.payload.fileUri) : null;
            if (!ref || ref.kind !== 'file') throw new Error('A file reference needs an alma://file URI');
            payload.fileUri = ref.uri;
            fallbackLabel = ref.segments[ref.segments.length - 1] || ref.id;
            break;
        }
        case 'image':
        case 'media': {
            const url = (input.payload.url ?? '').trim();
            if (!url) throw new Error('An image/media reference needs a URL or path');
            payload.url = url;
            payload.filename = input.payload.filename || undefined;
            payload.mediaType = input.payload.mediaType || undefined;
            const copy = await storeCopy(id, url, payload.filename, payload.mediaType).catch(() => null);
            if (copy) {
                payload.path = copy.path;
                if (copy.mediaType) payload.mediaType = copy.mediaType;
            }
            fallbackLabel =
                payload.filename ||
                (() => {
                    try {
                        return path.basename(new URL(url).pathname) || url;
                    } catch {
                        return path.basename(url) || url;
                    }
                })();
            break;
        }
    }
    const row = databaseService.createScratchReference({
        id,
        kind: input.kind,
        label: normalizeLabel(input.label, fallbackLabel),
        payload: JSON.stringify(payload),
        threadId: input.threadId ?? null,
        workspaceId: input.workspaceId ?? null,
        expiresAt: new Date(Date.now() + SCRATCH_REFERENCE_TTL_MS).toISOString(),
    });
    return toScratchReference(row);
}

export function listScratchReferences(): ScratchReference[] {
    return databaseService.listScratchReferences().map(toScratchReference);
}

export async function deleteScratchReference(id: string): Promise<boolean> {
    const row = databaseService.getScratchReference(id);
    if (!row) return false;
    await retireScratchReference(row, Date.now(), { hard: true });
    invalidateResolveCache(formatReferenceUri('scratch', id));
    return true;
}

/**
 * The user keeps one: text and web pages become a snippet (in the thread the
 * material was gathered for, else the one the user is in); a file is already
 * a permanent object, so its own URI is the answer; an image/media copy stays
 * as a scratch object that simply no longer expires. Returns the permanent
 * token to insert.
 */
export async function promoteScratchReference(
    id: string,
    options: { threadId?: string | null }
): Promise<{ uri: string; label: string; scratch: ScratchReference }> {
    const row = databaseService.getScratchReference(id);
    if (!row) throw new Error('Reference not found');
    if (row.expired_at && !row.cited_at) throw new Error('This reference has expired');
    const ref = toScratchReference(row);
    if (ref.promotedUri) return { uri: ref.promotedUri, label: ref.label, scratch: ref };
    let promotedUri: string;
    switch (ref.kind) {
        case 'text':
        case 'web': {
            const threadId = ref.threadId || options.threadId;
            if (!threadId) throw new Error('Open a conversation first: a kept passage becomes a snippet of that conversation');
            const source = ref.payload.url ? `Source: ${ref.payload.title ? `${ref.payload.title} — ` : ''}${ref.payload.url}\n\n` : '';
            const text = `${source}${ref.payload.text ?? ''}`.trim();
            if (!text) throw new Error('Nothing to keep: the reference has no text');
            promotedUri = createSnippetReference({ threadId, text, title: ref.label }).uri;
            break;
        }
        case 'file':
            promotedUri = ref.payload.fileUri!;
            break;
        case 'image':
        case 'media':
            if (!ref.payload.path) throw new Error('No stored copy to keep — add it again from its file');
            promotedUri = ref.uri;
            break;
    }
    const updated = databaseService.updateScratchReference(id, {
        promoted_uri: promotedUri,
        // A kept image/media copy is the object itself, so it stops expiring.
        ...(promotedUri === ref.uri ? { expires_at: null } : {}),
    })!;
    invalidateResolveCache(ref.uri);
    return { uri: promotedUri, label: ref.label, scratch: toScratchReference(updated) };
}

/**
 * One pass of the clock: expire what is due (empty the payload, drop the
 * stored copy) and pick the rows entering their last minutes for the single
 * reminder. Idempotent; the caller broadcasts what came back.
 */
export async function sweepScratchReferences(now = Date.now()): Promise<{ expired: ScratchReference[]; expiring: ScratchReference[] }> {
    const expired: ScratchReference[] = [];
    const expiring: ScratchReference[] = [];
    for (const row of databaseService.listScratchReferences()) {
        if (!row.expires_at) continue;
        const at = Date.parse(row.expires_at);
        if (!Number.isFinite(at)) continue;
        if (at <= now) {
            const updated = await retireScratchReference(row, now);
            invalidateResolveCache(formatReferenceUri('scratch', row.id));
            if (updated) expired.push(toScratchReference(updated));
        } else if (at - now <= SCRATCH_REFERENCE_REMIND_BEFORE_MS && !row.reminded_at) {
            const updated = databaseService.updateScratchReference(row.id, { reminded_at: new Date(now).toISOString() });
            if (updated) expiring.push(toScratchReference(updated));
        }
    }
    return { expired, expiring };
}

const KIND_WORD: Record<ScratchReferenceKind, string> = { text: 'passage', file: 'file', image: 'image', web: 'web page', media: 'media file' };

function minutesLeft(ref: ScratchReference, now = Date.now()): number | null {
    if (!ref.expiresAt) return null;
    return Math.max(0, Math.ceil((Date.parse(ref.expiresAt) - now) / 60_000));
}

function candidate(ref: ScratchReference, score: number): ReferenceCandidate {
    const left = minutesLeft(ref);
    return {
        uri: ref.uri,
        kind: 'scratch',
        id: ref.id,
        title: ref.label,
        subtitle: `${KIND_WORD[ref.kind]}${left === null ? ' · kept' : ` · ${left} min left`}`,
        score,
        meta: { scratchKind: ref.kind, expiresAt: ref.expiresAt },
    };
}

export const scratchProvider: ReferenceProvider = {
    kind: 'scratch',
    async search({ query, limit = 8 }) {
        const rows = listScratchReferences().filter(r => !r.expiredAt);
        const cand = rows.map(r => candidate(r, query ? fuzzyScore(query, r.label, r.payload.text, r.payload.url) : 1));
        if (!query) return cand.slice(0, limit);
        return rankCandidates(cand, limit);
    },
    async resolve(ref, { full }, ctx) {
        const row = databaseService.getScratchReference(ref.id);
        if (!row) return null;
        const r = toScratchReference(row);
        if (r.expiredAt && !r.citedAt) {
            return {
                uri: ref.uri,
                kind: 'scratch',
                id: r.id,
                exists: false,
                title: r.label,
                subtitle: `${KIND_WORD[r.kind]} · expired`,
                summary: `This temporary reference (${KIND_WORD[r.kind]} "${r.label}") expired at ${r.expiredAt}; its content is gone.${
                    r.promotedUri && r.promotedUri !== r.uri
                        ? ` The user kept it as ${r.promotedUri} — resolve that instead.`
                        : ' If it is still needed, ask the user to add it again.'
                }`,
                payload: { scratchKind: r.kind, expired: true, expiredAt: r.expiredAt, promotedUri: r.promotedUri },
                updatedAt: Date.parse(r.expiredAt) || undefined,
            };
        }
        const left = minutesLeft(r);
        const life = r.expiredAt
            ? 'quoted in a sent message — kept with the conversation'
            : left === null
              ? 'kept by the user (no longer expires)'
              : `temporary — expires in ${left} min`;
        const base = {
            uri: ref.uri,
            kind: 'scratch' as const,
            id: r.id,
            exists: true,
            title: r.label,
            payload: { scratchKind: r.kind, expiresAt: r.expiresAt, promotedUri: r.promotedUri, ...r.payload } as Record<string, unknown>,
            updatedAt: Date.parse(r.createdAt) || undefined,
        };
        switch (r.kind) {
            case 'text':
                return {
                    ...base,
                    subtitle: `passage · ${life}${r.payload.url ? ` · from ${r.payload.url}` : ''}`,
                    summary: clip(r.payload.text, 600),
                    body: full ? r.payload.text : (r.payload.text ?? '').length <= 600 ? r.payload.text : undefined,
                    nav: r.threadId ? { route: `/chat/${r.threadId}`, threadId: r.threadId } : undefined,
                };
            case 'web':
                return {
                    ...base,
                    subtitle: `web page · ${life} · ${r.payload.url}`,
                    summary: `${r.payload.title ? `"${r.payload.title}" — ` : ''}${r.payload.url}${r.payload.text ? `\n${clip(r.payload.text, 400)}` : ''}`,
                    body: full ? r.payload.text : undefined,
                    actions: [`Full page text: alma ref resolve ${ref.uri} --full`, `Open it in the built-in browser: alma browser open ${r.payload.url}`],
                    surfaceActions: [{ labelKey: 'openInBrowser', surface: 'browser', params: { url: r.payload.url } }],
                };
            case 'file': {
                const inner = r.payload.fileUri ? await resolveReference(r.payload.fileUri, { full: !!full }, ctx) : null;
                return {
                    ...base,
                    exists: true,
                    subtitle: `file · ${life}${inner?.subtitle ? ` · ${inner.subtitle}` : ''}`,
                    summary: inner?.exists ? (inner.summary ?? `${r.payload.fileUri}`) : `Points at ${r.payload.fileUri}, which no longer resolves.`,
                    body: inner?.body,
                    actions: inner?.actions,
                    nav: inner?.nav,
                    surfaceActions: inner?.surfaceActions,
                };
            }
            case 'image':
            case 'media':
                return {
                    ...base,
                    subtitle: `${KIND_WORD[r.kind]} · ${life}`,
                    summary: r.payload.path
                        ? `${KIND_WORD[r.kind]} "${r.label}"${r.payload.mediaType ? ` (${r.payload.mediaType})` : ''}; a copy is stored at ${r.payload.path} — Read that path to look at it.${
                              r.payload.url && !r.payload.url.startsWith('data:') ? ` Origin: ${clip(r.payload.url, 200)}` : ''
                          }`
                        : `${KIND_WORD[r.kind]} "${r.label}" at ${clip(r.payload.url, 300)} (no local copy could be made — fetch the URL yourself if needed).`,
                    actions: r.payload.path ? [`Read ${r.payload.path}`] : undefined,
                };
        }
    },
};
