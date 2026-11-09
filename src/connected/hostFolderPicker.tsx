// window.selectDirectory for a window whose backend is another computer
// (the connected handoff window, the alma-server Web UI). The native folder
// dialog would show this computer's disk, and the shared shim's picker only
// resolves null, which left Add Project and Select Directory... doing
// nothing. This browses the host's folders instead (GET /api/fs/browse,
// folders only, as the phone's New Project sheet does) and resolves the
// folder chosen, or null on Cancel.

import { useCallback, useEffect, useRef, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { useTranslation } from 'react-i18next';
import { ArrowUp, Folder, House, Loader2 } from 'lucide-react';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';

export interface HostFolderListing {
    path: string;
    parent: string | null;
    home: string;
    entries: { name: string; path: string }[];
    truncated?: boolean;
}

/** Lists the folders in path on the host ('' = its home folder). */
export async function browseHostFolders(path: string, base: string): Promise<HostFolderListing> {
    const url = `${base}/api/fs/browse${path ? `?path=${encodeURIComponent(path)}` : ''}`;
    const response = await window.fetch(url);
    if (!response.ok) {
        let message = `Couldn't list the folder (${response.status})`;
        try {
            const body = (await response.json()) as { error?: unknown };
            if (typeof body?.error === 'string' && body.error) message = body.error;
        } catch {
            // not JSON: keep the status
        }
        throw new Error(message);
    }
    return (await response.json()) as HostFolderListing;
}

export function HostFolderPicker({ base, onDone }: { base: string; onDone: (path: string | null) => void }) {
    const { t } = useTranslation();
    const [open, setOpen] = useState(true);
    const [listing, setListing] = useState<HostFolderListing | null>(null);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const gen = useRef(0);
    const settled = useRef(false);

    const go = useCallback(
        (path: string) => {
            const mine = ++gen.current;
            setBusy(true);
            setError(null);
            browseHostFolders(path, base)
                .then(l => {
                    if (mine === gen.current) setListing(l);
                })
                .catch(e => {
                    if (mine === gen.current) setError(e instanceof Error ? e.message : String(e));
                })
                .finally(() => {
                    if (mine === gen.current) setBusy(false);
                });
        },
        [base]
    );

    useEffect(() => {
        go('');
    }, [go]);

    const finish = (path: string | null) => {
        if (settled.current) return;
        settled.current = true;
        gen.current++;
        setOpen(false);
        onDone(path);
    };

    return (
        <Dialog open={open} onOpenChange={o => !o && finish(null)}>
            <DialogContent className="max-w-[480px]">
                <DialogHeader>
                    <DialogTitle>{t('remoteChat.browse.title', 'Choose a folder')}</DialogTitle>
                </DialogHeader>
                <div className="flex flex-col gap-2 px-6 py-2">
                    <div className="flex items-center gap-1.5">
                        <Button
                            type="button"
                            variant="ghost"
                            size="icon-xs"
                            aria-label={t('remoteChat.browse.up', 'Up')}
                            title={t('remoteChat.browse.up', 'Up')}
                            disabled={busy || !listing?.parent}
                            onClick={() => listing?.parent && go(listing.parent)}
                        >
                            <ArrowUp className="size-3.5" />
                        </Button>
                        <Button
                            type="button"
                            variant="ghost"
                            size="icon-xs"
                            aria-label={t('remoteChat.browse.home', 'Home')}
                            title={t('remoteChat.browse.home', 'Home')}
                            disabled={busy}
                            onClick={() => go('')}
                        >
                            <House className="size-3.5" />
                        </Button>
                        <span className="min-w-0 flex-1 truncate text-left font-mono text-xs text-muted-foreground" title={listing?.path}>
                            {listing?.path ?? ''}
                        </span>
                        {busy && <Loader2 className="size-3.5 shrink-0 animate-spin text-muted-foreground" />}
                    </div>
                    <div className="h-[300px] overflow-y-auto rounded-md border border-border p-1" data-testid="host-folder-list">
                        {error ? (
                            <p className="p-2 text-xs text-destructive">{error}</p>
                        ) : (
                            listing?.entries.map(entry => (
                                <button
                                    key={entry.path}
                                    type="button"
                                    disabled={busy}
                                    onClick={() => go(entry.path)}
                                    className="flex w-full items-center gap-2 rounded-sm px-2 py-1 text-left text-sm hover:bg-muted"
                                >
                                    <Folder className="size-3.5 shrink-0 text-muted-foreground" />
                                    <span className="min-w-0 flex-1 truncate text-left">{entry.name}</span>
                                </button>
                            ))
                        )}
                    </div>
                </div>
                <DialogFooter>
                    <Button type="button" variant="outline" onClick={() => finish(null)}>
                        {t('common.cancel', 'Cancel')}
                    </Button>
                    <Button type="button" disabled={busy || !listing?.path} onClick={() => listing && finish(listing.path)}>
                        {t('remoteChat.browse.choose', 'Choose')}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}

/** Opens the host folder browser; resolves the folder chosen, or null. */
export function pickHostFolder(base: string): Promise<string | null> {
    return new Promise(resolve => {
        const host = document.createElement('div');
        document.body.append(host);
        const root = createRoot(host);
        const done = (path: string | null) => {
            resolve(path);
            // Unmount after the dialog's exit (200ms).
            window.setTimeout(() => {
                root.unmount();
                host.remove();
            }, 250);
        };
        root.render(<HostFolderPicker base={base} onDone={done} />);
    });
}
