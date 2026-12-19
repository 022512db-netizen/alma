/**
 * 邮箱 Channel — IMAP in, SMTP out, single-operator by design.
 *
 * Each enabled account keeps one ImapFlow connection on INBOX using IDLE with
 * a periodic safety poll. New mail is parsed (mailparser), attachments land
 * on disk, and each message becomes an Inbox Item (原料仓) — deliberately NOT
 * a chat thread. Processing happens later, on demand, driven by the user's
 * @-references; replies/forwards are drafted onto the item and sent over SMTP
 * only after the user confirms.
 *
 * Boundary (P0): no assignees, no SLAs, no multi-user claiming — recipients
 * stay on plain email. Alma is the one operator's assistant, not a ticketing
 * system.
 */
import path from 'path';
import fs from 'fs';
import { app } from '../headless/electron-shim';
import { ImapFlow } from 'imapflow';
import { simpleParser, type AddressObject } from 'mailparser';
import nodemailer from 'nodemailer';
import { databaseService, type EmailAccount, type InboxItem } from '../database-sqlite';

export interface InboxAttachment {
    filename: string;
    path: string;
    size: number;
    mime: string;
}

export interface MailDraft {
    to: string[];
    cc?: string[];
    subject: string;
    body: string;
    inReplyTo?: string | null;
}

type BroadcastFn = (type: string, data: unknown) => void;

const RECONNECT_BASE_MS = 15_000;
const RECONNECT_MAX_MS = 5 * 60_000;
const SAFETY_POLL_MS = 5 * 60_000;
const MAX_BODY_CHARS = 200_000;
const SNIPPET_CHARS = 300;
const DEFAULT_UNREAD = 50;
const MAX_UNREAD = 500;

export interface UnreadResult {
    folder: string;
    unread: number; // unread messages in the folder
    ingested: number; // new inbox items from them
}

export interface MailFolder {
    path: string;
    messages?: number;
    unseen?: number;
}

function addressList(a: AddressObject | AddressObject[] | undefined): string[] {
    if (!a) return [];
    const objs = Array.isArray(a) ? a : [a];
    const out: string[] = [];
    for (const o of objs) {
        for (const v of o.value ?? []) {
            if (v.address) out.push(v.name ? `${v.name} <${v.address}>` : v.address);
        }
    }
    return out;
}

class EmailAccountRunner {
    private client: ImapFlow | null = null;
    private stopped = false;
    private reconnectDelay = RECONNECT_BASE_MS;
    private pollTimer: ReturnType<typeof setInterval> | null = null;
    private checking = false;

    constructor(
        public readonly accountId: string,
        private readonly broadcast: BroadcastFn
    ) {}

    start(): void {
        this.stopped = false;
        void this.connectLoop();
        this.pollTimer = setInterval(() => void this.checkNow().catch(() => {}), SAFETY_POLL_MS);
    }

    stop(): void {
        this.stopped = true;
        if (this.pollTimer) clearInterval(this.pollTimer);
        this.pollTimer = null;
        const c = this.client;
        this.client = null;
        if (c) c.logout().catch(() => c.close());
    }

    private account(): EmailAccount | undefined {
        return databaseService.getEmailAccountById(this.accountId);
    }

    private setStatus(status: 'connected' | 'error', error?: string): void {
        databaseService.updateEmailAccount(this.accountId, { status, statusError: error ?? null, lastCheckedAt: new Date().toISOString() });
        this.broadcast('email_account_status', { accountId: this.accountId, status, error: error ?? null });
    }

    private async connectLoop(): Promise<void> {
        while (!this.stopped) {
            const account = this.account();
            if (!account || !account.enabled) return;
            try {
                const client = new ImapFlow({
                    host: account.imapHost,
                    port: account.imapPort,
                    secure: account.imapSecure,
                    auth: { user: account.username, pass: account.password },
                    logger: false,
                });
                this.client = client;
                client.on('error', () => {
                    /* surfaced via the loop's catch on the next await */
                });
                await client.connect();
                await client.mailboxOpen('INBOX');
                this.reconnectDelay = RECONNECT_BASE_MS;
                this.setStatus('connected');
                await this.ingestNew(client);
                // IDLE until something happens, then ingest again.
                client.on('exists', () => void this.checkNow().catch(() => {}));
                await new Promise<void>(resolve => {
                    client.on('close', () => resolve());
                    client.on('error', () => resolve());
                });
                this.client = null;
            } catch (err) {
                this.client = null;
                if (this.stopped) return;
                this.setStatus('error', err instanceof Error ? err.message : String(err));
            }
            if (this.stopped) return;
            await new Promise(r => setTimeout(r, this.reconnectDelay));
            this.reconnectDelay = Math.min(this.reconnectDelay * 2, RECONNECT_MAX_MS);
        }
    }

