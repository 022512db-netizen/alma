import { useCallback, useEffect, useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import useSWR from 'swr';
import { toast } from 'sonner';
import { Star, Pin, ExternalLink, Check, X, Plus, Trash2 } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { useI18n } from '@/hooks';
import { workspaceApiClient, type ProjectCard, type ProjectConfig, type ProjectResumePointer, type Workspace } from '@/services';
import type { ChatThread } from '@/lib/newChatThreads';

interface ProjectCardDialogProps {
    workspace: Workspace | null;
    threads: ChatThread[];
    open: boolean;
    onClose: () => void;
}

/**
 * The project card: a months-long project's stable entry — what it is, where
 * it stands, where to pick it up — over the real folder, without touching it.
 * Confirmed state is the user's; an agent proposal renders as a pending diff
 * with accept/dismiss. The run configuration (defaults & boundary) is shown
 * as a summary; edits go through `alma project config set` for now.
 */
export function ProjectCardDialog({ workspace, threads, open, onClose }: ProjectCardDialogProps) {
    const { t } = useI18n();
    const navigate = useNavigate();
    const wsId = workspace?.id ?? null;

    const { data, mutate } = useSWR<{ card: ProjectCard | null; config: ProjectConfig | null }>(
        open && wsId ? ['project-card', wsId] : null,
        () => workspaceApiClient.getProjectCard(wsId as string),
        { revalidateOnFocus: false, dedupingInterval: 3000 }
    );

    const [brief, setBrief] = useState('');
    const [focus, setFocus] = useState('');
    const [resume, setResume] = useState<ProjectResumePointer[]>([]);
    const [newResumeUri, setNewResumeUri] = useState('');
    const [dirty, setDirty] = useState(false);
    const [saving, setSaving] = useState(false);

    useEffect(() => {
        if (!open) return;
        setBrief(data?.card?.brief ?? '');
        setFocus(data?.card?.focus ?? '');
        setResume(data?.card?.resume ?? []);
        setNewResumeUri('');
        setDirty(false);
    }, [open, data?.card]);

    const starred = useMemo(() => threads.filter(th => th.isFavoritePinned), [threads]);
    const config = data?.config ?? null;
    const proposal = data?.card?.proposal ?? null;

    const openUri = useCallback(
        (uri: string) => {
            const m = /^alma:\/\/thread\/([^/]+)/.exec(uri);
            if (m) {
                navigate(`/chat/${m[1]}`);
                onClose();
                return;
            }
            const msg = /^alma:\/\/message\/([^/]+)\//.exec(uri);
            if (msg) {
                navigate(`/chat/${msg[1]}`);
                onClose();
                return;
            }
            // Other kinds: copy the URI so it can be @-mentioned.
            void navigator.clipboard?.writeText(`@[${uri}](${uri})`).then(() => toast.success(t('projectCard.uriCopied')));
        },
        [navigate, onClose, t]
    );

    const handleSave = useCallback(async () => {
        if (!wsId) return;
        setSaving(true);
        try {
            await workspaceApiClient.saveProjectCard(wsId, { brief: brief.trim(), focus: focus.trim(), resume });
            toast.success(t('projectCard.saved'));
            setDirty(false);
            void mutate();
        } catch (err) {
            toast.error(err instanceof Error ? err.message : String(err));
        } finally {
            setSaving(false);
        }
    }, [wsId, brief, focus, resume, mutate, t]);

    const handleProposal = useCallback(
        async (accept: boolean) => {
            if (!wsId) return;
            try {
                await workspaceApiClient.resolveProjectCardProposal(wsId, accept);
                toast.success(accept ? t('projectCard.proposalAccepted') : t('projectCard.proposalDismissed'));
                void mutate();
            } catch (err) {
                toast.error(err instanceof Error ? err.message : String(err));
            }
        },
        [wsId, mutate, t]
    );

    const addResume = useCallback(() => {
        const uri = newResumeUri.trim();
        if (!/^alma:\/\//.test(uri)) {
            toast.error(t('projectCard.invalidUri'));
            return;
        }
        setResume(prev => [...prev, { uri, label: uri.replace(/^alma:\/\//, '@') }]);
        setNewResumeUri('');
        setDirty(true);
    }, [newResumeUri, t]);

    if (!workspace) return null;

    const boundaryBits: string[] = [];
    const r = config?.restricted;
    if (r?.tools?.length) boundaryBits.push(`${t('projectCard.tools')}: ${r.tools.join(', ')}`);
    if (r?.mcpServers?.length) boundaryBits.push(`MCP: ${r.mcpServers.join(', ')}`);
    if (r?.models?.length) boundaryBits.push(`${t('projectCard.models')}: ${r.models.join(', ')}`);
    if (r?.agents?.length) boundaryBits.push(`${t('projectCard.agents')}: ${r.agents.join(', ')}`);

    return (
        <Dialog open={open} onOpenChange={o => !o && onClose()}>
            <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-[560px]">
                <DialogHeader>
                    <DialogTitle>{workspace.name}</DialogTitle>
                    <DialogDescription className="truncate">{workspace.path}</DialogDescription>
                </DialogHeader>
                <div className="space-y-4 px-6 py-2">
                    {proposal && (
                        <div className="space-y-2 rounded-lg border border-amber-500/40 bg-amber-500/5 p-3">
                            <div className="text-xs font-medium text-amber-600 dark:text-amber-400">{t('projectCard.pendingProposal')}</div>
                            {proposal.brief && (
                                <div className="text-sm">
                                    <span className="text-muted-foreground">{t('projectCard.brief')}: </span>
                                    {proposal.brief}
                                </div>
                            )}
                            {proposal.focus && (
                                <div className="text-sm">
                                    <span className="text-muted-foreground">{t('projectCard.focus')}: </span>
                                    {proposal.focus}
                                </div>
                            )}
                            {proposal.resume?.map(p => (
                                <div key={p.uri} className="truncate text-left text-xs text-muted-foreground">
                                    → {p.label} ({p.uri})
                                </div>
                            ))}
                            <div className="text-xs italic text-muted-foreground">{proposal.reason}</div>
                            <div className="flex justify-end gap-2">
                                <Button variant="outline" size="sm" className="gap-1" onClick={() => void handleProposal(false)}>
                                    <X size={12} /> {t('projectCard.dismiss')}
                                </Button>
                                <Button size="sm" className="gap-1" onClick={() => void handleProposal(true)}>
                                    <Check size={12} /> {t('projectCard.accept')}
                                </Button>
                            </div>
                        </div>
                    )}

                    <div className="space-y-1.5">
                        <label className="text-sm font-medium">{t('projectCard.brief')}</label>
                        <Textarea
                            value={brief}
                            onChange={e => {
                                setBrief(e.target.value);
                                setDirty(true);
                            }}
                            placeholder={t('projectCard.briefPlaceholder')}
                            rows={2}
                        />
                    </div>
                    <div className="space-y-1.5">
                        <label className="text-sm font-medium">{t('projectCard.focus')}</label>
                        <Textarea
                            value={focus}
                            onChange={e => {
                                setFocus(e.target.value);
                                setDirty(true);
                            }}
                            placeholder={t('projectCard.focusPlaceholder')}
                            rows={2}
                        />
                    </div>

                    <div className="space-y-1.5">
                        <label className="text-sm font-medium">{t('projectCard.resume')}</label>
                        {resume.length === 0 && <p className="text-xs text-muted-foreground">{t('projectCard.resumeEmpty')}</p>}
                        {resume.map((p, i) => (
                            <div key={`${p.uri}-${i}`} className="flex items-center gap-2">
                                <button
                                    type="button"
                                    className="flex min-w-0 flex-1 items-center gap-1.5 rounded-md border px-2 py-1 text-left text-xs hover:bg-muted"
                                    onClick={() => openUri(p.uri)}
                                    title={p.uri}
                                >
                                    <ExternalLink size={11} className="shrink-0 text-muted-foreground" />
                                    <span className="truncate">{p.label}</span>
                                </button>
                                <Button
                                    variant="ghost"
                                    size="icon-xs"
                                    onClick={() => {
                                        setResume(prev => prev.filter((_, j) => j !== i));
                                        setDirty(true);
                                    }}
                                >
                                    <Trash2 size={12} />
                                </Button>
                            </div>
                        ))}
                        <div className="flex items-center gap-2">
                            <Input
                                value={newResumeUri}
                                onChange={e => setNewResumeUri(e.target.value)}
                                placeholder="alma://thread/…"
                                className="h-7 flex-1 font-mono text-xs"
                                onKeyDown={e => e.key === 'Enter' && addResume()}
                            />
                            <Button variant="outline" size="icon-xs" onClick={addResume} title={t('projectCard.addResume')}>
                                <Plus size={12} />
                            </Button>
                        </div>
                    </div>

                    {starred.length > 0 && (
                        <div className="space-y-1.5">
                            <label className="flex items-center gap-1 text-sm font-medium">
                                <Star size={12} className="text-amber-500" /> {t('projectCard.starred')}
                            </label>
                            {starred.map(th => (
                                <button
                                    key={th.id}
                                    type="button"
                                    className="block w-full truncate rounded-md border px-2 py-1 text-left text-xs hover:bg-muted"
                                    onClick={() => {
                                        navigate(`/chat/${th.id}`);
                                        onClose();
                                    }}
                                >
                                    {th.title}
                                </button>
                            ))}
                        </div>
                    )}

                    {(config?.preferredAgents?.length || config?.defaultModel || boundaryBits.length > 0 || config?.completionTemplates?.length) && (
                        <div className="space-y-1 rounded-lg border p-3 text-xs">
                            <div className="mb-1 flex items-center gap-1 font-medium">
                                <Pin size={11} /> {t('projectCard.runConfig')}
                            </div>
                            {config?.preferredAgents?.length ? (
                                <div className="text-left">
                                    {t('projectCard.residents')}: {config.preferredAgents.join(', ')}
                                </div>
                            ) : null}
                            {config?.defaultModel && (
                                <div className="text-left">
                                    {t('projectCard.defaults')}: {config.defaultModel}
                                    {config.defaultReasoningEffort ? ` · ${config.defaultReasoningEffort}` : ''}
                                </div>
                            )}
                            {boundaryBits.length > 0 && (
                                <div className="text-left">
                                    {t('projectCard.boundary')}: {boundaryBits.join(' | ')}
                                </div>
                            )}
                            {config?.completionTemplates?.length ? (
                                <div className="text-left">
                                    {t('projectCard.templates')}: {config.completionTemplates.map(tp => tp.name).join(', ')}
                                </div>
                            ) : null}
                            <div className="pt-1 text-muted-foreground">{t('projectCard.configHint')}</div>
                        </div>
                    )}
                </div>
                <DialogFooter>
                    <Button variant="outline" onClick={onClose}>
                        {t('projectCard.close')}
                    </Button>
                    <Button onClick={() => void handleSave()} disabled={!dirty || saving}>
                        {t('projectCard.confirmSave')}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}
