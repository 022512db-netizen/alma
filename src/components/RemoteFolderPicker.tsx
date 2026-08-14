import { useState, useEffect, useCallback, useRef } from 'react';
import { ArrowLeftIcon, ChevronRightIcon, FolderIcon, FolderOpenIcon, HomeIcon, Loader2Icon, PlusIcon, ServerIcon, TerminalIcon } from 'lucide-react';

import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { useI18n } from '@/hooks';
import { workspaceApiClient, type RemoteHost, type SshConfigHost, type RemoteBrowseResult } from '@/services';

type RemoteFolderPickerProps = {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    /** Called with the created (or reused) workspace id once a folder is picked. */
    onSelect: (workspaceId: string) => void;
};

/**
 * Two-step picker for a project folder on an SSH host:
 *   1. pick a host — configured hosts and unregistered ~/.ssh/config aliases
 *      appear together; a manual user@host entry is the fallback,
 *   2. browse the remote filesystem (directories only) and confirm.
 * Registering an ssh-config alias is implicit: selecting it creates the host row.
 */
export function RemoteFolderPicker({ open, onOpenChange, onSelect }: RemoteFolderPickerProps) {
    const { t } = useI18n();
    const [hosts, setHosts] = useState<RemoteHost[]>([]);
    const [configHosts, setConfigHosts] = useState<SshConfigHost[]>([]);
    const [activeHost, setActiveHost] = useState<RemoteHost | null>(null);
    const [browse, setBrowse] = useState<RemoteBrowseResult | null>(null);
    const [pathInput, setPathInput] = useState('~');
    const [isLoading, setIsLoading] = useState(false);
    const [isConfirming, setIsConfirming] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [manualTarget, setManualTarget] = useState('');
    const [showManualForm, setShowManualForm] = useState(false);
    const requestSeq = useRef(0);

    const loadHosts = useCallback(async () => {
        try {
            const [registered, fromConfig] = await Promise.all([workspaceApiClient.getRemoteHosts(), workspaceApiClient.getSshConfigHosts().catch(() => [])]);
            setHosts(registered);
            setConfigHosts(fromConfig);
        } catch (err) {
            setError(err instanceof Error ? err.message : String(err));
        }
    }, []);

    useEffect(() => {
        if (open) {
            setActiveHost(null);
            setBrowse(null);
            setError(null);
            setShowManualForm(false);
            setManualTarget('');
            loadHosts();
        }
    }, [open, loadHosts]);

    const browseTo = useCallback(async (host: RemoteHost, targetPath?: string) => {
        const seq = ++requestSeq.current;
        setIsLoading(true);
        setError(null);
        try {
            const result = await workspaceApiClient.browseRemoteHost(host.id, targetPath);
            if (seq !== requestSeq.current) return;
            setBrowse(result);
            setPathInput(result.path);
        } catch (err) {
            if (seq !== requestSeq.current) return;
            setError(err instanceof Error ? err.message : String(err));
        } finally {
            if (seq === requestSeq.current) setIsLoading(false);
        }
    }, []);

    const handlePickHost = useCallback(
        async (host: RemoteHost) => {
            setActiveHost(host);
            setBrowse(null);
            await browseTo(host);
        },
        [browseTo]
    );

    const handlePickConfigHost = useCallback(
        async (configHost: SshConfigHost) => {
            setError(null);
            try {
                const host = await workspaceApiClient.createRemoteHost({ sshTarget: configHost.alias, source: 'ssh_config' });
                setConfigHosts(prev => prev.filter(h => h.alias !== configHost.alias));
                setHosts(prev => [host, ...prev]);
                await handlePickHost(host);
            } catch (err) {
                setError(err instanceof Error ? err.message : String(err));
            }
        },
        [handlePickHost]
    );

    const handleAddManualHost = useCallback(async () => {
        const target = manualTarget.trim();
        if (!target) return;
        setError(null);
        try {
            const host = await workspaceApiClient.createRemoteHost({ sshTarget: target });
            setManualTarget('');
            setShowManualForm(false);
            setHosts(prev => [host, ...prev]);
            await handlePickHost(host);
        } catch (err) {
            const data = (err as Error & { data?: { host?: RemoteHost } }).data;
            if (data?.host) {
                await handlePickHost(data.host);
                return;
            }
            setError(err instanceof Error ? err.message : String(err));
        }
    }, [manualTarget, handlePickHost]);

    const handleConfirm = useCallback(async () => {
        if (!activeHost || !browse) return;
        setIsConfirming(true);
        setError(null);
        const folderPath = browse.path;
        const name = folderPath.split('/').filter(Boolean).pop() || activeHost.name;
        try {
            const workspace = await workspaceApiClient.createWorkspace({ path: folderPath, name, remoteHostId: activeHost.id });
            onSelect(workspace.id);
            onOpenChange(false);
        } catch (err) {
            const data = (err as Error & { data?: { workspace?: { id: string } } }).data;
            if (data?.workspace?.id) {
                onSelect(data.workspace.id);
                onOpenChange(false);
                return;
            }
            setError(err instanceof Error ? err.message : String(err));
        } finally {
            setIsConfirming(false);
        }
    }, [activeHost, browse, onSelect, onOpenChange]);

    const directories = browse?.entries.filter(entry => entry.isDirectory && !entry.name.startsWith('.')) ?? [];

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="sm:max-w-[480px]">
                <DialogHeader>
                    <DialogTitle className="flex items-center gap-2">
                        <ServerIcon className="size-4" />
                        {activeHost ? activeHost.name : t('workspace.remote.pickerTitle')}
                    </DialogTitle>
                    <DialogDescription>{activeHost ? t('workspace.remote.browseDescription') : t('workspace.remote.pickerDescription')}</DialogDescription>
                </DialogHeader>

                <div className="space-y-3 px-6 py-1">
                    {error && (
                        <p className="rounded-md border border-destructive/40 bg-destructive/5 px-3 py-2 text-xs text-destructive break-words">{error}</p>
                    )}

                    {!activeHost ? (
                        <div className="max-h-[320px] space-y-1 overflow-y-auto">
                            {hosts.map(host => (
                                <button
                                    key={host.id}
                                    type="button"
                                    className="flex w-full items-center gap-2.5 rounded-md px-2 py-2 text-left transition-colors hover:bg-muted"
                                    onClick={() => handlePickHost(host)}
                                >
                                    <ServerIcon className="size-4 shrink-0 text-muted-foreground" />
                                    <span className="flex-1 truncate text-left text-sm">{host.name}</span>
                                    <span className="max-w-40 truncate text-xs text-muted-foreground">{host.sshTarget}</span>
                                </button>
                            ))}
                            {configHosts.length > 0 && (
                                <>
                                    <p className="px-2 pb-1 pt-2 text-[11px] font-medium uppercase tracking-wide text-muted-foreground">
                                        {t('workspace.remote.fromSshConfig')}
                                    </p>
                                    {configHosts.map(configHost => (
                                        <button
                                            key={configHost.alias}
                                            type="button"
                                            className="flex w-full items-center gap-2.5 rounded-md px-2 py-2 text-left transition-colors hover:bg-muted"
                                            onClick={() => handlePickConfigHost(configHost)}
                                        >
                                            <TerminalIcon className="size-4 shrink-0 text-muted-foreground" />
                                            <span className="flex-1 truncate text-left text-sm">{configHost.alias}</span>
                                            <span className="max-w-40 truncate text-xs text-muted-foreground">
                                                {configHost.user ? `${configHost.user}@` : ''}
                                                {configHost.hostname || ''}
                                            </span>
                                        </button>
                                    ))}
                                </>
                            )}
                            {hosts.length === 0 && configHosts.length === 0 && !showManualForm && (
                                <p className="px-2 py-4 text-center text-xs text-muted-foreground">{t('workspace.remote.noHosts')}</p>
                            )}
                            {showManualForm ? (
                                <div className="flex items-center gap-2 px-2 pt-2">
                                    <Input
                                        autoFocus
                                        value={manualTarget}
                                        onChange={e => setManualTarget(e.target.value)}
                                        onKeyDown={e => {
                                            if (e.key === 'Enter') {
                                                e.preventDefault();
                                                handleAddManualHost();
                                            }
                                        }}
                                        placeholder="user@host"
                                        className="h-8 flex-1 text-sm"
                                    />
                                    <Button size="sm" className="h-8" onClick={handleAddManualHost} disabled={!manualTarget.trim()}>
                                        {t('workspace.remote.connect')}
                                    </Button>
                                </div>
                            ) : (
                                <button
                                    type="button"
                                    className="flex w-full items-center gap-2.5 rounded-md px-2 py-2 text-left text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                                    onClick={() => setShowManualForm(true)}
                                >
                                    <PlusIcon className="size-4 shrink-0" />
                                    <span className="flex-1 truncate text-left text-sm">{t('workspace.remote.addHost')}</span>
                                </button>
                            )}
                        </div>
                    ) : (
                        <>
                            <div className="flex items-center gap-1.5">
                                <Button
                                    variant="ghost"
                                    size="icon"
                                    type="button"
                                    className="size-7 shrink-0"
                                    onClick={() => {
                                        setActiveHost(null);
                                        setBrowse(null);
                                        setError(null);
                                    }}
                                >
                                    <ArrowLeftIcon className="size-4" />
                                </Button>
                                <Button
                                    variant="ghost"
                                    size="icon"
                                    type="button"
                                    className="size-7 shrink-0"
                                    disabled={isLoading}
                                    onClick={() => browseTo(activeHost, '~')}
                                >
                                    <HomeIcon className="size-4" />
                                </Button>
                                <Input
                                    value={pathInput}
                                    onChange={e => setPathInput(e.target.value)}
                                    onKeyDown={e => {
                                        if (e.key === 'Enter') {
                                            e.preventDefault();
                                            browseTo(activeHost, pathInput.trim() || '~');
                                        }
                                    }}
                                    spellCheck={false}
                                    className="h-8 flex-1 font-mono text-xs"
                                />
                            </div>
                            <div className="h-[260px] space-y-0.5 overflow-y-auto rounded-md border p-1">
                                {isLoading ? (
                                    <div className="flex h-full items-center justify-center">
                                        <Loader2Icon className="size-4 animate-spin text-muted-foreground" />
                                    </div>
                                ) : (
                                    <>
                                        {browse?.parent && (
                                            <button
                                                type="button"
                                                className="flex w-full items-center gap-2 rounded px-2 py-1.5 text-left transition-colors hover:bg-muted"
                                                onClick={() => browseTo(activeHost, browse.parent!)}
                                            >
                                                <FolderOpenIcon className="size-4 shrink-0 text-muted-foreground" />
                                                <span className="flex-1 truncate text-left text-sm text-muted-foreground">..</span>
                                            </button>
                                        )}
                                        {directories.map(entry => (
                                            <button
                                                key={entry.name}
                                                type="button"
                                                className="group flex w-full items-center gap-2 rounded px-2 py-1.5 text-left transition-colors hover:bg-muted"
                                                onClick={() => browseTo(activeHost, `${browse?.path === '/' ? '' : browse?.path}/${entry.name}`)}
                                            >
                                                <FolderIcon className="size-4 shrink-0 text-muted-foreground" />
                                                <span className="flex-1 truncate text-left text-sm">{entry.name}</span>
                                                <ChevronRightIcon className="size-3.5 shrink-0 text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100" />
                                            </button>
                                        ))}
                                        {directories.length === 0 && !browse?.parent && (
                                            <p className="px-2 py-4 text-center text-xs text-muted-foreground">{t('workspace.remote.emptyDirectory')}</p>
                                        )}
                                    </>
                                )}
                            </div>
                        </>
                    )}
                </div>

                <DialogFooter>
                    <Button variant="outline" type="button" onClick={() => onOpenChange(false)}>
                        {t('common.cancel')}
                    </Button>
                    {activeHost && (
                        <Button type="button" onClick={handleConfirm} disabled={!browse || isLoading || isConfirming}>
                            {isConfirming && <Loader2Icon className="mr-1.5 size-3.5 animate-spin" />}
                            {t('workspace.remote.useThisFolder')}
                        </Button>
                    )}
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}