    /** Fetch anything newer than the stored UID cursor. */
    async checkNow(): Promise<number> {
        if (this.checking) return 0;
        this.checking = true;
        try {
            const client = this.client;
            if (client?.usable) {
                return await this.ingestNew(client);
            }
            // No live connection — one-shot connect.
            const account = this.account();
            if (!account) return 0;
            const oneShot = new ImapFlow({
                host: account.imapHost,
                port: account.imapPort,
                secure: account.imapSecure,
                auth: { user: account.username, pass: account.password },
                logger: false,
            });
            try {
                await oneShot.connect();
                await oneShot.mailboxOpen('INBOX');
                const n = await this.ingestNew(oneShot);
                this.setStatus('connected');
                return n;
            } finally {
                oneShot.logout().catch(() => oneShot.close());
            }
        } finally {
            this.checking = false;
        }
    }

    private async ingestNew(client: ImapFlow): Promise<number> {
        const account = this.account();
        if (!account) return 0;
        const mailbox = client.mailbox;
        const uidValidity = mailbox && typeof mailbox === 'object' ? String(mailbox.uidValidity ?? '') : '';
        let sinceUid = account.lastUid;
        if (uidValidity && account.uidValidity && uidValidity !== account.uidValidity) {
            // Mailbox was rebuilt server-side — UIDs restarted. Reset the cursor
            // to the current end so we don't re-ingest the whole mailbox.
            sinceUid = 0;
        }
        if (sinceUid === 0) {
            // First sync (or reset): start from the end — email history is not
            // raw material until the user is connected; only NEW mail flows in.
            const status = await client.status('INBOX', { uidNext: true });
            const next = Number(status.uidNext ?? 1);
            databaseService.updateEmailAccount(this.accountId, {
                lastUid: Math.max(0, next - 1),
                uidValidity: uidValidity || null,
                lastCheckedAt: new Date().toISOString(),
            });
            return 0;
        }

        let maxSeen = sinceUid;
        let ingested = 0;
        const arrived: NewMail[] = [];
        for await (const msg of client.fetch(`${sinceUid + 1}:*`, { uid: true, source: true }, { uid: true })) {
            if (msg.uid <= sinceUid) continue; // some servers echo the anchor
            maxSeen = Math.max(maxSeen, msg.uid);
            try {
                if (msg.source) {
                    const item = await this.storeMessage(account, msg.uid, msg.source);
                    if (item) arrived.push({ from: item.fromAddr, subject: item.subject });
                    ingested++;
                }
            } catch (err) {
                console.error(`[Email] Failed to ingest uid ${msg.uid} for ${account.name}:`, err);
            }
        }
        if (maxSeen > sinceUid || uidValidity !== (account.uidValidity ?? '')) {
            databaseService.updateEmailAccount(this.accountId, {
                lastUid: maxSeen,
                uidValidity: uidValidity || null,
                lastCheckedAt: new Date().toISOString(),
            });
        }
        if (arrived.length > 0 && account.notify) notifyNewMail(account, arrived);
        // desktop-native: one frame per ingest batch, so the native app's
        // new-mail notification has Electron's batch boundary.
        if (arrived.length > 0)
            this.broadcast('inbox_mail_batch', { accountId: account.id, accountName: account.name, notify: Boolean(account.notify), mails: arrived });
        return ingested;
    }

    private connect(account: EmailAccount): ImapFlow {
        return new ImapFlow({
            host: account.imapHost,
            port: account.imapPort,
            secure: account.imapSecure,
            auth: { user: account.username, pass: account.password },
            logger: false,
        });
    }

