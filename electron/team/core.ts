/**
 * 团队主机 core — the one object that knows both the host ledger and the
 * chat engine. The member listener (host.ts), the loopback routes (api.ts)
 * and the broadcast hook in server.ts all talk to this.
 *
 * Boundaries it enforces:
 *   - Members can only see / write threads listed in team_channels — channels
 *     created for the team, and the organizer's own threads shared with it.
 *   - Every message a member submits is stored as a normal user message with
 *     `metadata.teamAuthor` — the author travels with the row, so the same
 *     message looks the same to every client (host UI, members, CLI).
 *   - Whether the team's Alma speaks is the organizer's policy (service.decideTeamAlma),
 *     applied here for members and organizer alike.
 *   - Nothing here reaches into a member's machine. Ever.
 */
import path from 'path';
import type { UIMessage } from 'ai';
import type { ChatMessage } from '../database-sqlite';
import { databaseService } from '../database-sqlite';
import * as svc from './service';
import { TeamHostListener, type TeamHostLike } from './host';

export interface TeamMessageView {
    id: string;
    threadId: string;
    role: UIMessage['role'];
    parts: UIMessage['parts'];
    timestamp: string;
    metadata: Record<string, unknown>;
}

/**
 * A submission the local Alma (a tool call) proposed but did not post. It only
 * ever lives on this instance and only ever reaches this instance's own UI —
 * the person presses Enter, and only then does it become a channel message.
 */
export interface TeamDraft {
    threadId: string;
    text: string;
    replyToSlotId: string | null;
    createdAt: string;
}

/** An image attached to a submission — a data: URL, or (organizer only) this instance's own gallery-cache URL. */
export interface TeamSubmitFile {
    url: string;
    mediaType: string;
    filename?: string;
}

export const TEAM_FILE_ROUTE = '/api/team/files/';
export const MAX_TEAM_FILES = 6;
/** Per image, decoded. Members compress before upload (≤1024px JPEG), so this is generous. */
export const MAX_TEAM_FILE_BYTES = 8 * 1024 * 1024;

export interface TeamMembersView {
    organizer: { id: string; name: string; avatar: string | null };
    members: Array<{ id: string; name: string; avatar: string | null; status: svc.TeamMember['status']; online: boolean }>;
    /** teamName(): members pick up a renamed team from this broadcast. */
    teamName: string;
}

export interface TeamCoreDeps {
    /** Persist + broadcast a user message without answering it. */
    appendMessage: (threadId: string, message: UIMessage, metadata: Record<string, unknown>) => ChatMessage;
    /** Ask the thread's model to answer `message` (normal turn). Resolves when the turn ends. */
    generate: (threadId: string, message: { role: UIMessage['role']; parts: UIMessage['parts'] }, metadata: Record<string, unknown>) => Promise<void>;
    /** Fold `message` into the running turn. Returns false when the thread is idle. */
    steer: (threadId: string, message: { role: UIMessage['role']; parts: UIMessage['parts'] }, metadata: Record<string, unknown>) => boolean;
    isGenerating: (threadId: string) => boolean;
    /** Same shaping the UI gets on /ws/threads (versions, image URLs). */
    enrich: (message: ChatMessage) => ChatMessage;
    /** The organizer's display name. */
    hostName: () => string;
    /** The team's display name (settings.team.host.teamName); empty or absent = the organizer's name. */
    teamName?: () => string;
    /** The organizer's Gravatar hash (see service.gravatarHash), or null. */
    hostAvatar: () => string | null;
    /** Move inline data: URLs (images) in a message out to the gallery cache before it is stored. */
    persistInlineFiles: (message: UIMessage) => UIMessage;
    /** Basename of a gallery-cache URL served by THIS instance, or null for any other URL. */
    galleryFileName: (url: string) => string | null;
    /** Absolute path of a file in this instance's gallery cache (no existence check). */
    galleryFilePath: (name: string) => string;
    /** Broadcast to the host's own UI (`/ws/threads`) — used for host-side status changes. */
    broadcastLocal: (type: string, data: unknown) => void;
    /** Deliver a team envelope to this instance's own `/ws/team` subscribers. */
    emitLocal: (raw: string) => void;
    /** go-bridge(team-host, B18): the member listener when not this process's own. */
    createHost?: (core: TeamCore, port: number) => TeamHostLike;
}

