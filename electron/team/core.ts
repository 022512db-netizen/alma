/**
 * 团队主机 core — the one object that knows both the host ledger and the
 * chat engine. The member listener (host.ts), the loopback routes (api.ts)
 * and the broadcast hook in server.ts all talk to this.
 *
 * Boundaries it enforces:
 *   - Members can only see / write threads listed in team_channels.
 *   - Every message a member submits is stored as a normal user message with
 *     `metadata.teamAuthor` — the author travels with the row, so the same
 *     message looks the same to every client (host UI, members, CLI).
 *   - Whether the team's Alma speaks is the organizer's policy (service.decideTeamAlma),
 *     applied here for members and organizer alike.
 *   - Nothing here reaches into a member's machine. Ever.
 */
import type { UIMessage } from 'ai';
import type { ChatMessage } from '../database-sqlite';
import { databaseService } from '../database-sqlite';
import * as svc from './service';
import { TeamHostListener } from './host';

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
    /** Broadcast to the host's own UI (`/ws/threads`) — used for host-side status changes. */
    broadcastLocal: (type: string, data: unknown) => void;
    /** Deliver a team envelope to this instance's own `/ws/team` subscribers. */
    emitLocal: (raw: string) => void;
}

/** Thread-sync event types that members are allowed to observe. */
const FORWARDED_EVENTS = new Set(['message_added', 'message_updated', 'message_deleted', 'thread_generating', 'thread_updated', 'generation_error']);

export class TeamCore {
    private host: TeamHostListener | null = null;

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
        this.host = new TeamHostListener(this, port);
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

    revokeMember(memberId: string): svc.TeamMember | null {
        const member = svc.revokeMember(memberId);
        if (member) {
            this.host?.disconnectMember(memberId);
            this.deps.broadcastLocal('team_status', this.hostStatus());
        }
        return member;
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

    channelsView(): Array<svc.TeamChannel & { generating: boolean; messageCount: number; lastMessageAt: string | null }> {
        return svc.listChannels().map(c => {
            const thread = databaseService.getThreadById(c.threadId);
            const active = Array.isArray(thread?.metadata?.activePath) ? (thread!.metadata.activePath as string[]) : [];
            return {
                ...c,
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
        const teamAuthor = m.message.role === 'user' && !meta.teamAuthor ? { memberId: svc.ORGANIZER_ID, name: this.deps.hostName() } : meta.teamAuthor;
        return {
            id: m.id,
            threadId: m.threadId,
            role: m.message.role,
            parts: m.message.parts,
            timestamp: m.timestamp,
            metadata: { ...meta, teamAuthor },
        };
    }

    // ------------------------------------------------------------ submit

    /**
     * A member (or the organizer) posts to a channel. Plain text only in P0.
     * The message is durable the moment this returns; whether the team's Alma
     * answers is decided here and only here, from the organizer's policy.
     * `reason` tells the submitter why it did or didn't (e.g. rate-limited).
     */
    async submit(
        threadId: string,
        author: svc.TeamAuthor,
        input: { text: string; replyToSlotId?: string | null; askTeamAlma?: boolean }
    ): Promise<{ asked: boolean; steered: boolean; reason: svc.TeamAlmaVerdict['reason'] }> {
        this.assertChannel(threadId);
        const text = (input.text ?? '').trim();
        if (!text) throw Object.assign(new Error('Empty submission'), { status: 400 });
        if (text.length > 20_000) throw Object.assign(new Error('Submission too long'), { status: 413 });

        const metadata: Record<string, unknown> = {
            source: 'team',
            teamAuthor: author,
            submittedAt: new Date().toISOString(),
        };
        if (input.replyToSlotId) metadata.replyToSlotId = input.replyToSlotId;

        const verdict = svc.decideTeamAlma({ text, askTeamAlma: input.askTeamAlma === true, author, threadId });
        svc.audit(author.memberId, 'channel.submit', { threadId, chars: text.length, ask: verdict.answer, reason: verdict.reason });

        const uiMessage = { role: 'user' as const, parts: [{ type: 'text' as const, text }] };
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
        if (!FORWARDED_EVENTS.has(type)) return;
        const d = data as { threadId?: string; id?: string } | null;
        const threadId = d?.threadId ?? (type === 'thread_generating' || type === 'thread_updated' ? d?.id : undefined);
        if (!threadId || !svc.isTeamChannel(threadId)) return;
        let payload: unknown = data;
        if ((type === 'message_added' || type === 'message_updated') && d && 'message' in (d as object)) {
            payload = this.toView(data as ChatMessage);
        }
        this.fanOut(type, payload);
    }

    fanOut(type: string, data: unknown): void {
        const raw = JSON.stringify({ type, data, timestamp: new Date().toISOString(), team: true });
        this.host?.broadcast(raw);
        this.deps.emitLocal(raw);
    }
}