    /**
     * Mail already waiting unread in a folder (INBOX by default), pulled on
     * request (`alma mail unread`): the runner itself follows only INBOX, and
     * only mail that arrives after the account was connected (Discord:
     * tangcuyu). Read-only, never marks anything seen; the newest `limit`.
     * Backfilled items are not routed to the main conversation as new mail.
     */
    async unread(folder = 'INBOX', limit = DEFAULT_UNREAD): Promise<UnreadResult> {
        const account = this.account();
        const res: UnreadResult = { folder, unread: 0, ingested: 0 };
        if (!account) return res;
        const n = Math.min(limit > 0 ? limit : DEFAULT_UNREAD, MAX_UNREAD);
        const client = this.connect(account);
        try {
            await client.connect();
            try {
                await client.mailboxOpen(folder, { readOnly: true });
            } catch (err) {
                throw new Error(`open folder "${folder}": ${err instanceof Error ? err.message : String(err)} (alma mail folders lists them)`);
            }
            const found = (await client.search({ seen: false }, { uid: true })) || [];
            const uids = [...found].sort((a, b) => a - b);
            res.unread = uids.length;
            const take = uids.slice(-n);
            if (take.length === 0) return res;
            const inbox = folder.toUpperCase() === 'INBOX';
            for await (const msg of client.fetch(take.join(','), { uid: true, source: true }, { uid: true })) {
                if (!msg.source) continue;
                const dir = inbox ? undefined : `${folder.replace(/[/\\.:]/g, '_')}-${msg.uid}`;
                if (await this.storeMessage(account, msg.uid, msg.source, { dir, backfill: true })) res.ingested++;
            }
            return res;
        } finally {
            client.logout().catch(() => client.close());
        }
    }

    /** The account's selectable mailboxes with their message and unread counts. */
    async folders(): Promise<MailFolder[]> {
        const account = this.account();
        if (!account) return [];
        const client = this.connect(account);
        try {
            await client.connect();
            const list = await client.list({ statusQuery: { messages: true, unseen: true } });
            return list
                .filter(f => !f.flags?.has('\\Noselect') && !f.flags?.has('\\NonExistent'))
                .map(f => ({ path: f.path, messages: f.status?.messages, unseen: f.status?.unseen }));
        } finally {
            client.logout().catch(() => client.close());
        }
    }

    /** Returns the new inbox item, or null when this message was already ingested. */
    private async storeMessage(account: EmailAccount, uid: number, source: Buffer, opt: { dir?: string; backfill?: boolean } = {}): Promise<InboxItem | null> {
        const parsed = await simpleParser(source);
        const messageId = parsed.messageId ?? `uid-${uid}@${account.imapHost}`;
        if (databaseService.hasInboxItemByMessageId(account.id, messageId)) return null;

        // Attachments to disk: userData/email-attachments/<account>/<uid>/
        const attachments: InboxAttachment[] = [];
        if (parsed.attachments?.length) {
            const dir = path.join(app.getPath('userData'), 'email-attachments', account.id, opt.dir || String(uid));
            await fs.promises.mkdir(dir, { recursive: true });
            for (const [i, att] of parsed.attachments.entries()) {
                const safeName = (att.filename || `attachment-${i + 1}`).replace(/[/\\]/g, '_');
                const filePath = path.join(dir, safeName);
                await fs.promises.writeFile(filePath, att.content);
                attachments.push({
                    filename: safeName,
                    path: filePath,
                    size: att.size ?? att.content.length,
                    mime: att.contentType || 'application/octet-stream',
                });
            }
        }

        const bodyText = (parsed.text || '').slice(0, MAX_BODY_CHARS);
        const item = databaseService.createInboxItem({
            accountId: account.id,
            uid,
            messageId,
            subject: parsed.subject ?? '(no subject)',
            fromAddr: addressList(parsed.from)[0] ?? null,
            toAddrs: JSON.stringify(addressList(parsed.to)),
            ccAddrs: JSON.stringify(addressList(parsed.cc)),
            date: parsed.date ? parsed.date.toISOString() : new Date().toISOString(),
            snippet: bodyText.replace(/\s+/g, ' ').trim().slice(0, SNIPPET_CHARS),
            bodyText,
            bodyHtml: typeof parsed.html === 'string' ? parsed.html.slice(0, MAX_BODY_CHARS) : null,
            attachments: JSON.stringify(attachments),
            status: 'pending',
        });
        this.broadcast('inbox_item_new', {
            id: item.id,
            accountId: account.id,
            accountName: account.name,
            subject: item.subject,
            from: item.fromAddr,
            attachmentCount: attachments.length,
            ...(opt.backfill ? { backfill: true } : {}),
        });
        return item;
    }
}

export interface NewMail {
    from: string | null;
    subject: string | null;
}

/** `Name <addr>` → `Name`; a bare address stays as is. */
function senderName(from: string | null): string {
    if (!from) return '';
    const m = /^(.*?)\s*<[^>]+>$/.exec(from);
    return (m?.[1] || from).replace(/^"|"$/g, '').trim();
}

/**
 * Notification copy for one ingest batch: the sender and subject for a single
 * mail, a count for several (a reconnect after a night offline delivers them
 * together, and a toast per mail would bury the screen).
 */
