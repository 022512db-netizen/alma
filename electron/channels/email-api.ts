/**
 * 邮箱 Channel HTTP surface.
 *
 * Accounts CRUD + connectivity test, inbox item listing/detail/status/draft,
 * and the confirm-gated send. Sending is the outward-facing side effect: the
 * model may WRITE a draft (alma mail draft), but actually sending requires the
 * user — the UI confirm button (or their own non-tool CLI) posts /send.
 * `alma mail send` refuses under ALMA_TOOL_CALL_ID (same collar as workspace
 * pins), so a conversation cannot mail people on its own.
 */
import fs from 'fs';
import type { Application, Request, Response } from 'express';
import { databaseService } from '../database-sqlite';
import { emailChannelManager, notifyNewMail, parseInboxAttachments, parseInboxDraft, parseMailForGo, type MailDraft, type NewMail } from './email-manager';

function accountPublic(a: ReturnType<typeof databaseService.getAllEmailAccounts>[number]) {
    // Never ship the password back to any client.
    const { password: _password, ...rest } = a;
    return rest;
}

function normalizeAddressList(raw: unknown): string[] {
    if (typeof raw === 'string') {
        return raw
            .split(/[,;]/)
            .map(s => s.trim())
            .filter(Boolean);
    }
    if (Array.isArray(raw)) return raw.filter((x): x is string => typeof x === 'string' && !!x.trim()).map(s => s.trim());
    return [];
}

function draftFromBody(body: Record<string, unknown>): MailDraft | { error: string } {
    const to = normalizeAddressList(body.to);
    if (to.length === 0) return { error: 'draft needs at least one recipient (to)' };
    const subject = typeof body.subject === 'string' ? body.subject : '';
    if (!subject.trim()) return { error: 'draft needs a subject' };
    const text = typeof body.body === 'string' ? body.body : '';
    if (!text.trim()) return { error: 'draft needs a body' };
    return {
        to,
        cc: normalizeAddressList(body.cc),
        subject,
        body: text,
        inReplyTo: typeof body.inReplyTo === 'string' ? body.inReplyTo : null,
    };
}

export interface EmailGoBridgeDeps {
    parse: (source: Buffer) => Promise<Record<string, unknown>>;
    notify: (account: { name: string }, mails: NewMail[]) => void;
}

/**
 * go-bridge(email): the Go server wrote an email account row (POST/PUT/DELETE
 * /api/email/accounts); start and stop the IMAP runners as after this
 * process's own write (server-go/PLAN.md "B13"). When Go runs the runners
 * ("B15"), /__alma_go/email parses the mail Go's parser leaves to mailparser
 * and shows the new-mail notification.
 */
export function registerEmailGoBridge(
    app: Application,
    authorized: (req: Request) => boolean,
    manager: Pick<typeof emailChannelManager, 'syncRunners'> = emailChannelManager,
    deps: EmailGoBridgeDeps = { parse: parseMailForGo, notify: notifyNewMail }
): void {
    app.post('/__alma_go/email', async (req: Request, res: Response) => {
        if (!authorized(req)) return res.status(403).end();
        const b = req.body ?? {};
        try {
            if (b.op === 'parse' && typeof b.path === 'string') {
                return res.json(await deps.parse(await fs.promises.readFile(b.path)));
            }
            if (b.op === 'notify' && typeof b.accountName === 'string' && Array.isArray(b.mails)) {
                deps.notify({ name: b.accountName }, b.mails);
                return res.json({ ok: true });
            }
            res.status(400).json({ error: 'unknown op' });
        } catch (e) {
            res.status(500).json({ error: e instanceof Error ? e.message : String(e) });
        }
    });
    app.post('/__alma_go/email-sync', (req: Request, res: Response) => {
        if (!authorized(req)) return res.status(403).end();
        try {
            manager.syncRunners();
            res.json({ ok: true });
        } catch (e) {
            res.status(500).json({ error: e instanceof Error ? e.message : String(e) });
        }
    });
}