/** Thread-sync event types that members are allowed to observe. */
/** Longest passage a reply may quote — a selection, not a repost. */
const MAX_TEAM_QUOTE_CHARS = 2000;

const FORWARDED_EVENTS = new Set(['message_added', 'message_updated', 'message_deleted', 'thread_generating', 'thread_updated', 'generation_error']);

/**
 * The base64 length of a `data:<type>;base64,<payload>` URL, or null when the
 * URL is not that form — /^data:([^;,]+);base64,([A-Za-z0-9+/=]+)$/ without
 * running a regex over the payload. That regex, given an over-limit image
 * (11M characters), threw "Maximum call stack size exceeded" in a long-running
 * server on Linux x64, so the post got a 500 instead of the 413.
 */
export function inlineBase64Payload(url: string): number | null {
    if (!url.startsWith('data:')) return null;
    let semi = 5;
    while (semi < url.length && url[semi] !== ';' && url[semi] !== ',') semi++;
    if (semi === 5 || !url.startsWith(';base64,', semi)) return null;
    const start = semi + ';base64,'.length;
    if (start === url.length) return null;
    for (let i = start; i < url.length; i++) {
        const c = url.charCodeAt(i);
        const ok =
            (c >= 65 && c <= 90) || (c >= 97 && c <= 122) || (c >= 48 && c <= 57) || c === 43 /* + */ || c === 47 /* / */ || c === 61; /* = */
        if (!ok) return null;
    }
    return url.length - start;
}

export class TeamCore {
    private host: TeamHostLike | null = null;

    constructor(private deps: TeamCoreDeps) {}

    /** Idempotent; must run once the database is open and before any route is served. */
    ensureTables(): void {
        svc.ensureTeamTables();
    }

    // ------------------------------------------------------------ host lifecycle

    async startHost(port: number): Promise<void> {
        if (this.host && this.host.port === port) return;
        await this.stopHost();
        if (svc.listChannels().length === 0) {
            this.createChannel('general');
        }
        this.host = this.deps.createHost?.(this, port) ?? new TeamHostListener(this, port);
        await this.host.start();
        console.log(`[Team] host listening on 0.0.0.0:${port}`);
        this.deps.broadcastLocal('team_status', this.hostStatus());
    }

    async stopHost(): Promise<void> {
        if (!this.host) return;
        const h = this.host;
        this.host = null;
        await h.stop();
        console.log('[Team] host stopped');
        this.deps.broadcastLocal('team_status', this.hostStatus());
    }

    get isHosting(): boolean {
        return this.host !== null;
    }

    hostStatus(): { running: boolean; port: number | null; connectedMembers: string[]; channels: number; members: number } {
        return {
            running: this.host !== null,
            port: this.host?.port ?? null,
            connectedMembers: this.host?.connectedMemberIds() ?? [],
            channels: svc.listChannels().length,
            members: svc.listMembers().filter(m => m.status === 'active').length,
        };
    }

    hostName(): string {
        return this.deps.hostName();
    }

    /** The name members see for the team: the host's custom team name, else the organizer's name. */
    teamName(): string {
        return this.deps.teamName?.() || this.deps.hostName();
    }

    revokeMember(memberId: string): svc.TeamMember | null {
        const member = svc.revokeMember(memberId);
        if (member) {
            this.host?.disconnectMember(memberId);
            this.deps.broadcastLocal('team_status', this.hostStatus());
            this.membersChanged();
        }
        return member;
    }

    /** Who is in the team and who is here right now — the same list on every machine. */
    membersView(): TeamMembersView {
        const online = new Set(this.hostStatus().connectedMembers);
        return {
            organizer: { id: svc.ORGANIZER_ID, name: this.deps.hostName(), avatar: this.deps.hostAvatar() },
            members: svc.listMembers().map(m => ({ id: m.id, name: m.name, avatar: m.avatar, status: m.status, online: online.has(m.id) })),
            teamName: this.teamName(),
        };
    }

    /** Presence or a profile changed — every client redraws its member list from this, no polling. */
    membersChanged(): void {
        this.fanOut('team_members_changed', this.membersView());
    }