export function newMailNotificationCopy(locale: string, accountName: string, mails: NewMail[]): { title: string; message: string; cta: string } {
    const lang = locale.toLowerCase().startsWith('zh') ? 'zh' : locale.toLowerCase().startsWith('ja') ? 'ja' : 'en';
    const cta = { zh: '在设置中查看', ja: '設定で表示', en: 'View in Settings' }[lang];
    if (mails.length === 1) {
        const [mail] = mails;
        const noSubject = { zh: '(无主题)', ja: '(件名なし)', en: '(no subject)' }[lang];
        const from = senderName(mail.from);
        return {
            title: accountName,
            message: from ? `${from}: ${mail.subject || noSubject}` : mail.subject || noSubject,
            cta,
        };
    }
    const latest = senderName(mails[mails.length - 1].from);
    const count = mails.length;
    const message = {
        zh: `${count} 封新邮件${latest ? `，最新来自 ${latest}` : ''}`,
        ja: `新着メール ${count} 件${latest ? `(最新: ${latest})` : ''}`,
        en: `${count} new emails${latest ? `, latest from ${latest}` : ''}`,
    }[lang];
    return { title: accountName, message, cta };
}

/**
 * The fields storeMessage reads from simpleParser, as JSON for the Go server
 * (go-bridge(email), server-go/PLAN.md "B15"): it parses the mail its own
 * parser does not cover here. A throw (simpleParser, or toISOString on an
 * invalid date) is `{error}`.
 */
export async function parseMailForGo(source: Buffer): Promise<Record<string, unknown>> {
    try {
        const parsed = await simpleParser(source);
        return {
            messageId: parsed.messageId ?? null,
            subject: parsed.subject ?? null,
            from: addressList(parsed.from),
            to: addressList(parsed.to),
            cc: addressList(parsed.cc),
            date: parsed.date ? parsed.date.toISOString() : null,
            text: parsed.text || '',
            html: typeof parsed.html === 'string' ? parsed.html : null,
            attachments: (parsed.attachments ?? []).map(att => ({
                filename: att.filename ?? null,
                contentType: att.contentType ?? null,
                size: att.size ?? null,
                content: att.content.toString('base64'),
            })),
        };
    } catch (err) {
        return { error: err instanceof Error ? err.message : String(err) };
    }
}

/** Tell the user new mail is waiting: a mailbox left to Alma is otherwise silent until someone opens Settings. */
export function notifyNewMail(_account: Pick<EmailAccount, 'name'>, _mails: NewMail[]): void {
    // Desktop native (MyGo) & mobile clients receive new mail via the inbox_mail_batch / inbox_item_new broadcast.
}

/** POST an op to the Go server's email bridge (`/__alma_go/email-node`). */
export type GoEmailPost = (
    body: { op: 'sync' } | { op: 'check'; accountId: string } | { op: 'unread'; accountId: string; folder: string; limit: number } | { op: 'folders'; accountId: string }
) => Promise<any>;

class EmailChannelManager {
    private runners = new Map<string, EmailAccountRunner>();
    private broadcast: BroadcastFn = () => {};
    private goPost: GoEmailPost | null = null;

    /**
     * go-bridge(email): the Go server runs the IMAP runners (server-go/PLAN.md
     * "B15"). This process then starts none; sync and check go to Go, and
     * testAccount / send stay here for the routes Go leaves to Node.
     */
    useGoServer(post: GoEmailPost): void {
        this.goPost = post;
    }

    /**
     * Register the broadcast channel. Deliberately does NOT start runners: this
     * runs during route setup, which happens in the APIServer constructor --
     * before `start()` opens the database. Calling syncRunners() here threw
     * "Database not initialized" on every single launch, and because the throw
     * was swallowed by the caller's try/catch, enabled email accounts silently
     * never began polling until some later request happened to call syncRunners()
     * itself. Call `startRunners()` once the database is up.
     */
    initialize(broadcast: BroadcastFn): void {
        this.broadcast = broadcast;
    }

    /** Begin polling enabled accounts. Safe to call once the database is ready. */
    startRunners(): void {
        this.syncRunners();
    }

    /** Reconcile runners with the enabled accounts in the DB. */
    syncRunners(): void {
        if (this.goPost) {
            void this.goPost({ op: 'sync' }).catch(err => console.error('[Email] Go runner sync failed:', err));
            return;
        }
        const accounts = databaseService.getAllEmailAccounts();
        const want = new Set(accounts.filter(a => a.enabled).map(a => a.id));
        for (const [id, runner] of this.runners) {
            if (!want.has(id)) {
                runner.stop();
                this.runners.delete(id);
            }
        }
        for (const id of want) {
            if (!this.runners.has(id)) {
                const runner = new EmailAccountRunner(id, (type, data) => this.broadcast(type, data));
                this.runners.set(id, runner);
                runner.start();
            }
        }
    }

