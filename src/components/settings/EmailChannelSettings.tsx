import { useCallback, useEffect, useState } from 'react';
import useSWR from 'swr';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Switch } from '@/components/ui/switch';
import { Badge } from '@/components/ui/badge';
import { BellIcon, BellOffIcon, MailIcon, PlusIcon, Trash2Icon, RefreshCwIcon, Loader2Icon, SendIcon, XIcon, InboxIcon, PaperclipIcon } from 'lucide-react';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import { emailApiClient, type EmailAccountPublic, type InboxItemDetail, type InboxListItem } from '@/services/emailApiClient';

/**
 * 邮箱 Channel settings: connect mailboxes (IMAP/SMTP), watch the inbox
 * (原料仓), and confirm-send drafts the model prepared. Single operator by
 * design — no assignees, no ticket states.
 */
export function EmailChannelSettings() {
    const { t } = useI18n();
    const {
        data: accounts = [],
        mutate: mutateAccounts,
        isLoading: accountsLoading,
    } = useSWR<EmailAccountPublic[]>('email-accounts', () => emailApiClient.getAccounts(), {
        revalidateOnFocus: false,
        dedupingInterval: 5000,
    });

    const [showAddForm, setShowAddForm] = useState(false);
    const [form, setForm] = useState({ name: '', email: '', imapHost: '', imapPort: '993', smtpHost: '', smtpPort: '465', username: '', password: '' });
    const [formSecure, setFormSecure] = useState({ imap: true, smtp: true });
    const [formBusy, setFormBusy] = useState<'test' | 'save' | null>(null);
    const [formError, setFormError] = useState<string | null>(null);
    const [formTestResult, setFormTestResult] = useState<string | null>(null);
    const [checkingId, setCheckingId] = useState<string | null>(null);

    const [statusFilter, setStatusFilter] = useState<'pending' | 'done' | 'dismissed'>('pending');
    const {
        data: inbox = [],
        mutate: mutateInbox,
        isLoading: inboxLoading,
    } = useSWR<InboxListItem[]>(['email-inbox', statusFilter], () => emailApiClient.getInbox({ status: statusFilter, limit: 50 }), {
        revalidateOnFocus: false,
        dedupingInterval: 3000,
    });
    const [expandedId, setExpandedId] = useState<string | null>(null);
    const [detail, setDetail] = useState<InboxItemDetail | null>(null);
    const [itemBusy, setItemBusy] = useState<string | null>(null);
    const [itemError, setItemError] = useState<string | null>(null);

    useEffect(() => {
        if (!expandedId) {
            setDetail(null);
            return;
        }
        setDetail(null);
        emailApiClient
            .getInboxItem(expandedId)
            .then(setDetail)
            .catch(() => setDetail(null));
    }, [expandedId]);

    const handleField = (key: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement>) => {
        setForm(prev => ({ ...prev, [key]: e.target.value }));
        // Convenience: infer IMAP/SMTP hosts from the address domain once.
        if (key === 'email' && e.target.value.includes('@')) {
            const domain = e.target.value.split('@')[1];
            setForm(prev => ({
                ...prev,
                username: prev.username || e.target.value,
                imapHost: prev.imapHost || (domain ? `imap.${domain}` : ''),
                smtpHost: prev.smtpHost || (domain ? `smtp.${domain}` : ''),
            }));
        }
    };

    const formPayload = () => ({
        name: form.name || undefined,
        email: form.email,
        imapHost: form.imapHost,
        imapPort: Number(form.imapPort) || 993,
        imapSecure: formSecure.imap,
        smtpHost: form.smtpHost,
        smtpPort: Number(form.smtpPort) || 465,
        smtpSecure: formSecure.smtp,
        username: form.username || form.email,
        password: form.password,
    });

    const handleTest = async () => {
        setFormBusy('test');
        setFormError(null);
        setFormTestResult(null);
        try {
            const r = await emailApiClient.testAccount(formPayload());
            if (r.imap && r.smtp) setFormTestResult(t('channels.email.testOk'));
            else setFormError(r.error || t('channels.email.testFailed'));
        } catch (err) {
            setFormError(err instanceof Error ? err.message : String(err));
        } finally {
            setFormBusy(null);
        }
    };

    const handleSave = async () => {
        setFormBusy('save');
        setFormError(null);
        try {
            await emailApiClient.createAccount(formPayload());
            setForm({ name: '', email: '', imapHost: '', imapPort: '993', smtpHost: '', smtpPort: '465', username: '', password: '' });
            setShowAddForm(false);
            setFormTestResult(null);
            mutateAccounts();
        } catch (err) {
            setFormError(err instanceof Error ? err.message : String(err));
        } finally {
            setFormBusy(null);
        }
    };

    const handleCheckNow = async (id: string) => {
        setCheckingId(id);
        try {
            await emailApiClient.checkAccount(id);
            mutateAccounts();
            mutateInbox();
        } catch {
            /* status dot reflects the failure */
        } finally {
            setCheckingId(null);
        }
    };

    const refreshItem = useCallback(async () => {
        mutateInbox();
        if (expandedId) {
            try {
                setDetail(await emailApiClient.getInboxItem(expandedId));
            } catch {
                setDetail(null);
            }
        }
    }, [expandedId, mutateInbox]);

    const itemAction = async (id: string, action: () => Promise<unknown>) => {
        setItemBusy(id);
        setItemError(null);
        try {
            await action();
            await refreshItem();
        } catch (err) {
            setItemError(err instanceof Error ? err.message : String(err));
        } finally {
            setItemBusy(null);
        }
    };

    return (
        <div className="space-y-6">
            <Card className="p-6">
                <div className="mb-4 flex items-center justify-between">
                    <div>
                        <h3 className="flex items-center gap-2 text-lg font-medium">
                            <MailIcon size={18} />
                            {t('channels.email.title')}
                        </h3>
                        <p className="mt-1 text-sm text-muted-foreground">{t('channels.email.description')}</p>
                    </div>
                    <Button variant="outline" size="sm" onClick={() => setShowAddForm(v => !v)}>
                        <PlusIcon size={16} className="mr-1" />
                        {t('channels.email.addAccount')}
                    </Button>
                </div>

                {showAddForm && (
                    <div className="mb-4 space-y-3 rounded-lg border p-4">
                        <div className="grid grid-cols-2 gap-3">
                            <Input placeholder={t('channels.email.accountName')} value={form.name} onChange={handleField('name')} />
                            <Input placeholder="you@example.com" value={form.email} onChange={handleField('email')} spellCheck={false} />
                            <div className="flex items-center gap-2">
                                <Input
                                    placeholder="imap.example.com"
                                    value={form.imapHost}
                                    onChange={handleField('imapHost')}
                                    spellCheck={false}
                                    className="flex-1"
                                />
                                <Input placeholder="993" value={form.imapPort} onChange={handleField('imapPort')} className="w-20" />
                                <label className="flex items-center gap-1 text-xs text-muted-foreground">
                                    <Switch checked={formSecure.imap} onCheckedChange={v => setFormSecure(prev => ({ ...prev, imap: v }))} />
                                    TLS
                                </label>
                            </div>
                            <div className="flex items-center gap-2">
                                <Input
                                    placeholder="smtp.example.com"
                                    value={form.smtpHost}
                                    onChange={handleField('smtpHost')}
                                    spellCheck={false}
                                    className="flex-1"
                                />
                                <Input placeholder="465" value={form.smtpPort} onChange={handleField('smtpPort')} className="w-20" />
                                <label className="flex items-center gap-1 text-xs text-muted-foreground">
                                    <Switch checked={formSecure.smtp} onCheckedChange={v => setFormSecure(prev => ({ ...prev, smtp: v }))} />
                                    TLS
                                </label>
                            </div>
                            <Input placeholder={t('channels.email.username')} value={form.username} onChange={handleField('username')} spellCheck={false} />
                            <Input placeholder={t('channels.email.password')} type="password" value={form.password} onChange={handleField('password')} />
                        </div>
                        <p className="text-xs text-muted-foreground">{t('channels.email.passwordHint')}</p>
                        <div className="flex items-center gap-2">
                            <Button size="sm" variant="outline" onClick={handleTest} disabled={formBusy !== null || !form.email || !form.password}>
                                {formBusy === 'test' && <Loader2Icon size={14} className="mr-1.5 animate-spin" />}
                                {t('channels.email.test')}
                            </Button>
                            <Button
                                size="sm"
                                onClick={handleSave}
                                disabled={formBusy !== null || !form.email || !form.password || !form.imapHost || !form.smtpHost}
                            >
                                {formBusy === 'save' && <Loader2Icon size={14} className="mr-1.5 animate-spin" />}
                                {t('channels.email.save')}
                            </Button>
                            {formTestResult && <span className="text-xs text-emerald-600">{formTestResult}</span>}
                        </div>
                        {formError && <p className="text-xs text-destructive">{formError}</p>}
                    </div>
                )}

                {accountsLoading ? (
                    <div className="py-4 text-center text-sm text-muted-foreground">{t('common.loading')}</div>
                ) : accounts.length === 0 ? (
                    <p className="py-4 text-center text-sm text-muted-foreground">{t('channels.email.noAccounts')}</p>
                ) : (
                    <div className="space-y-2">
                        {accounts.map(account => (
                            <div key={account.id} className="flex items-center gap-3 rounded-lg border p-3">
                                <span
                                    className={cn(
                                        'size-2 flex-shrink-0 rounded-full',
                                        account.status === 'connected' && 'bg-emerald-500',
                                        account.status === 'error' && 'bg-destructive',
                                        account.status === 'unknown' && 'bg-muted-foreground/40'
                                    )}
                                    title={account.statusError || account.status}
                                />
                                <div className="min-w-0 flex-1">
                                    <div className="flex items-center gap-2">
                                        <span className="truncate font-medium">{account.name}</span>
                                        {account.pendingCount > 0 && (
                                            <Badge variant="secondary" className="text-xs">
                                                {t('channels.email.pendingBadge', { count: account.pendingCount })}
                                            </Badge>
                                        )}
                                    </div>
                                    <p className="truncate text-xs text-muted-foreground">
                                        {account.email}
                                        {account.statusError ? ` · ${account.statusError}` : ''}
                                    </p>
                                </div>
                                <Button
                                    size="icon-sm"
                                    variant="ghost"
                                    className={account.notify ? '' : 'text-muted-foreground'}
                                    aria-pressed={account.notify}
                                    onClick={() => emailApiClient.updateAccount(account.id, { notify: !account.notify }).then(() => mutateAccounts())}
                                    title={account.notify ? t('channels.email.notifyOn') : t('channels.email.notifyOff')}
                                >
                                    {account.notify ? <BellIcon size={15} /> : <BellOffIcon size={15} />}
                                </Button>
                                <Button
                                    size="icon"
                                    variant="ghost"
                                    className="h-8 w-8"
                                    disabled={checkingId === account.id}
                                    onClick={() => handleCheckNow(account.id)}
                                    title={t('channels.email.checkNow')}
                                >
                                    <RefreshCwIcon size={15} className={checkingId === account.id ? 'animate-spin' : ''} />
                                </Button>
                                <Switch
                                    checked={account.enabled}
                                    onCheckedChange={enabled => emailApiClient.updateAccount(account.id, { enabled }).then(() => mutateAccounts())}
                                />
                                <Button
                                    size="icon"
                                    variant="ghost"
                                    className="h-8 w-8 text-muted-foreground hover:text-destructive"
                                    onClick={() => emailApiClient.deleteAccount(account.id).then(() => mutateAccounts())}
                                    title={t('common.delete')}
                                >
                                    <Trash2Icon size={15} />
                                </Button>
                            </div>
                        ))}
                    </div>
                )}
            </Card>

            <Card className="p-6">
                <div className="mb-4 flex items-center justify-between">
                    <h3 className="flex items-center gap-2 text-lg font-medium">
                        <InboxIcon size={18} />
                        {t('channels.email.inboxTitle')}
                    </h3>
                    <div className="flex gap-1">
                        {(['pending', 'done', 'dismissed'] as const).map(status => (
                            <button
                                key={status}
                                onClick={() => setStatusFilter(status)}
                                className={cn(
                                    'rounded-md px-2.5 py-1 text-xs font-medium transition-colors',
                                    statusFilter === status ? 'bg-primary/10 text-primary' : 'text-muted-foreground hover:bg-muted hover:text-foreground'
                                )}
                            >
                                {t(`channels.email.status_${status}`)}
                            </button>
                        ))}
                    </div>
                </div>
                <p className="mb-3 text-xs text-muted-foreground">{t('channels.email.inboxHint')}</p>

                {inboxLoading ? (
                    <div className="py-4 text-center text-sm text-muted-foreground">{t('common.loading')}</div>
                ) : inbox.length === 0 ? (
                    <p className="py-6 text-center text-sm text-muted-foreground">{t('channels.email.inboxEmpty')}</p>
                ) : (
                    <div className="space-y-1.5">
                        {inbox.map(item => (
                            <div key={item.id} className="rounded-lg border">
                                <button
                                    type="button"
                                    className="flex w-full items-center gap-2 px-3 py-2 text-left transition-colors hover:bg-muted"
                                    onClick={() => setExpandedId(expandedId === item.id ? null : item.id)}
                                >
                                    <span className="min-w-0 flex-1">
                                        <span className="block truncate text-left text-sm font-medium">{item.subject || t('channels.email.noSubject')}</span>
                                        <span className="block truncate text-left text-xs text-muted-foreground">
                                            {item.from || '?'}
                                            {item.snippet ? ` — ${item.snippet}` : ''}
                                        </span>
                                    </span>
                                    {item.attachmentCount > 0 && (
                                        <span className="flex items-center gap-0.5 text-xs text-muted-foreground">
                                            <PaperclipIcon size={12} />
                                            {item.attachmentCount}
                                        </span>
                                    )}
                                    {item.hasDraft && !item.sentAt && (
                                        <Badge variant="outline" className="text-xs text-amber-600">
                                            {t('channels.email.draftBadge')}
                                        </Badge>
                                    )}
                                    <span className="whitespace-nowrap font-mono text-[11px] text-muted-foreground">{item.id}</span>
                                </button>
                                {expandedId === item.id && (
                                    <div className="space-y-2 border-t px-3 py-2.5">
                                        {!detail ? (
                                            <Loader2Icon size={14} className="animate-spin text-muted-foreground" />
                                        ) : (
                                            <>
                                                <p className="text-xs text-muted-foreground">
                                                    {detail.fromAddr} → {detail.toAddrs.join(', ')} · {detail.date}
                                                </p>
                                                <pre className="max-h-48 overflow-y-auto whitespace-pre-wrap rounded bg-muted/50 p-2 text-xs">
                                                    {detail.bodyText || ''}
                                                </pre>
                                                {detail.attachments.length > 0 && (
                                                    <div className="space-y-0.5">
                                                        {detail.attachments.map(a => (
                                                            <p key={a.path} className="truncate font-mono text-[11px] text-muted-foreground">
                                                                📎 {a.filename} — {a.path}
                                                            </p>
                                                        ))}
                                                    </div>
                                                )}
                                                {detail.draft && !detail.sentAt && (
                                                    <div className="space-y-1.5 rounded-md border border-amber-300/60 bg-amber-50/50 p-2.5 dark:bg-amber-950/20">
                                                        <p className="text-xs font-medium">
                                                            {t('channels.email.draftTo', { to: detail.draft.to.join(', ') })} — {detail.draft.subject}
                                                        </p>
                                                        <pre className="max-h-32 overflow-y-auto whitespace-pre-wrap text-xs">{detail.draft.body}</pre>
                                                        <div className="flex items-center gap-2">
                                                            <Button
                                                                size="sm"
                                                                className="h-7"
                                                                disabled={itemBusy === item.id}
                                                                onClick={() => itemAction(item.id, () => emailApiClient.sendDraft(item.id))}
                                                            >
                                                                {itemBusy === item.id ? (
                                                                    <Loader2Icon size={13} className="mr-1 animate-spin" />
                                                                ) : (
                                                                    <SendIcon size={13} className="mr-1" />
                                                                )}
                                                                {t('channels.email.confirmSend')}
                                                            </Button>
                                                            <Button
                                                                size="sm"
                                                                variant="ghost"
                                                                className="h-7 text-muted-foreground"
                                                                disabled={itemBusy === item.id}
                                                                onClick={() => itemAction(item.id, () => emailApiClient.clearDraft(item.id))}
                                                            >
                                                                <XIcon size={13} className="mr-1" />
                                                                {t('channels.email.discardDraft')}
                                                            </Button>
                                                        </div>
                                                    </div>
                                                )}
                                                {detail.sentAt && (
                                                    <p className="text-xs text-emerald-600">{t('channels.email.sentAt', { at: detail.sentAt })}</p>
                                                )}
                                                <div className="flex items-center gap-2">
                                                    {detail.status !== 'done' && (
                                                        <Button
                                                            size="sm"
                                                            variant="outline"
                                                            className="h-7"
                                                            disabled={itemBusy === item.id}
                                                            onClick={() => itemAction(item.id, () => emailApiClient.setStatus(item.id, 'done'))}
                                                        >
                                                            {t('channels.email.markDone')}
                                                        </Button>
                                                    )}
                                                    {detail.status === 'pending' ? (
                                                        <Button
                                                            size="sm"
                                                            variant="ghost"
                                                            className="h-7 text-muted-foreground"
                                                            disabled={itemBusy === item.id}
                                                            onClick={() => itemAction(item.id, () => emailApiClient.setStatus(item.id, 'dismissed'))}
                                                        >
                                                            {t('channels.email.dismiss')}
                                                        </Button>
                                                    ) : (
                                                        <Button
                                                            size="sm"
                                                            variant="ghost"
                                                            className="h-7 text-muted-foreground"
                                                            disabled={itemBusy === item.id}
                                                            onClick={() => itemAction(item.id, () => emailApiClient.setStatus(item.id, 'pending'))}
                                                        >
                                                            {t('channels.email.reopen')}
                                                        </Button>
                                                    )}
                                                </div>
                                                {itemError && itemBusy === null && <p className="text-xs text-destructive">{itemError}</p>}
                                            </>
                                        )}
                                    </div>
                                )}
                            </div>
                        ))}
                    </div>
                )}
            </Card>
        </div>
    );
}