    // ------------------------------------------------------------ channels

    createChannel(name: string, workspaceId?: string): svc.TeamChannel {
        const title = name.trim().slice(0, 80) || 'general';
        const thread = databaseService.createThread(title, undefined, workspaceId);
        // Members' clients read this flag off `thread_updated` too; the row in
        // team_channels stays the source of truth.
        databaseService.updateThread(thread.id, { metadata: { ...(thread.metadata || {}), teamChannel: true } }, { skipUpdatedAt: true });
        const channel = svc.registerChannel(thread.id, title);
        this.fanOut('team_channels_changed', { channels: this.channelsView() });
        return channel;
    }

    /**
     * Share one of the organizer's own threads with the team, history and
     * all — the same registration a channel gets, so members read it, post
     * to it and watch Alma work in it through the routes they already use.
     * The thread stays the organizer's: it keeps its place in their sidebar,
     * and `unshareThread` takes it back. Idempotent.
     */
    shareThread(threadId: string): svc.TeamChannel {
        const existing = svc.getChannel(threadId);
        if (existing) return existing;
        const thread = databaseService.getThreadById(threadId);
        if (!thread) throw Object.assign(new Error('No such thread'), { status: 404 });
        if (thread.metadata?.isCron) throw Object.assign(new Error('Cron threads cannot be shared'), { status: 400 });
        // The flag is what the organizer's own UI reads (sidebar, chat header);
        // team_channels stays the source of truth for the member listener.
        const updated = databaseService.updateThread(threadId, { metadata: { teamShared: true } }, { skipUpdatedAt: true });
        const channel = svc.registerChannel(threadId, thread.title, 'thread');
        // The organizer's sidebar shows the shared mark straight away.
        this.deps.broadcastLocal('thread_updated', updated ?? databaseService.getThreadById(threadId));
        this.fanOut('team_channels_changed', { channels: this.channelsView() });
        return channel;
    }

    /** Take a shared thread back. Members lose it at once; nothing of theirs is deleted — their posts stay in the thread. */
    unshareThread(threadId: string): void {
        const channel = svc.getChannel(threadId);
        if (!channel) return;
        if (channel.kind !== 'thread') throw Object.assign(new Error('Not a shared thread'), { status: 400 });
        svc.unregisterChannel(threadId, 'thread');
        const thread = databaseService.getThreadById(threadId);
        if (thread) {
            // updateThread merges metadata, so the flag is cleared, not dropped.
            const updated = databaseService.updateThread(threadId, { metadata: { teamShared: false } }, { skipUpdatedAt: true });
            this.deps.broadcastLocal('thread_updated', updated ?? databaseService.getThreadById(threadId));
        }
        this.fanOut('team_channels_changed', { channels: this.channelsView() });
    }

    /**
     * Archive a channel: the discussion is closed. Everyone still reads it,
     * nobody posts to it, and it drops out of the main list until reopened
     * (Been asked for a way to end a topic without deleting it).
     */
    setChannelArchived(threadId: string, archived: boolean): svc.TeamChannel {
        this.assertChannel(threadId);
        const channel = svc.setChannelArchived(threadId, archived)!;
        this.fanOut('team_channels_changed', { channels: this.channelsView() });
        return channel;
    }

    channelsView(): Array<svc.TeamChannel & { generating: boolean; messageCount: number; lastMessageAt: string | null }> {
        return svc.listChannels().map(c => {
            const thread = databaseService.getThreadById(c.threadId);
            const active = Array.isArray(thread?.metadata?.activePath) ? (thread!.metadata.activePath as string[]) : [];
            return {
                ...c,
                // A shared thread is named by its title, which the organizer may rename at any time.
                name: c.kind === 'thread' && thread ? thread.title : c.name,
                generating: this.deps.isGenerating(c.threadId),
                messageCount: active.length,
                lastMessageAt: thread?.updatedAt ?? null,
            };
        });
    }

    assertChannel(threadId: string): svc.TeamChannel {
        const c = svc.getChannel(threadId);
        if (!c) throw Object.assign(new Error('Not a team channel'), { status: 404 });
        return c;
    }