    async checkNow(accountId: string): Promise<number> {
        if (this.goPost) {
            const res = await this.goPost({ op: 'check', accountId });
            if (res && typeof res.error === 'string') throw new Error(res.error);
            return Number(res?.ingested ?? 0);
        }
        const runner = this.runners.get(accountId);
        if (runner) return runner.checkNow();
        // Disabled account: still allow a manual one-off check.
        const temp = new EmailAccountRunner(accountId, (type, data) => this.broadcast(type, data));
        return temp.checkNow();
    }

    async unread(accountId: string, folder = 'INBOX', limit = DEFAULT_UNREAD): Promise<UnreadResult> {
        if (this.goPost) {
            const res = await this.goPost({ op: 'unread', accountId, folder, limit });
            if (res && typeof res.error === 'string') throw new Error(res.error);
            return { folder: String(res?.folder ?? folder), unread: Number(res?.unread ?? 0), ingested: Number(res?.ingested ?? 0) };
        }
        return new EmailAccountRunner(accountId, (type, data) => this.broadcast(type, data)).unread(folder, limit);
    }

    async folders(accountId: string): Promise<MailFolder[]> {
        if (this.goPost) {
            const res = await this.goPost({ op: 'folders', accountId });
            if (res && typeof res.error === 'string') throw new Error(res.error);
            return Array.isArray(res?.folders) ? res.folders : [];
        }
        return new EmailAccountRunner(accountId, (type, data) => this.broadcast(type, data)).folders();
    }

    stopAll(): void {
        for (const runner of this.runners.values()) runner.stop();
        this.runners.clear();
    }

    /** Verify IMAP + SMTP credentials without persisting anything. */
    async testAccount(
        input: Pick<EmailAccount, 'imapHost' | 'imapPort' | 'imapSecure' | 'smtpHost' | 'smtpPort' | 'smtpSecure' | 'username' | 'password'>
    ): Promise<{ imap: boolean; smtp: boolean; error?: string }> {
        const result = { imap: false, smtp: false, error: undefined as string | undefined };
        try {
            const client = new ImapFlow({
                host: input.imapHost,
                port: input.imapPort,
                secure: input.imapSecure,
                auth: { user: input.username, pass: input.password },
                logger: false,
            });
            await client.connect();
            result.imap = true;
            client.logout().catch(() => client.close());
        } catch (err) {
            result.error = `IMAP: ${err instanceof Error ? err.message : String(err)}`;
        }
        try {
            const transporter = nodemailer.createTransport({
                host: input.smtpHost,
                port: input.smtpPort,
                secure: input.smtpSecure,
                auth: { user: input.username, pass: input.password },
            });
            await transporter.verify();
            result.smtp = true;
        } catch (err) {
            const msg = `SMTP: ${err instanceof Error ? err.message : String(err)}`;
            result.error = result.error ? `${result.error}; ${msg}` : msg;
        }
        return result;
    }

    /** Send a confirmed draft (or an explicit send request) over the account's SMTP. */
    async send(accountId: string, draft: MailDraft): Promise<{ messageId: string }> {
        const account = databaseService.getEmailAccountById(accountId);
        if (!account) throw new Error('Email account not found');
        const transporter = nodemailer.createTransport({
            host: account.smtpHost,
            port: account.smtpPort,
            secure: account.smtpSecure,
            auth: { user: account.username, pass: account.password },
        });
        const info = await transporter.sendMail({
            from: account.email,
            to: draft.to.join(', '),
            cc: draft.cc?.length ? draft.cc.join(', ') : undefined,
            subject: draft.subject,
            text: draft.body,
            inReplyTo: draft.inReplyTo || undefined,
            references: draft.inReplyTo || undefined,
        });
        return { messageId: info.messageId };
    }
}

export const emailChannelManager = new EmailChannelManager();

export function parseInboxAttachments(item: InboxItem): InboxAttachment[] {
    try {
        const parsed = item.attachments ? JSON.parse(item.attachments) : [];
        return Array.isArray(parsed) ? parsed : [];
    } catch {
        return [];
    }
}

export function parseInboxDraft(item: InboxItem): MailDraft | null {
    try {
        const parsed = item.draft ? JSON.parse(item.draft) : null;
        if (!parsed || !Array.isArray(parsed.to) || typeof parsed.subject !== 'string' || typeof parsed.body !== 'string') return null;
        return parsed as MailDraft;
    } catch {
        return null;
    }
}
