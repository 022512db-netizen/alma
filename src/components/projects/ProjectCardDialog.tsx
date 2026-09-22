import { useCallback, useEffect, useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import useSWR from 'swr';
import { toast } from 'sonner';
import { Star, Pin, ExternalLink, Check, X, Plus, Trash2, Wand2, Pencil, MessagesSquare } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { useI18n, useMCPServers, useModels, useSettings, useSkills } from '@/hooks';
import { useFavoriteModels } from '@/hooks/useFavoriteModels';
import {
    chatApiClient,
    workspaceApiClient,
    type ProjectCard,
    type ProjectConfig,
    type ProjectConsultAsk,
    type ProjectResumePointer,
    type Workspace,
} from '@/services';
import { cn } from '@/lib/utils';
import { normalizeManagedAgentsSettings } from '@/lib/managedAgents';
import { mcpServerToolPrefix } from '@/lib/mcpToolNaming';
import { pickFavoriteModels } from '@/lib/modelUtils';
import { ConfigListPicker, type ConfigListOption } from './ConfigListPicker';
import { ProjectCardConsultPane } from './ProjectCardConsultPane';
import { ReferencePicker } from '@/components/references/ReferencePicker';
import type { ReferenceCandidate } from '@/lib/references/core';
import type { ChatThread } from '@/lib/newChatThreads';
import { projectConversationChronology } from '@/lib/conversationTime';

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
 * with an inline graphical editor (the `alma project config set` CLI also works).
 */
export function ProjectCardDialog({ workspace, threads, open, onClose }: ProjectCardDialogProps) {
    const chronology = useMemo(() => projectConversationChronology(threads), [threads]);
    const { t, getCurrentLanguage } = useI18n();
    const dateLocale = getCurrentLanguage();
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
    // The `@`-style reference picker drives this field now: typing searches the
    // same thread/message/object index as the composer's `@`, so nobody has to
    // hand-assemble an alma:// URI. Pasting a raw alma:// link still works.
    const [resumePickerOpen, setResumePickerOpen] = useState(false);
    const [dirty, setDirty] = useState(false);
    const [saving, setSaving] = useState(false);
    const [drafting, setDrafting] = useState(false);
    // The card-scoped consultant column (explains and suggests; never writes)
    const [consultOpen, setConsultOpen] = useState(false);
    // Run-config editor (graphical; the CLI JSON route still works)
    const [cfgEditing, setCfgEditing] = useState(false);
    const [cfgSaving, setCfgSaving] = useState(false);
    const [cfgModel, setCfgModel] = useState('');
    const [cfgEffort, setCfgEffort] = useState('');
    const [cfgAgents, setCfgAgents] = useState<string[]>([]);
    const [cfgSkills, setCfgSkills] = useState<string[]>([]);
    const [cfgRTools, setCfgRTools] = useState<string[]>([]);
    const [cfgRMcp, setCfgRMcp] = useState<string[]>([]);
    const [cfgRModels, setCfgRModels] = useState<string[]>([]);
    const [cfgRAgents, setCfgRAgents] = useState<string[]>([]);
    const [cfgRSkills, setCfgRSkills] = useState<string[]>([]);
    const [cfgTemplates, setCfgTemplates] = useState<Array<{ name: string; condition: string }>>([]);
    const { models } = useModels();
    const { favorites } = useFavoriteModels();

    // Candidates for the run-config pickers. Each list stores exactly what
    // electron/projectCard.ts matches against, so the user picks a name and
    // the boundary actually bites: managed agent profile ids, skill names,
    // built-in tool names, the MCP server's tool-key prefix, provider:model.
    const { settings } = useSettings();
    // The consultant needs the same option lists the pickers use, so load them while it is open too.
    const { skills } = useSkills(cfgEditing || consultOpen ? workspace?.path : undefined);
    const { mcpServers } = useMCPServers();
    const { data: toolCatalog } = useSWR(cfgEditing || consultOpen ? 'project-config-tool-catalog' : null, () => chatApiClient.getToolCatalog(), {
        revalidateOnFocus: false,
        dedupingInterval: 60_000,
    });
    const agentOptions = useMemo<ConfigListOption[]>(
        () => normalizeManagedAgentsSettings(settings?.agents).profiles.map(p => ({ value: p.id, label: p.name, hint: p.id !== p.name ? p.id : undefined })),
        [settings?.agents]
    );
    const skillOptions = useMemo<ConfigListOption[]>(() => {
        const seen = new Set<string>();
        const out: ConfigListOption[] = [];
        for (const sk of skills) {
            const key = sk.name.toLowerCase();
            if (seen.has(key)) continue;
            seen.add(key);
            out.push({ value: sk.name, hint: sk.source });
        }
        return out;
    }, [skills]);
    const toolOptions = useMemo<ConfigListOption[]>(
        () =>
            (toolCatalog?.tools ?? [])
                .filter(tool => !tool.name.includes('__'))
                .map(tool => ({ value: tool.name, hint: tool.description.split(/[.\n]/)[0].slice(0, 60) })),
        [toolCatalog]
    );
    const mcpOptions = useMemo<ConfigListOption[]>(() => mcpServers.map(sv => ({ value: mcpServerToolPrefix(sv.id), label: sv.name })), [mcpServers]);
    // Models in the order the composer's picker shows them: the starred ones
    // first (in the order they were starred), then each provider's models —
    // the same shelf the user arranged, not the raw catalog order (Discord
    // report: stars had no effect here).
    const modelGroups = useMemo(() => {
        const all = (models ?? []).map(m => ({
            value: `${m.providerId}:${m.id}`,
            label: m.name && m.name !== m.id ? m.name : m.id,
            providerName: m.providerName || m.providerId,
        }));
        const groups: Array<{ key: string; label: string; favorites?: boolean; models: typeof all }> = [];
        const starred = pickFavoriteModels(all, favorites);
        if (starred.length) groups.push({ key: '__favorites', label: t('chat.modelPicker.favorites'), favorites: true, models: starred });
        const byProvider = new Map<string, typeof all>();
        for (const m of all) {
            const list = byProvider.get(m.providerName) ?? [];
            list.push(m);
            byProvider.set(m.providerName, list);
        }
        for (const [providerName, list] of byProvider) groups.push({ key: providerName, label: providerName, models: list });
        return groups;
    }, [models, favorites, t]);
    const modelOptions = useMemo<ConfigListOption[]>(() => {
        const seen = new Set<string>();
        const out: ConfigListOption[] = [];
        for (const g of modelGroups) {
            for (const m of g.models) {
                if (seen.has(m.value)) continue;
                seen.add(m.value);
                out.push({ value: m.value, label: m.label, hint: m.providerName });
            }
        }
        return out;
    }, [modelGroups]);
    const modelLabel = useCallback((value: string) => modelOptions.find(o => o.value === value)?.label ?? value, [modelOptions]);

    useEffect(() => {
        if (!open) return;
        setBrief(data?.card?.brief ?? '');
        setFocus(data?.card?.focus ?? '');
        setResume(data?.card?.resume ?? []);
        setNewResumeUri('');
        setDirty(false);
    }, [open, data?.card]);

    const beginCfgEdit = useCallback(() => {
        const c = data?.config;
        setCfgModel(c?.defaultModel ?? '');
        setCfgEffort(c?.defaultReasoningEffort ?? '');
        setCfgAgents(c?.preferredAgents ?? []);
        setCfgSkills(c?.preferredSkills ?? []);
        setCfgRTools(c?.restricted?.tools ?? []);
        setCfgRMcp(c?.restricted?.mcpServers ?? []);
        setCfgRModels(c?.restricted?.models ?? []);
        setCfgRAgents(c?.restricted?.agents ?? []);
        setCfgRSkills(c?.restricted?.skills ?? []);
        setCfgTemplates(c?.completionTemplates ?? []);
        setCfgEditing(true);
    }, [data?.config]);

    const handleCfgSave = useCallback(async () => {
        if (!wsId) return;
        const list = (v: string[]) => Array.from(new Set(v.map(x => x.trim()).filter(Boolean)));
        setCfgSaving(true);
        try {
            await workspaceApiClient.saveProjectConfig(wsId, {
                preferredAgents: list(cfgAgents),
                preferredSkills: list(cfgSkills),
                defaultModel: cfgModel || undefined,
                defaultReasoningEffort: cfgEffort || undefined,
                restricted: {
                    tools: list(cfgRTools),
                    mcpServers: list(cfgRMcp),
                    models: list(cfgRModels),
                    agents: list(cfgRAgents),
                    skills: list(cfgRSkills),
                },
                completionTemplates: cfgTemplates.filter(tp => tp.name.trim() && tp.condition.trim()),
            });
            toast.success(t('projectCard.configSaved'));
            setCfgEditing(false);
            void mutate();
        } catch (err) {
            toast.error(err instanceof Error ? err.message : String(err));
        } finally {
            setCfgSaving(false);
        }
    }, [wsId, cfgAgents, cfgSkills, cfgModel, cfgEffort, cfgRTools, cfgRMcp, cfgRModels, cfgRAgents, cfgRSkills, cfgTemplates, mutate, t]);

    // Drafting lives in the consult pane: the drafter reads that conversation
    // plus whatever is in its input, and returns a proposal to confirm here.
    const handleDraft = useCallback(
        async (hint: string): Promise<boolean> => {
            if (!wsId) return false;
            setDrafting(true);
            try {
                await workspaceApiClient.draftProjectCard(wsId, hint.trim(), { fromConsult: true });
                toast.success(t('projectCard.drafted'));
                void mutate();
                return true;
            } catch (err) {
                toast.error(err instanceof Error ? err.message : String(err));
                return false;
            } finally {
                setDrafting(false);
            }
        },
        [wsId, mutate, t]
    );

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
        setResumePickerOpen(false);
        setDirty(true);
    }, [newResumeUri, t]);

    const addResumeCandidate = useCallback((cand: ReferenceCandidate) => {
        setResume(prev => (prev.some(p => p.uri === cand.uri) ? prev : [...prev, { uri: cand.uri, label: cand.title || cand.uri.replace(/^alma:\/\//, '@') }]));
        setNewResumeUri('');
        setResumePickerOpen(false);
        setDirty(true);
    }, []);

    // `@kind:` drill-down, same grammar as the composer's picker.
    const resumeSearchValue = newResumeUri.replace(/^@/, '');
    const handleResumeKindPick = useCallback((prefix: string) => {
        setNewResumeUri(`${prefix}:`);
    }, []);
    const handleResumeKindClear = useCallback(() => {
        setNewResumeUri(current => current.replace(/^@?[a-zA-Z_-]+:/, ''));
    }, []);

    // What the consultant may see: the live field values (marked as draft when
    // they differ from the saved card), the open run-config editor's state, and
    // the pick-lists. It gets nothing else and has no way to write any of it back.
    const buildConsultAsk = useCallback(
        (): Omit<ProjectConsultAsk, 'question'> => ({
            model: (cfgEditing ? cfgModel : config?.defaultModel) || undefined,
            draft: {
                card: { brief, focus, resume },
                cardDirty: dirty,
                config: cfgEditing
                    ? {
                          preferredAgents: cfgAgents,
                          preferredSkills: cfgSkills,
                          defaultModel: cfgModel || undefined,
                          defaultReasoningEffort: cfgEffort || undefined,
                          restricted: { tools: cfgRTools, mcpServers: cfgRMcp, models: cfgRModels, agents: cfgRAgents, skills: cfgRSkills },
                          completionTemplates: cfgTemplates,
                      }
                    : null,
            },
            options: { models: modelOptions, agents: agentOptions, skills: skillOptions, tools: toolOptions, mcpServers: mcpOptions },
        }),
        [
            cfgEditing,
            cfgModel,
            config?.defaultModel,
            brief,
            focus,
            resume,
            dirty,
            cfgAgents,
            cfgSkills,
            cfgEffort,
            cfgRTools,
            cfgRMcp,
            cfgRModels,
            cfgRAgents,
            cfgRSkills,
            cfgTemplates,
            modelOptions,
            agentOptions,
            skillOptions,
            toolOptions,
            mcpOptions,
        ]
    );

    if (!workspace) return null;

    const boundaryBits: string[] = [];
    const r = config?.restricted;
    if (r?.tools?.length) boundaryBits.push(`${t('projectCard.tools')}: ${r.tools.join(', ')}`);
    if (r?.mcpServers?.length) boundaryBits.push(`MCP: ${r.mcpServers.join(', ')}`);
    if (r?.models?.length) boundaryBits.push(`${t('projectCard.models')}: ${r.models.join(', ')}`);
    if (r?.agents?.length) boundaryBits.push(`${t('projectCard.agents')}: ${r.agents.join(', ')}`);

    return (
        <Dialog open={open} onOpenChange={o => !o && onClose()}>
            <DialogContent className={cn('max-h-[85vh] overflow-hidden', consultOpen ? 'sm:max-w-[960px]' : 'sm:max-w-[560px]')}>
                <div className={cn('flex max-h-[85vh] min-h-0', consultOpen && 'h-[min(85vh,760px)]')}>
                    <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-y-auto">
                        <DialogHeader>
                            <DialogTitle>{workspace.name}</DialogTitle>
                            <DialogDescription className="truncate">{workspace.path}</DialogDescription>
                            <div className="space-y-1 text-xs text-muted-foreground">
                                <div>
                                    {t('conversationTime.created')}: {new Date(workspace.createdAt).toLocaleString(dateLocale)}
                                </div>
                                {chronology.firstUserMessageAt && (
                                    <div>
                                        {t('conversationTime.firstConversation')}: {new Date(chronology.firstUserMessageAt).toLocaleString(dateLocale)}
                                    </div>
                                )}
                                {chronology.lastUserMessageAt && (
                                    <div>
                                        {t(chronology.complete ? 'conversationTime.lastConversation' : 'conversationTime.lastKnownConversation')}:{' '}
                                        {new Date(chronology.lastUserMessageAt).toLocaleString(dateLocale)}
                                    </div>
                                )}
                                {!chronology.complete && <div>{t('conversationTime.partialCoverage')}</div>}
                            </div>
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
                                    <div className="text-xs italic text-muted-foreground">
                                        {proposal.source === 'draft' && proposal.reason === 'Drafted from your consultation'
                                            ? t('projectCard.draftedFromConsult')
                                            : proposal.reason}
                                    </div>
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

                            {!proposal && !brief && !focus && !consultOpen && (
                                <p className="text-left text-xs leading-relaxed text-muted-foreground">
                                    {t('projectCard.draftIntro')}{' '}
                                    <button
                                        type="button"
                                        className="inline-flex items-center gap-1 font-medium text-foreground/80 underline-offset-2 hover:text-foreground hover:underline"
                                        onClick={() => setConsultOpen(true)}
                                    >
                                        <Wand2 size={11} />
                                        {t('projectCard.draftOpenConsult')}
                                    </button>
                                </p>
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
                                <div className="relative flex items-center gap-2">
                                    <ReferencePicker
                                        open={resumePickerOpen && !/^alma:\/\//.test(newResumeUri.trim())}
                                        onOpenChange={setResumePickerOpen}
                                        searchValue={resumeSearchValue}
                                        onSelect={addResumeCandidate}
                                        onKindPick={handleResumeKindPick}
                                        onKindClear={handleResumeKindClear}
                                        workspaceId={wsId}
                                    />
                                    <Input
                                        value={newResumeUri}
                                        onChange={e => {
                                            setNewResumeUri(e.target.value);
                                            setResumePickerOpen(true);
                                        }}
                                        onFocus={() => setResumePickerOpen(true)}
                                        placeholder={t('projectCard.resumeSearchPlaceholder')}
                                        className="h-7 flex-1 text-xs"
                                        onKeyDown={e => e.key === 'Enter' && /^alma:\/\//.test(newResumeUri.trim()) && addResume()}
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

                            <div className="space-y-1 rounded-lg border p-3 text-xs">
                                <div className="mb-1 flex items-center justify-between">
                                    <div className="flex items-center gap-1 font-medium">
                                        <Pin size={11} /> {t('projectCard.runConfig')}
                                    </div>
                                    {!cfgEditing && (
                                        <Button variant="ghost" size="icon-xs" onClick={beginCfgEdit} title={t('projectCard.editConfig')}>
                                            <Pencil size={11} />
                                        </Button>
                                    )}
                                </div>
                                {!cfgEditing ? (
                                    <>
                                        {config?.preferredAgents?.length ? (
                                            <div className="text-left">
                                                {t('projectCard.residents')}: {config.preferredAgents.join(', ')}
                                            </div>
                                        ) : null}
                                        {config?.preferredSkills?.length ? (
                                            <div className="text-left">
                                                {t('projectCard.preferredSkills')}: {config.preferredSkills.join(', ')}
                                            </div>
                                        ) : null}
                                        {config?.defaultModel && (
                                            <div className="text-left">
                                                {t('projectCard.defaults')}: {modelLabel(config.defaultModel)}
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
                                        {!config?.preferredAgents?.length &&
                                            !config?.defaultModel &&
                                            boundaryBits.length === 0 &&
                                            !config?.completionTemplates?.length && <div className="text-muted-foreground">{t('projectCard.noConfig')}</div>}
                                    </>
                                ) : (
                                    <div className="space-y-2 pt-1">
                                        <div className="grid grid-cols-2 gap-2">
                                            <label className="space-y-1">
                                                <span className="text-muted-foreground">{t('projectCard.defaultModel')}</span>
                                                <select
                                                    className="h-7 w-full rounded-md border bg-background px-1.5 text-xs"
                                                    value={cfgModel}
                                                    onChange={e => setCfgModel(e.target.value)}
                                                >
                                                    <option value="">{t('projectCard.noDefault')}</option>
                                                    {modelGroups.map(g => (
                                                        <optgroup key={g.key} label={g.favorites ? `★ ${g.label}` : g.label}>
                                                            {g.models.map(m => (
                                                                <option key={m.value} value={m.value}>
                                                                    {m.label}
                                                                </option>
                                                            ))}
                                                        </optgroup>
                                                    ))}
                                                </select>
                                            </label>
                                            <label className="space-y-1">
                                                <span className="text-muted-foreground">{t('projectCard.defaultEffort')}</span>
                                                <select
                                                    className="h-7 w-full rounded-md border bg-background px-1.5 text-xs"
                                                    value={cfgEffort}
                                                    onChange={e => setCfgEffort(e.target.value)}
                                                >
                                                    <option value="">{t('projectCard.noDefault')}</option>
                                                    {['off', 'low', 'medium', 'high', 'xhigh', 'max'].map(ef => (
                                                        <option key={ef} value={ef}>
                                                            {ef}
                                                        </option>
                                                    ))}
                                                </select>
                                            </label>
                                        </div>
                                        <div className="space-y-1">
                                            <span className="text-muted-foreground">{t('projectCard.residents')}</span>
                                            <ConfigListPicker
                                                value={cfgAgents}
                                                onChange={setCfgAgents}
                                                options={agentOptions}
                                                placeholder={t('projectCard.picker.pickAgents')}
                                            />
                                        </div>
                                        <div className="space-y-1">
                                            <span className="text-muted-foreground">{t('projectCard.preferredSkills')}</span>
                                            <ConfigListPicker
                                                value={cfgSkills}
                                                onChange={setCfgSkills}
                                                options={skillOptions}
                                                placeholder={t('projectCard.picker.pickSkills')}
                                            />
                                        </div>
                                        <div className="space-y-1">
                                            <span className="text-muted-foreground">{t('projectCard.boundaryEditor')}</span>
                                            <div className="grid grid-cols-2 gap-2">
                                                <ConfigListPicker
                                                    value={cfgRTools}
                                                    onChange={setCfgRTools}
                                                    options={toolOptions}
                                                    placeholder={`${t('projectCard.tools')}: ${t('projectCard.picker.unrestricted')}`}
                                                />
                                                <ConfigListPicker
                                                    value={cfgRMcp}
                                                    onChange={setCfgRMcp}
                                                    options={mcpOptions}
                                                    placeholder={`MCP: ${t('projectCard.picker.unrestricted')}`}
                                                />
                                                <ConfigListPicker
                                                    value={cfgRModels}
                                                    onChange={setCfgRModels}
                                                    options={modelOptions}
                                                    placeholder={`${t('projectCard.models')}: ${t('projectCard.picker.unrestricted')}`}
                                                />
                                                <ConfigListPicker
                                                    value={cfgRAgents}
                                                    onChange={setCfgRAgents}
                                                    options={agentOptions}
                                                    placeholder={`${t('projectCard.agents')}: ${t('projectCard.picker.unrestricted')}`}
                                                />
                                                <ConfigListPicker
                                                    value={cfgRSkills}
                                                    onChange={setCfgRSkills}
                                                    options={skillOptions}
                                                    placeholder={`${t('projectCard.skillsLabel')}: ${t('projectCard.picker.unrestricted')}`}
                                                />
                                            </div>
                                            <p className="text-muted-foreground">{t('projectCard.boundaryEditorHint')}</p>
                                        </div>
                                        <div className="space-y-1">
                                            <span className="text-muted-foreground">{t('projectCard.templates')}</span>
                                            {cfgTemplates.map((tp, i) => (
                                                <div key={i} className="flex items-center gap-1.5">
                                                    <Input
                                                        value={tp.name}
                                                        onChange={e =>
                                                            setCfgTemplates(prev => prev.map((x, j) => (j === i ? { ...x, name: e.target.value } : x)))
                                                        }
                                                        placeholder={t('projectCard.templateName')}
                                                        className="h-7 w-32 text-xs"
                                                    />
                                                    <Input
                                                        value={tp.condition}
                                                        onChange={e =>
                                                            setCfgTemplates(prev => prev.map((x, j) => (j === i ? { ...x, condition: e.target.value } : x)))
                                                        }
                                                        placeholder={t('projectCard.templateCondition')}
                                                        className="h-7 flex-1 text-xs"
                                                    />
                                                    <Button
                                                        variant="ghost"
                                                        size="icon-xs"
                                                        onClick={() => setCfgTemplates(prev => prev.filter((_, j) => j !== i))}
                                                    >
                                                        <Trash2 size={11} />
                                                    </Button>
                                                </div>
                                            ))}
                                            <Button
                                                variant="outline"
                                                size="sm"
                                                className="h-6 gap-1 text-xs"
                                                onClick={() => setCfgTemplates(prev => [...prev, { name: '', condition: '' }])}
                                            >
                                                <Plus size={11} /> {t('projectCard.addTemplate')}
                                            </Button>
                                        </div>
                                        <div className="flex justify-end gap-2 pt-1">
                                            <Button variant="outline" size="sm" onClick={() => setCfgEditing(false)}>
                                                {t('projectCard.cancel')}
                                            </Button>
                                            <Button size="sm" disabled={cfgSaving} onClick={() => void handleCfgSave()}>
                                                {t('projectCard.saveConfig')}
                                            </Button>
                                        </div>
                                    </div>
                                )}
                            </div>
                        </div>
                        <DialogFooter className="mt-auto sm:justify-between">
                            <Button
                                variant={consultOpen ? 'secondary' : 'ghost'}
                                size="sm"
                                className="text-muted-foreground"
                                onClick={() => setConsultOpen(v => !v)}
                                aria-pressed={consultOpen}
                                title={t('projectCard.consult.paneSubtitle')}
                            >
                                <MessagesSquare size={14} />
                                {t('projectCard.consult.title')}
                            </Button>
                            <div className="flex gap-2">
                                <Button variant="outline" onClick={onClose}>
                                    {t('projectCard.close')}
                                </Button>
                                <Button onClick={() => void handleSave()} disabled={!dirty || saving}>
                                    {t('projectCard.confirmSave')}
                                </Button>
                            </div>
                        </DialogFooter>
                    </div>
                    {consultOpen && wsId && (
                        <ProjectCardConsultPane
                            workspaceId={wsId}
                            buildAsk={buildConsultAsk}
                            hasDraft={dirty || cfgEditing}
                            cardEmpty={!proposal && !brief && !focus}
                            drafting={drafting}
                            onDraft={handleDraft}
                            onClose={() => setConsultOpen(false)}
                        />
                    )}
                </div>
            </DialogContent>
        </Dialog>
    );
}