export function registerEmailRoutes(app: Application, broadcast: (type: string, data: unknown) => void): void {
    // ---- Accounts ----
    app.get('/api/email/accounts', (_req: Request, res: Response) => {
        const counts = databaseService.getInboxPendingCounts();
        res.json(databaseService.getAllEmailAccounts().map(a => ({ ...accountPublic(a), pendingCount: counts[a.id] ?? 0 })));
    });

    app.post('/api/email/accounts', (req: Request, res: Response) => {
        const b = req.body ?? {};
        for (const field of ['email', 'imapHost', 'smtpHost', 'username', 'password']) {
            if (typeof b[field] !== 'string' || !b[field].trim()) {
                return res.status(400).json({ error: `${field} is required` });
            }
        }
        const account = databaseService.createEmailAccount({
            name: typeof b.name === 'string' && b.name.trim() ? b.name.trim() : b.email.trim(),
            email: b.email.trim(),
            imapHost: b.imapHost.trim(),
            imapPort: Number(b.imapPort) || 993,
            imapSecure: b.imapSecure !== false,
            smtpHost: b.smtpHost.trim(),
            smtpPort: Number(b.smtpPort) || 465,
            smtpSecure: b.smtpSecure !== false,
            username: b.username.trim(),
            password: b.password,
            enabled: b.enabled !== false,
        });
        emailChannelManager.syncRunners();
        res.json(accountPublic(account));
    });

    app.put('/api/email/accounts/:id', (req: Request, res: Response) => {
        const updates = { ...req.body };
        delete updates.id;
        delete updates.createdAt;
        delete updates.lastUid;
        delete updates.uidValidity;
        if (typeof updates.password === 'string' && !updates.password) delete updates.password;
        const account = databaseService.updateEmailAccount(req.params.id, updates);
        if (!account) return res.status(404).json({ error: 'Account not found' });
        emailChannelManager.syncRunners();
        res.json(accountPublic(account));
    });

    app.delete('/api/email/accounts/:id', (req: Request, res: Response) => {
        const ok = databaseService.deleteEmailAccount(req.params.id);
        emailChannelManager.syncRunners();
        if (!ok) return res.status(404).json({ error: 'Account not found' });
        res.json({ success: true });
    });

    app.post('/api/email/accounts/test', async (req: Request, res: Response) => {
        const b = req.body ?? {};
        // Testing an existing account without retyping the password.
        if (b.accountId && !b.password) {
            const existing = databaseService.getEmailAccountById(b.accountId);
            if (existing) Object.assign(b, { password: existing.password, username: b.username || existing.username });
        }
        try {
            const result = await emailChannelManager.testAccount({
                imapHost: String(b.imapHost || ''),
                imapPort: Number(b.imapPort) || 993,
                imapSecure: b.imapSecure !== false,
                smtpHost: String(b.smtpHost || ''),
                smtpPort: Number(b.smtpPort) || 465,
                smtpSecure: b.smtpSecure !== false,
                username: String(b.username || ''),
                password: String(b.password || ''),
            });
            res.json(result);
        } catch (err) {
            res.status(500).json({ imap: false, smtp: false, error: err instanceof Error ? err.message : String(err) });
        }
    });

    app.post('/api/email/accounts/:id/check', async (req: Request, res: Response) => {
        try {
            const ingested = await emailChannelManager.checkNow(req.params.id);
            res.json({ ingested });
        } catch (err) {
            res.status(500).json({ error: err instanceof Error ? err.message : String(err) });
        }
    });

    // Mail already waiting unread (INBOX or another folder), pulled on request.
    app.post('/api/email/accounts/:id/unread', async (req: Request, res: Response) => {
        try {
            const folder = typeof req.body?.folder === 'string' && req.body.folder.trim() ? req.body.folder.trim() : 'INBOX';
            const limit = Number(req.body?.limit) || 0;
            res.json(await emailChannelManager.unread(req.params.id, folder, limit));
        } catch (err) {
            res.status(500).json({ error: err instanceof Error ? err.message : String(err) });
        }
    });

    app.get('/api/email/accounts/:id/folders', async (req: Request, res: Response) => {
        try {
            res.json(await emailChannelManager.folders(req.params.id));
        } catch (err) {
            res.status(500).json({ error: err instanceof Error ? err.message : String(err) });
        }
    });

    // ---- Inbox items ----
    app.get('/api/email/inbox', (req: Request, res: Response) => {
        const status = req.query.status as 'pending' | 'dismissed' | 'done' | undefined;
        const items = databaseService.getInboxItems({
            accountId: typeof req.query.accountId === 'string' ? req.query.accountId : undefined,
            status: status && ['pending', 'dismissed', 'done'].includes(status) ? status : undefined,
            limit: Number(req.query.limit) || 50,
        });
        res.json(
            items.map(item => ({
                id: item.id,
                accountId: item.accountId,
                subject: item.subject,
                from: item.fromAddr,
                date: item.date,
                snippet: item.snippet,
                status: item.status,
                hasDraft: !!parseInboxDraft(item),
                sentAt: item.sentAt,
                attachmentCount: parseInboxAttachments(item).length,
            }))
        );
    });

    app.get('/api/email/inbox/:id', (req: Request, res: Response) => {
        const item = databaseService.getInboxItemById(req.params.id);
        if (!item) return res.status(404).json({ error: 'Inbox item not found' });
        res.json({
            ...item,
            toAddrs: JSON.parse(item.toAddrs || '[]'),
            ccAddrs: JSON.parse(item.ccAddrs || '[]'),
            attachments: parseInboxAttachments(item),
            draft: parseInboxDraft(item),
        });
    });

    app.put('/api/email/inbox/:id/status', (req: Request, res: Response) => {
        const status = req.body?.status;
        if (!['pending', 'dismissed', 'done'].includes(status)) {
            return res.status(400).json({ error: 'status must be pending|dismissed|done' });
        }
        const item = databaseService.updateInboxItem(req.params.id, { status });
        if (!item) return res.status(404).json({ error: 'Inbox item not found' });
        broadcast('inbox_item_updated', { id: item.id, status: item.status });
        res.json({ id: item.id, status: item.status });
    });

    app.put('/api/email/inbox/:id/draft', (req: Request, res: Response) => {
        const existing = databaseService.getInboxItemById(req.params.id);
        if (!existing) return res.status(404).json({ error: 'Inbox item not found' });
        if (req.body?.draft === null) {
            databaseService.updateInboxItem(req.params.id, { draft: null });
            broadcast('inbox_item_updated', { id: req.params.id, draft: null });
            return res.json({ id: req.params.id, draft: null });
        }
        const draft = draftFromBody(req.body ?? {});
        if ('error' in draft) return res.status(400).json({ error: draft.error });
        databaseService.updateInboxItem(req.params.id, { draft: JSON.stringify(draft) });
        broadcast('inbox_item_updated', { id: req.params.id, hasDraft: true });
        res.json({ id: req.params.id, draft });
    });

    // Send the stored draft. This is the user-confirmation choke point: the
    // UI button and the user's own CLI land here; model tool calls never do
    // (the CLI refuses under ALMA_TOOL_CALL_ID before reaching the API).
    app.post('/api/email/inbox/:id/send', async (req: Request, res: Response) => {
        const item = databaseService.getInboxItemById(req.params.id);
        if (!item) return res.status(404).json({ error: 'Inbox item not found' });
        const draft = parseInboxDraft(item);
        if (!draft) return res.status(400).json({ error: 'No draft on this item — create one first' });
        try {
            const { messageId } = await emailChannelManager.send(item.accountId, {
                ...draft,
                inReplyTo: draft.inReplyTo ?? item.messageId,
            });
            const now = new Date().toISOString();
            databaseService.updateInboxItem(item.id, { status: 'done', sentAt: now });
            broadcast('inbox_item_updated', { id: item.id, status: 'done', sentAt: now });
            res.json({ id: item.id, sent: true, messageId });
        } catch (err) {
            res.status(500).json({ error: err instanceof Error ? err.message : String(err) });
        }
    });
}
