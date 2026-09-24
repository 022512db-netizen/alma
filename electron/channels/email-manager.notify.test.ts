import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
    account: {
        id: 'acc',
        name: '教研室邮箱',
        imapHost: 'imap.test',
        imapPort: 993,
        imapSecure: true,
        username: 'u',
        password: 'p',
        enabled: true,
        notify: true,
        lastUid: 10,
        uidValidity: '1',
    },
    uids: [] as number[],
    notify: vi.fn(),
    hasManager: vi.fn(() => true),
    openSettingsTab: vi.fn(),
    seen: new Set<string>(),
}));

vi.mock('electron', () => ({ app: { getPath: () => '/tmp/alma-test', getLocale: () => 'en-US' } }));
vi.mock('nodemailer', () => ({ default: {} }));
vi.mock('mailparser', () => ({
    simpleParser: async (source: Buffer) => {
        const uid = Number(source.toString());
        return {
            messageId: `<m${uid}@test>`,
            subject: `Subject ${uid}`,
            from: { value: [{ name: `Sender ${uid}`, address: `s${uid}@test` }] },
            text: 'body',
        };
    },
}));
vi.mock('imapflow', () => ({
    ImapFlow: class {
        usable = true;
        mailbox = { uidValidity: '1' };
        async connect() {}
        async mailboxOpen() {}
        async logout() {}
        close() {}
        async *fetch() {
            for (const uid of mocks.uids) yield { uid, source: Buffer.from(String(uid)) };
        }
    },
}));
vi.mock('../notifications-manager', () => ({
    hasNotificationsManager: mocks.hasManager,
    getNotificationsManager: () => ({ notify: mocks.notify }),
}));
vi.mock('../main-window-ref', () => ({ openSettingsTab: mocks.openSettingsTab }));
vi.mock('../database-sqlite', () => ({
    databaseService: {
        getEmailAccountById: () => mocks.account,
        updateEmailAccount: vi.fn(),
        getSettings: () => ({ settingsData: JSON.stringify({ general: { language: 'zh' } }) }),
        hasInboxItemByMessageId: (_acc: string, id: string) => mocks.seen.has(id),
        createInboxItem: (input: { messageId: string; subject: string; fromAddr: string | null }) => {
            mocks.seen.add(input.messageId);
            return { id: input.messageId, ...input };
        },
    },
}));

import { emailChannelManager, newMailNotificationCopy } from './email-manager';

describe('new-mail notifications', () => {
    beforeEach(() => {
        mocks.notify.mockClear();
        mocks.openSettingsTab.mockClear();
        mocks.seen.clear();
        mocks.account.notify = true;
        mocks.hasManager.mockReturnValue(true);
    });

    it('shows one notification with sender and subject, which opens the Email settings', async () => {
        mocks.uids = [11];
        await emailChannelManager.checkNow('acc');
        expect(mocks.notify).toHaveBeenCalledTimes(1);
        const [toast] = mocks.notify.mock.calls[0];
        expect(toast).toMatchObject({ title: '教研室邮箱', message: 'Sender 11: Subject 11', cta: '在设置中查看' });
        toast.onClick();
        expect(mocks.openSettingsTab).toHaveBeenCalledWith('channels#email');
    });

    it('coalesces a batch into a single notification', async () => {
        mocks.uids = [11, 12, 13];
        await emailChannelManager.checkNow('acc');
        expect(mocks.notify).toHaveBeenCalledTimes(1);
        expect(mocks.notify.mock.calls[0][0].message).toBe('3 封新邮件，最新来自 Sender 13');
    });

    it('stays quiet when the mailbox has notifications off, or when nothing new was stored', async () => {
        mocks.account.notify = false;
        mocks.uids = [11];
        await emailChannelManager.checkNow('acc');
        mocks.account.notify = true;
        mocks.uids = [11]; // already ingested above
        await emailChannelManager.checkNow('acc');
        expect(mocks.notify).not.toHaveBeenCalled();
    });

    it('is skipped without a notifications panel (headless)', async () => {
        mocks.hasManager.mockReturnValue(false);
        mocks.uids = [11];
        await expect(emailChannelManager.checkNow('acc')).resolves.toBe(1);
        expect(mocks.notify).not.toHaveBeenCalled();
    });

    it('localizes the copy and falls back for a missing subject or sender', () => {
        expect(newMailNotificationCopy('en', 'Work', [{ from: 'a@b.c', subject: null }])).toEqual({
            title: 'Work',
            message: 'a@b.c: (no subject)',
            cta: 'View in Settings',
        });
        expect(newMailNotificationCopy('ja-JP', 'Work', [{ from: null, subject: 'Hi' }]).message).toBe('Hi');
        expect(
            newMailNotificationCopy('ja', 'Work', [
                { from: '"Ann" <a@b.c>', subject: 'x' },
                { from: '"Bob" <b@b.c>', subject: 'y' },
            ]).message
        ).toBe('新着メール 2 件(最新: Bob)');
    });
});
