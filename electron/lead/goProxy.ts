/**
 * G159: leads on Go. With ALMA_GO_LEADS=1 the Go server keeps the leads
 * (server-go/internal/lead) and this process builds no LeadService. What
 * Node still needs of a lead (prepareTurn's lead context, the Bash gate,
 * legion's calls) it asks Go for at /__alma_go/lead-node; what has to
 * answer at once (isLeadThread, legion's leadStatus) is read from Go's
 * leads.json or the last answer.
 *
 * Every call waits for the lead starts asked before it, so a lead legion
 * started is a lead before the turn or message that follows it is looked
 * at. Nothing else waits on another call: Go's tell and spawn send to a
 * chat, and that turn's prepareTurn asks here for its context.
 */
import fs from 'node:fs';
import { almaRef } from './core';
import { isChildRefIn } from './notifyMute';

export type LeadNodeOp = (body: Record<string, unknown>) => Promise<{ value?: unknown; error?: { status?: number; message?: string } }>;

export class LeadGoError extends Error {
    constructor(
        readonly status: number,
        message: string
    ) {
        super(message);
    }
}

type LegionStatus = { children: { ref: string; n: number; title: string; state: string; lastReply: string | null }[] } | null;

/** What legion asks of the leads, on Go or here. */
export interface LeadApi {
    startLead(b: { ref: string; goal: string; title?: string; self?: boolean }): { ref: string; title: string };
    leadStatus(ref: string): LegionStatus;
    leadSpawn(b: Record<string, unknown>): Promise<{ ref: string; n: number; title: string; state: string }>;
    leadSend(b: { lead: string; child: string; text: string }): Promise<unknown>;
    tell(ref: string, text: string): Promise<boolean>;
}

export class GoLeadProxy implements LeadApi {
    private starts: Promise<unknown> = Promise.resolve();
    private fileAt = -1;
    private active = new Set<string>();
    private childrenByLead = new Map<string, string[]>();
    /** Leads started from here whose store write Go has not answered yet. */
    private started = new Set<string>();
    private statuses = new Map<string, LegionStatus>();
    private almaChildIds = new Set<string>();
    private leadsRaw: unknown = null;

    constructor(
        private readonly file: string,
        private readonly op: LeadNodeOp
    ) {}

    /** One call to Go, after the lead starts asked before it. */
    private call(body: Record<string, unknown>): Promise<unknown> {
        const run = this.starts.then(async () => {
            const r = await this.op(body);
            if (r?.error) throw new LeadGoError(r.error.status ?? 500, r.error.message ?? 'lead call failed');
            return r?.value;
        });
        if (body.op === 'start') this.starts = run.catch(() => undefined);
        return run;
    }

    /** The active leads and Alma child links in Go's store, read again when it changes. */
    private syncStore(): void {
        let mtime = 0;
        try {
            mtime = fs.statSync(this.file).mtimeMs;
        } catch {
            mtime = 0;
        }
        if (mtime !== this.fileAt) {
            this.fileAt = mtime;
            const next = new Set<string>();
            const nextChildren = new Map<string, string[]>();
            const nextAlmaChildren = new Set<string>();
            try {
                const leads = (
                    JSON.parse(fs.readFileSync(this.file, 'utf8')) as {
                        leads?: Record<string, { active?: unknown; children?: { ref?: unknown }[] }>;
                    }
                )?.leads;
                this.leadsRaw = leads ?? null;
                if (leads && typeof leads === 'object') {
                    for (const [ref, l] of Object.entries(leads)) {
                        if (l?.active === true) next.add(ref);
                        if (Array.isArray(l?.children)) {
                            const lid = ref.startsWith('alma:') ? ref.slice('alma:'.length) : '';
                            const kids: string[] = [];
                            for (const c of l.children) {
                                if (typeof c?.ref === 'string' && c.ref.startsWith('alma:')) {
                                    const cid = c.ref.slice('alma:'.length);
                                    if (cid && cid !== lid) {
                                        nextAlmaChildren.add(cid);
                                        if (lid) kids.push(cid);
                                    }
                                }
                            }
                            if (lid && kids.length) nextChildren.set(lid, kids);
                        }
                    }
                }
            } catch {
                /* no store yet */
                this.leadsRaw = null;
            }
            this.active = next;
            this.childrenByLead = nextChildren;
            this.almaChildIds = nextAlmaChildren;
        }
    }

    private activeRefs(): Set<string> {
        this.syncStore();
        return this.active;
    }

    almaChildren(leadThreadId: string): string[] {
        this.syncStore();
        return this.childrenByLead.get(leadThreadId) ?? [];
    }

    isAlmaChild(threadId: string): boolean {
        if (!threadId) return false;
        this.syncStore();
        return this.almaChildIds.has(threadId);
    }

    /** Whether ref (alma:… or herdr:…) is any lead's child (notifyMute.ts). */
    isChildRef(ref: string): boolean {
        this.syncStore();
        return isChildRefIn(this.leadsRaw, ref);
    }

    attachChild(leadRef: string, childRef: string): Promise<unknown> {
        return this.call({ op: 'attach', body: { lead: leadRef, child: childRef } });
    }

    isLeadThread(threadId: string): boolean {
        const ref = almaRef(threadId);
        return this.started.has(ref) || this.activeRefs().has(ref);
    }

    /** The lead's standing instructions for its next turn, or null. */
    async contextFor(threadId: string): Promise<string | null> {
        if (!this.isLeadThread(threadId)) return null;
        const v = await this.call({ op: 'context', threadId });
        return typeof v === 'string' ? v : null;
    }

    /** LeadService.startLead, answered at once as legion needs it; Go's answer follows. */
    startLead(b: { ref: string; goal: string; title?: string; self?: boolean }): { ref: string; title: string } {
        const ref = String(b.ref ?? '').trim();
        if (ref.startsWith('alma:')) this.started.add(ref);
        this.call({ op: 'start', body: b })
            .catch(err => console.warn('[Lead] start on Go failed:', err instanceof Error ? err.message : err))
            .finally(() => this.started.delete(ref));
        return { ref, title: b.title ?? '' };
    }

    /** The lead's threads as last read; a fresh read follows. */
    leadStatus(ref: string): LegionStatus {
        this.call({ op: 'status', body: { ref } })
            .then(v => this.statuses.set(ref, (v as LegionStatus) ?? null))
            .catch(() => this.statuses.set(ref, null));
        return this.statuses.get(ref) ?? null;
    }

    leadSpawn(b: Record<string, unknown>): Promise<{ ref: string; n: number; title: string; state: string }> {
        return this.call({ op: 'spawn', body: b }) as Promise<{ ref: string; n: number; title: string; state: string }>;
    }

    leadSend(b: { lead: string; child: string; text: string }): Promise<unknown> {
        return this.call({ op: 'send', body: b });
    }

    async tell(ref: string, text: string): Promise<boolean> {
        return (await this.call({ op: 'tell', ref, text })) === true;
    }
}