    messagesView(threadId: string): TeamMessageView[] {
        this.assertChannel(threadId);
        const thread = databaseService.getThreadWithMessages(threadId);
        if (!thread) return [];
        return thread.messages.map(m => this.toView(this.deps.enrich(m)));
    }

    toView(m: ChatMessage): TeamMessageView {
        const meta = (m.metadata || {}) as Record<string, unknown>;
        // Host-authored user messages carry no teamAuthor — that IS the organizer.
        const teamAuthor =
            m.message.role === 'user' && !meta.teamAuthor
                ? { memberId: svc.ORGANIZER_ID, name: this.deps.hostName(), avatar: this.deps.hostAvatar() }
                : meta.teamAuthor;
        return {
            id: m.id,
            threadId: m.threadId,
            role: m.message.role,
            parts: this.teamFileUrls(m.message.parts),
            timestamp: m.timestamp,
            metadata: { ...meta, teamAuthor },
        };
    }

    /**
     * Images are stored as `http://localhost:<hostPort>/api/gallery/cache/<name>`
     * — an address only the host machine can open. Every view hands out the
     * same relative `/api/team/files/<name>` instead; each client's own
     * loopback resolves it (host: straight from the cache, member: proxied
     * through the token). One shape for everybody, no per-client rewriting.
     */
    private teamFileUrls(parts: UIMessage['parts']): UIMessage['parts'] {
        if (!Array.isArray(parts)) return parts;
        let changed = false;
        const next = parts.map(part => {
            const p = part as { type?: string; url?: string; output?: { image_url?: string } };
            if (p?.type === 'file' && typeof p.url === 'string') {
                const name = this.deps.galleryFileName(p.url);
                if (!name) return part;
                changed = true;
                return { ...(part as object), url: `${TEAM_FILE_ROUTE}${encodeURIComponent(name)}` } as typeof part;
            }
            const imageUrl = p?.output && typeof p.output === 'object' ? p.output.image_url : undefined;
            if (typeof imageUrl === 'string') {
                const name = this.deps.galleryFileName(imageUrl);
                if (!name) return part;
                changed = true;
                return { ...(part as object), output: { ...p.output, image_url: `${TEAM_FILE_ROUTE}${encodeURIComponent(name)}` } } as typeof part;
            }
            return part;
        });
        return changed ? next : parts;
    }

    /**
     * Absolute path of a team file for serving, or null when `name` is not a
     * plain basename of a file some team channel message refers to. The
     * member listener calls this for every request; the organizer's private
     * images live in the same cache directory and must stay invisible.
     */
    teamFilePath(name: string): string | null {
        if (!name || name !== path.basename(name) || name.startsWith('.')) return null;
        if (!svc.isTeamFile(name)) return null;
        return this.deps.galleryFilePath(name);
    }

    // ------------------------------------------------------------ search

    /**
     * Full-text-ish search over every channel: case-insensitive substring on
     * the text parts, newest first. Team histories are small enough that a
     * scan is fine and keeps the results exactly consistent with the views.
     */
    search(query: string, limit = 50): Array<TeamMessageView & { channelName: string; channelKind: svc.TeamChannelKind }> {
        const q = query.trim().toLowerCase();
        if (!q) return [];
        const out: Array<TeamMessageView & { channelName: string; channelKind: svc.TeamChannelKind }> = [];
        for (const channel of svc.listChannels()) {
            const thread = databaseService.getThreadWithMessages(channel.threadId);
            if (!thread) continue;
            for (const m of thread.messages) {
                const text = (m.message.parts || [])
                    .map(p => (p?.type === 'text' && typeof (p as { text?: unknown }).text === 'string' ? (p as { text: string }).text : ''))
                    .join('\n');
                if (!text.toLowerCase().includes(q)) continue;
                out.push({
                    ...this.toView(this.deps.enrich(m)),
                    channelName: channel.kind === 'thread' ? thread.title : channel.name,
                    channelKind: channel.kind,
                });
            }
        }
        out.sort((a, b) => (a.timestamp < b.timestamp ? 1 : a.timestamp > b.timestamp ? -1 : 0));
        return out.slice(0, limit);
    }

    // ------------------------------------------------------------ submit

