import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
    imapConstructed: vi.fn(),
    getAllEmailAccounts: vi.fn(() => [{ id: 'acc', enabled: true }]),
}));

vi.mock('../headless/electron-shim', () => ({ app: { getPath: () => '/tmp/alma-test', getLocale: () => 'en-US' } }));
vi.mock('nodemailer', () => ({ default: {} }));
vi.mock('imapflow', () => ({
    ImapFlow: class {
        constructor() {
            mocks.imapConstructed();
        }
    },
}));
vi.mock('../database-sqlite', () => ({ databaseService: { getAllEmailAccounts: mocks.getAllEmailAccounts } }));

import { emailChannelManager, parseMailForGo } from './email-manager';

describe('emailChannelManager with the Go server (B15)', () => {
    const post = vi.fn();
    beforeEach(() => {
        post.mockReset();
        mocks.imapConstructed.mockReset();
        emailChannelManager.useGoServer(post);
    });

    it('starts no runner here: startRunners and syncRunners ask Go to sync', async () => {
        post.mockResolvedValue({});
        emailChannelManager.startRunners();
        emailChannelManager.syncRunners();
        expect(post).toHaveBeenCalledTimes(2);
        expect(post).toHaveBeenCalledWith({ op: 'sync' });
        expect(mocks.getAllEmailAccounts).not.toHaveBeenCalled();
        expect(mocks.imapConstructed).not.toHaveBeenCalled();
    });

    it('a failed sync is logged, never thrown', async () => {
        const err = vi.spyOn(console, 'error').mockImplementation(() => {});
        post.mockRejectedValue(new Error('Go bridge /__alma_go/email-node: HTTP 500'));
        expect(() => emailChannelManager.syncRunners()).not.toThrow();
        await new Promise(r => setTimeout(r, 0));
        expect(err).toHaveBeenCalled();
        err.mockRestore();
    });

    it('checkNow is Go’s ingest count, or its error', async () => {
        post.mockResolvedValueOnce({ ingested: 3 });
        await expect(emailChannelManager.checkNow('acc')).resolves.toBe(3);
        expect(post).toHaveBeenCalledWith({ op: 'check', accountId: 'acc' });
        post.mockResolvedValueOnce({ error: 'Command failed' });
        await expect(emailChannelManager.checkNow('acc')).rejects.toThrow('Command failed');
        expect(mocks.imapConstructed).not.toHaveBeenCalled();
    });

    it('unread and folders are Go’s too (Discord: tangcuyu)', async () => {
        post.mockResolvedValueOnce({ folder: 'Work', unread: 7, ingested: 5 });
        await expect(emailChannelManager.unread('acc', 'Work', 5)).resolves.toEqual({ folder: 'Work', unread: 7, ingested: 5 });
        expect(post).toHaveBeenCalledWith({ op: 'unread', accountId: 'acc', folder: 'Work', limit: 5 });
        post.mockResolvedValueOnce({ folders: [{ path: 'INBOX', messages: 9, unseen: 2 }] });
        await expect(emailChannelManager.folders('acc')).resolves.toEqual([{ path: 'INBOX', messages: 9, unseen: 2 }]);
        post.mockResolvedValueOnce({ error: 'open folder "Nope": NO' });
        await expect(emailChannelManager.unread('acc', 'Nope')).rejects.toThrow('Nope');
        expect(mocks.imapConstructed).not.toHaveBeenCalled();
    });
});

describe('parseMailForGo', () => {
    it('returns the fields storeMessage reads', async () => {
        const raw = [
            'Message-ID: <a1@test>',
            'Subject: =?UTF-8?B?5L2g5aW9?=',
            'From: "Ann" <ann@test>',
            'To: bob@test, Cy <cy@test>',
            'Date: Tue, 3 Nov 2026 10:00:00 +0000',
            'MIME-Version: 1.0',
            'Content-Type: multipart/mixed; boundary=b',
            '',
            '--b',
            'Content-Type: text/plain; charset=utf-8',
            '',
            'hello',
            '--b',
            'Content-Type: application/octet-stream; name="a.bin"',
            'Content-Disposition: attachment; filename="a.bin"',
            'Content-Transfer-Encoding: base64',
            '',
            'AAEC',
            '--b--',
            '',
        ].join('\r\n');
        const out = await parseMailForGo(Buffer.from(raw));
        expect(out).toMatchObject({
            messageId: '<a1@test>',
            subject: '你好',
            from: ['Ann <ann@test>'],
            to: ['bob@test', 'Cy <cy@test>'],
            cc: [],
            date: '2026-11-03T10:00:00.000Z',
            html: null,
            attachments: [{ filename: 'a.bin', contentType: 'application/octet-stream', size: 3, content: 'AAEC' }],
        });
        expect(String(out.text).trim()).toBe('hello');
    });

    it('a message without the optional headers gives nulls', async () => {
        const out = await parseMailForGo(Buffer.from('\r\nbody only\r\n'));
        expect(out.messageId).toBeNull();
        expect(out.subject).toBeNull();
        expect(out.from).toEqual([]);
        expect(out.attachments).toEqual([]);
    });
});
