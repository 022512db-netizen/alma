import { useEffect, useMemo, useState } from 'react';
import { Check, FolderOpen, Loader2, Monitor, Trash2 } from 'lucide-react';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
} from '@/components/ui/alert-dialog';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { useI18n } from '@/hooks/useI18n';
import { cn } from '@/lib/utils';
import { herdrHosts, type HerdrHost } from '@/lib/herdr/hosts';
import type { AgentsStore } from '@/lib/herdr/agentsStore';
import { AGENT_KINDS, type AgentKind } from '@/lib/herdr/models';
import { HostRouteLine } from './HostRouteLine';

const errorText = (e: unknown) => (e instanceof Error ? e.message.replace(/^Error invoking remote method '[^']+': (Error: )?/, '') : String(e));

/** Adds a computer from the pairing link its Alma shows in Settings › Mobile. */
export function AddComputerDialog({ open, onOpenChange, onAdded }: { open: boolean; onOpenChange: (open: boolean) => void; onAdded: (id: string) => void }) {
    const { t } = useI18n();
    const [link, setLink] = useState('');
    const [name, setName] = useState('');
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);

    useEffect(() => {
        if (open) {
            setLink('');
            setName('');
            setError(null);
            setBusy(false);
        }
    }, [open]);

    const add = async () => {
        if (!link.trim() || busy) return;
        setBusy(true);
        setError(null);
        try {
            const host = await window.almaHerdrRemote.add(link.trim(), name.trim() || undefined);
            await herdrHosts.refresh();
            onAdded(host.id);
            onOpenChange(false);
        } catch (e) {
            setError(errorText(e));
        } finally {
            setBusy(false);
        }
    };

    return (
        <Dialog open={open} onOpenChange={o => !busy && onOpenChange(o)}>
            <DialogContent className="max-w-[460px]">
                <DialogHeader>
                    <DialogTitle>{t('herdr.add.title')}</DialogTitle>
                    <DialogDescription>{t('herdr.add.description')}</DialogDescription>
                </DialogHeader>
                <form
                    className="flex flex-col gap-3.5 px-6 py-2"
                    onSubmit={e => {
                        e.preventDefault();
                        void add();
                    }}
                >
                    <label className="flex flex-col gap-1.5">
                        <span className="text-xs font-medium">{t('herdr.add.link')}</span>
                        <Input
                            autoFocus
                            value={link}
                            onChange={e => setLink(e.target.value)}
                            placeholder="alma://connect?…"
                            className="font-mono text-xs"
                            spellCheck={false}
                        />
                    </label>
                    <label className="flex flex-col gap-1.5">
                        <span className="text-xs font-medium">
                            {t('herdr.add.name')} <span className="font-normal text-muted-foreground">· {t('herdr.add.optional')}</span>
                        </span>
                        <Input value={name} onChange={e => setName(e.target.value)} placeholder="studio-mac" />
                    </label>
                    {(busy || error) && (
                        <div className={cn('flex items-center gap-2 text-xs', error ? 'text-destructive' : 'text-muted-foreground')}>
                            {busy && <Loader2 className="size-3.5 animate-spin" />}
                            <span className="flex-1 text-left">{error ?? t('herdr.add.checking')}</span>
                        </div>
                    )}
                </form>
                <DialogFooter>
                    <Button variant="outline" onClick={() => onOpenChange(false)} disabled={busy}>
                        {t('common.cancel')}
                    </Button>
                    <Button onClick={() => void add()} disabled={!link.trim() || busy}>
                        {t('herdr.add.add')}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}

/** Renames and forgets remembered computers. */
export function ManageComputersDialog({ open, onOpenChange, hosts }: { open: boolean; onOpenChange: (open: boolean) => void; hosts: HerdrHost[] }) {
    const { t } = useI18n();
    const remote = hosts.filter(h => h.remote);
    const [forgetting, setForgetting] = useState<HerdrHost | null>(null);

    return (
        <>
            <Dialog open={open} onOpenChange={onOpenChange}>
                <DialogContent className="max-w-[480px]">
                    <DialogHeader>
                        <DialogTitle>{t('herdr.manage.title')}</DialogTitle>
                        <DialogDescription>{t('herdr.manage.description')}</DialogDescription>
                    </DialogHeader>
                    <div className="flex flex-col gap-1 px-6 py-2">
                        {remote.length === 0 && <p className="py-4 text-center text-sm text-muted-foreground">{t('herdr.manage.empty')}</p>}
                        {remote.map(h => (
                            <ComputerRow key={h.id} host={h} onForget={() => setForgetting(h)} />
                        ))}
                    </div>
                    <DialogFooter>
                        <Button variant="outline" onClick={() => onOpenChange(false)}>
                            {t('common.close')}
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>
            <AlertDialog open={!!forgetting} onOpenChange={o => !o && setForgetting(null)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{t('herdr.manage.forgetTitle', { name: forgetting?.label ?? '' })}</AlertDialogTitle>
                        <AlertDialogDescription>{t('herdr.manage.forgetDescription')}</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                            onClick={async () => {
                                const h = forgetting;
                                setForgetting(null);
                                if (!h) return;
                                await window.almaHerdrRemote.forget(h.id).catch(() => {});
                                await herdrHosts.refresh();
                            }}
                        >
                            {t('herdr.manage.forget')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </>
    );
}

function ComputerRow({ host, onForget }: { host: HerdrHost; onForget: () => void }) {
    const { t } = useI18n();
    const [label, setLabel] = useState(host.label);
    useEffect(() => setLabel(host.label), [host.label]);
    const save = async () => {
        const next = label.trim();
        if (!next || next === host.label) return setLabel(host.label);
        await window.almaHerdrRemote.rename(host.id, next).catch(() => setLabel(host.label));
        await herdrHosts.refresh();
    };
    return (
        <div className="flex items-center gap-2.5 rounded-md px-1 py-1.5">
            <Monitor className="size-4 shrink-0 text-muted-foreground" />
            <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                <input
                    value={label}
                    aria-label={t('herdr.manage.name')}
                    onChange={e => setLabel(e.target.value)}
                    onBlur={() => void save()}
                    onKeyDown={e => e.key === 'Enter' && (e.target as HTMLInputElement).blur()}
                    className="h-6 rounded-sm bg-transparent px-1 text-left text-sm outline-none hover:bg-muted/40 focus:bg-muted/60"
                />
                <HostRouteLine host={host} className="px-1" />
            </div>
            <Button variant="ghost" size="icon-xs" aria-label={t('herdr.manage.forget')} title={t('herdr.manage.forget')} onClick={onForget}>
                <Trash2 className="size-3.5" />
            </Button>
        </div>
    );
}

/** Asks for a new name; used for tabs and workspaces. */
export function RenameDialog({
    open,
    title,
    initial,
    onOpenChange,
    onRename,
}: {
    open: boolean;
    title: string;
    initial: string;
    onOpenChange: (open: boolean) => void;
    onRename: (label: string) => Promise<unknown>;
}) {
    const { t } = useI18n();
    const [value, setValue] = useState(initial);
    const [error, setError] = useState<string | null>(null);
    useEffect(() => {
        if (open) {
            setValue(initial);
            setError(null);
        }
    }, [open, initial]);
    const submit = async () => {
        try {
            await onRename(value.trim());
            onOpenChange(false);
        } catch (e) {
            setError(errorText(e));
        }
    };
    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="max-w-[400px]">
                <DialogHeader>
                    <DialogTitle>{title}</DialogTitle>
                </DialogHeader>
                <form
                    className="flex flex-col gap-2 px-6 py-2"
                    onSubmit={e => {
                        e.preventDefault();
                        void submit();
                    }}
                >
                    <Input
                        autoFocus
                        value={value}
                        onChange={e => setValue(e.target.value)}
                        placeholder={t('herdr.rename.placeholder')}
                        onFocus={e => e.target.select()}
                    />
                    {error && <p className="text-xs text-destructive">{error}</p>}
                </form>
                <DialogFooter>
                    <Button variant="outline" onClick={() => onOpenChange(false)}>
                        {t('common.cancel')}
                    </Button>
                    <Button onClick={() => void submit()}>{t('herdr.rename.rename')}</Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}

/** "Close …?" for a tab or a workspace: everything running in it on the computer stops. */
export function CloseConfirm({
    open,
    title,
    description,
    action,
    onOpenChange,
    onConfirm,
}: {
    open: boolean;
    title: string;
    description: string;
    action: string;
    onOpenChange: (open: boolean) => void;
    onConfirm: () => void;
}) {
    const { t } = useI18n();
    return (
        <AlertDialog open={open} onOpenChange={onOpenChange}>
            <AlertDialogContent>
                <AlertDialogHeader>
                    <AlertDialogTitle>{title}</AlertDialogTitle>
                    <AlertDialogDescription>{description}</AlertDialogDescription>
                </AlertDialogHeader>
                <AlertDialogFooter>
                    <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
                    <AlertDialogAction
                        className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                        onClick={onConfirm}
                    >
                        {action}
                    </AlertDialogAction>
                </AlertDialogFooter>
            </AlertDialogContent>
        </AlertDialog>
    );
}

/** Opens a workspace in a folder on the computer, and starts an agent in it. */
export function NewWorkspaceDialog({
    open,
    onOpenChange,
    store,
    local,
    onCreated,
}: {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    store: AgentsStore;
    /** The agents run on this computer: its folders can be picked in Finder. */
    local: boolean;
    onCreated: (paneID: string | null) => void;
}) {
    const { t } = useI18n();
    const [label, setLabel] = useState('');
    const [folder, setFolder] = useState('');
    const [agent, setAgent] = useState<AgentKind | null>('claude');
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);

    useEffect(() => {
        if (open) {
            setLabel('');
            setFolder('');
            setAgent('claude');
            setError(null);
            setBusy(false);
        }
    }, [open]);

    // Folders panes are open in, the busiest first.
    const recent = useMemo(() => {
        if (!open) return [];
        const counts = new Map<string, number>();
        for (const p of store.getState().snapshot.panes) if (p.cwd) counts.set(p.cwd, (counts.get(p.cwd) ?? 0) + 1);
        return [...counts.entries()]
            .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
            .slice(0, 8)
            .map(([cwd]) => cwd);
    }, [open, store]);

    const create = async () => {
        if (busy) return;
        setBusy(true);
        setError(null);
        try {
            const pane = await store.newWorkspace(label.trim() || null, folder.trim() || null, agent);
            onOpenChange(false);
            onCreated(agent ? pane : null);
        } catch (e) {
            setError(errorText(e));
        } finally {
            setBusy(false);
        }
    };

    const pickFolder = local ? window.selectDirectory : undefined;
    const browse = async () => {
        const picked = await pickFolder?.();
        if (picked) setFolder(picked);
    };

    const lastComponent = folder.trim().replace(/\/+$/, '').split('/').pop();

    return (
        <Dialog open={open} onOpenChange={o => !busy && onOpenChange(o)}>
            <DialogContent className="max-w-[480px]">
                <DialogHeader>
                    <DialogTitle>{t('herdr.newWorkspace.title')}</DialogTitle>
                </DialogHeader>
                <form
                    className="flex flex-col gap-3.5 px-6 py-2"
                    onSubmit={e => {
                        e.preventDefault();
                        void create();
                    }}
                >
                    <label className="flex flex-col gap-1.5">
                        <span className="text-xs font-medium">{t('herdr.newWorkspace.folder')}</span>
                        <div className="flex gap-2">
                            <Input
                                autoFocus
                                value={folder}
                                onChange={e => setFolder(e.target.value)}
                                placeholder="~/projects/app"
                                className="flex-1 font-mono text-xs"
                                spellCheck={false}
                            />
                            {pickFolder && (
                                <Button type="button" variant="outline" onClick={() => void browse()}>
                                    <FolderOpen className="size-3.5" />
                                    {t('herdr.newWorkspace.browse')}
                                </Button>
                            )}
                        </div>
                        <span className="text-[11px] text-muted-foreground">{t('herdr.newWorkspace.folderHint')}</span>
                    </label>
                    {recent.length > 0 && (
                        <div className="flex flex-col gap-1">
                            <span className="text-[10.5px] font-semibold uppercase tracking-widest text-muted-foreground/70">
                                {t('herdr.newWorkspace.recent')}
                            </span>
                            <div className="flex max-h-32 flex-col overflow-y-auto">
                                {recent.map(cwd => (
                                    <button
                                        key={cwd}
                                        type="button"
                                        onClick={() => setFolder(cwd)}
                                        className="flex h-7 items-center gap-2 rounded-md px-2 text-left font-mono text-xs hover:bg-muted/50"
                                    >
                                        <span className="flex-1 truncate text-left [direction:rtl]">{cwd.replace(/^\/(?:Users|home)\/[^/]+/, '~')}</span>
                                        {folder === cwd && <Check className="size-3.5 text-primary" />}
                                    </button>
                                ))}
                            </div>
                        </div>
                    )}
                    <label className="flex flex-col gap-1.5">
                        <span className="text-xs font-medium">
                            {t('herdr.newWorkspace.name')} <span className="font-normal text-muted-foreground">· {t('herdr.add.optional')}</span>
                        </span>
                        <Input value={label} onChange={e => setLabel(e.target.value)} placeholder={lastComponent || t('herdr.newWorkspace.name')} />
                    </label>
                    <div className="flex flex-col gap-1.5">
                        <span className="text-xs font-medium">{t('herdr.newWorkspace.start')}</span>
                        <div role="radiogroup" className="flex gap-1.5">
                            {[{ kind: null, title: t('herdr.newWorkspace.nothing') }, ...AGENT_KINDS].map(a => (
                                <button
                                    key={a.kind ?? 'none'}
                                    type="button"
                                    role="radio"
                                    aria-checked={agent === a.kind}
                                    onClick={() => setAgent(a.kind)}
                                    className={cn(
                                        'h-7 rounded-md border px-2.5 text-xs transition-colors',
                                        agent === a.kind
                                            ? 'border-primary/60 bg-primary/10 text-foreground'
                                            : 'border-border text-muted-foreground hover:text-foreground'
                                    )}
                                >
                                    {a.title}
                                </button>
                            ))}
                        </div>
                    </div>
                    {error && <p className="text-xs text-destructive">{error}</p>}
                </form>
                <DialogFooter>
                    <Button variant="outline" onClick={() => onOpenChange(false)} disabled={busy}>
                        {t('common.cancel')}
                    </Button>
                    <Button onClick={() => void create()} disabled={busy}>
                        {busy && <Loader2 className="size-3.5 animate-spin" />}
                        {t('herdr.newWorkspace.create')}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}