    /**
     * A member (or the organizer) posts to a channel: text, images, or both.
     * The message is durable the moment this returns; whether the team's Alma
     * answers is decided here and only here, from the organizer's policy.
     * `reason` tells the submitter why it did or didn't (e.g. rate-limited).
     */
    async submit(
        threadId: string,
        author: svc.TeamAuthor,
        input: {
            text: string;
            replyToSlotId?: string | null;
            quote?: string | null;
            askTeamAlma?: boolean;
            files?: TeamSubmitFile[];
            /** The author's IANA zone — "明天" in a post means tomorrow where they sat, on every machine that reads it. */
            timeZone?: string | null;
        }
    ): Promise<{ asked: boolean; steered: boolean; reason: svc.TeamAlmaVerdict['reason'] }> {
        const channel = this.assertChannel(threadId);
        if (channel.archivedAt) throw Object.assign(new Error('This channel is archived'), { status: 409 });
        const text = (input.text ?? '').trim();
        const files = this.checkFiles(input.files);
        if (!text && files.length === 0) throw Object.assign(new Error('Empty submission'), { status: 400 });
        if (text.length > 20_000) throw Object.assign(new Error('Submission too long'), { status: 413 });
        // A quote is the passage the reply points at — only meaningful with a
        // reply target, and never longer than something a person selected.
        const quote = typeof input.quote === 'string' ? input.quote.trim() : '';
        if (quote && !input.replyToSlotId) throw Object.assign(new Error('A quote needs a reply target'), { status: 400 });
        if (quote.length > MAX_TEAM_QUOTE_CHARS) throw Object.assign(new Error('Quote too long'), { status: 413 });

        const metadata: Record<string, unknown> = {
            source: 'team',
            teamAuthor: author,
            submittedAt: new Date().toISOString(),
        };
        if (input.replyToSlotId) metadata.replyToSlotId = input.replyToSlotId;
        if (quote) metadata.quote = quote;
        if (typeof input.timeZone === 'string' && input.timeZone) metadata.sentAtTimeZone = input.timeZone.slice(0, 100);

        const verdict = svc.decideTeamAlma({ text, askTeamAlma: input.askTeamAlma === true, author, threadId });
        svc.audit(author.memberId, 'channel.submit', { threadId, chars: text.length, files: files.length, ask: verdict.answer, reason: verdict.reason });

        const parts: UIMessage['parts'] = [
            ...(text ? [{ type: 'text' as const, text }] : []),
            ...files.map(f => ({ type: 'file' as const, mediaType: f.mediaType, url: f.url, filename: f.filename })),
        ];
        // Inline images go to the gallery cache here, before the row exists —
        // the same rule every other write path follows (see persistUIMessageImages).
        const uiMessage = { role: 'user' as const, parts: this.deps.persistInlineFiles({ id: 'pending', role: 'user', parts }).parts };
        if (!verdict.answer) {
            this.deps.appendMessage(threadId, { id: databaseService.generateId(), ...uiMessage }, metadata);
            return { asked: false, steered: false, reason: verdict.reason };
        }
        // The rate limit counts these rows — record before the answer starts so
        // a burst can't slip through while the first one is still streaming.
        svc.audit(author.memberId, 'alma.answer', { threadId, memberId: author.memberId, reason: verdict.reason });
        if (this.deps.isGenerating(threadId) && this.deps.steer(threadId, uiMessage, metadata)) {
            return { asked: true, steered: true, reason: verdict.reason };
        }
        // Fire-and-forget: the submitter gets its receipt now; the answer streams
        // to everyone over the WS like any other turn.
        this.deps.generate(threadId, uiMessage, metadata).catch(err => {
            console.error(`[Team] generation failed for channel ${threadId}:`, err instanceof Error ? err.message : err);
        });
        return { asked: true, steered: false, reason: verdict.reason };
    }

    /** Only images, only a few, only sizes the cache can hold; anything else is a 400 — never silently dropped. */
    private checkFiles(files: TeamSubmitFile[] | undefined): TeamSubmitFile[] {
        if (files === undefined || files === null) return [];
        if (!Array.isArray(files)) throw Object.assign(new Error('files must be an array'), { status: 400 });
        if (files.length > MAX_TEAM_FILES) throw Object.assign(new Error(`At most ${MAX_TEAM_FILES} images per post`), { status: 400 });
        return files.map(f => {
            if (!f || typeof f.url !== 'string' || typeof f.mediaType !== 'string') throw Object.assign(new Error('Bad file part'), { status: 400 });
            const mediaType = f.mediaType.toLowerCase();
            if (!mediaType.startsWith('image/')) throw Object.assign(new Error('Only images can be posted to a channel'), { status: 400 });
            const own = this.deps.galleryFileName(f.url);
            if (!own) {
                const payload = inlineBase64Payload(f.url);
                if (payload === null) throw Object.assign(new Error('Image must be a data: URL'), { status: 400 });
                if ((payload * 3) / 4 > MAX_TEAM_FILE_BYTES) throw Object.assign(new Error('Image too large'), { status: 413 });
            }
            const filename = typeof f.filename === 'string' ? f.filename.slice(0, 120) : undefined;
            return { url: f.url, mediaType, filename };
        });
    }

    // ------------------------------------------------------------ policy

    policy(): svc.TeamPolicy {
        return svc.getPolicy();
    }

    /** Organizer only (the loopback route enforces it). Members see the change live. */
    setPolicy(patch: Partial<Pick<svc.TeamPolicy, 'mode' | 'topics' | 'rate'>>): svc.TeamPolicy {
        const policy = svc.setPolicy(patch);
        this.fanOut('team_policy', policy);
        return policy;
    }

    // ------------------------------------------------------------ drafts

    private draft: TeamDraft | null = null;

    /**
     * Stage a draft for the person to confirm. Deliberately NOT part of the
     * host fan-out: a draft is a proposal on one machine, not a team event.
     */
    proposeDraft(input: { threadId: string; text: string; replyToSlotId?: string | null }): TeamDraft {
        const text = (input.text ?? '').trim();
        if (!input.threadId) throw Object.assign(new Error('threadId required'), { status: 400 });
        if (!text) throw Object.assign(new Error('Empty draft'), { status: 400 });
        if (text.length > 20_000) throw Object.assign(new Error('Draft too long'), { status: 413 });
        this.draft = { threadId: input.threadId, text, replyToSlotId: input.replyToSlotId || null, createdAt: new Date().toISOString() };
        this.deps.emitLocal(JSON.stringify({ type: 'team_draft', data: this.draft, timestamp: this.draft.createdAt, team: true }));
        return this.draft;
    }

    currentDraft(): TeamDraft | null {
        return this.draft;
    }

    clearDraft(): void {
        this.draft = null;
    }

    // ------------------------------------------------------------ events

    /**
     * Called from broadcastThreadSync for EVERY thread event. Only events on
     * team channels leave this method; everything else is dropped here — the
     * organizer's private threads never reach the member listener.
     */
    onThreadEvent(type: string, data: unknown): void {
        const d = data as { threadId?: string; id?: string } | null;
        // A shared thread the organizer deletes stops being a channel at the
        // same moment — members see it go rather than a row that 404s.
        if (type === 'thread_deleted') {
            const channel = d?.id ? svc.getChannel(d.id) : null;
            if (!channel) return;
            svc.unregisterChannel(channel.threadId, channel.kind);
            this.fanOut('team_channels_changed', { channels: this.channelsView() });
            return;
        }
        if (!FORWARDED_EVENTS.has(type)) return;
        const threadId = d?.threadId ?? (type === 'thread_generating' || type === 'thread_updated' ? d?.id : undefined);
        if (!threadId || !svc.isTeamChannel(threadId)) return;
        let payload: unknown = data;
        if ((type === 'message_added' || type === 'message_updated') && d && 'message' in (d as object)) {
            payload = this.toView(data as ChatMessage);
        }
        this.fanOut(type, payload);
        // A shared thread is listed under its title — a rename has to reach the rail too.
        if (type === 'thread_updated' && svc.getChannel(threadId)?.kind === 'thread') {
            this.fanOut('team_channels_changed', { channels: this.channelsView() });
        }
    }

    fanOut(type: string, data: unknown): void {
        const raw = JSON.stringify({ type, data, timestamp: new Date().toISOString(), team: true });
        this.host?.broadcast(raw);
        this.deps.emitLocal(raw);
    }
}
