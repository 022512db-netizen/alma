import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import useSWR from 'swr';
import { toast } from 'sonner';
import { Star, ExternalLink, Check, X, Plus, Trash2, Wand2, Pencil, MessagesSquare } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { Label } from '@/components/ui/label';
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
import { ProjectIdentity } from './ProjectIdentity';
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
    const resumeInputRef = useRef<HTMLInputElement>(null);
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
    const configRows: Array<{ label: string; value: string }> = [];
    if (config?.preferredAgents?.length) configRows.push({ label: t('projectCard.residents'), value: config.preferredAgents.join(', ') });
    if (config?.preferredSkills?.length) configRows.push({ label: t('projectCard.preferredSkills'), value: config.preferredSkills.join(', ') });
    if (config?.defaultModel)
        configRows.push({
            label: t('projectCard.defaults'),
            value: `${modelLabel(config.defaultModel)}${config.defaultReasoningEffort ? ` · ${config.defaultReasoningEffort}` : ''}`,
        });
    if (boundaryBits.length) configRows.push({ label: t('projectCard.boundary'), value: boundaryBits.join(' · ') });
    if (config?.completionTemplates?.length)
        configRows.push({ label: t('projectCard.templates'), value: config.completionTemplates.map(tp => tp.name).join(', ') });

    return (
        <Dialog open={open} onOpenChange={o => !o && onClose()}>
            <DialogContent className={cn('max-h-[85vh] overflow-hidden', consultOpen ? 'sm:max-w-[960px]' : 'sm:max-w-[560px]')}>
                <div className={cn('flex max-h-[85vh] min-h-0', consultOpen && 'h-[min(85vh,760px)]')}>
                    <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-y-auto">
                        <DialogHeader className="pb-4">
                            <DialogTitle>
                                <ProjectIdentity workspace={workspace} />
                            </DialogTitle>
                            <DialogDescription className="truncate text-xs">{workspace.path}</DialogDescription>
                            <p className="text-left text-xs leading-relaxed text-muted-foreground">
                                {[
                                    `${t('conversationTime.created')} ${new Date(workspace.createdAt).toLocaleDateString(dateLocale)}`,
                                    chronology.firstUserMessageAt &&
                                        `${t('conversationTime.firstConversation')} ${new Date(chronology.firstUserMessageAt).toLocaleDateString(dateLocale)}`,
                                    chronology.lastUserMessageAt &&
                                        `${t(chronology.complete ? 'conversationTime.lastConversation' : 'conversationTime.lastKnownConversation')} ${new Date(chronology.lastUserMessageAt).toLocaleString(dateLocale)}`,
                                    !chronology.complete && t('conversationTime.partialCoverage'),
                                ]
                                    .filter(Boolean)
                                    .join(' · ')}
                            </p>
                        </DialogHeader>
                        <div className="space-y-6 px-5 pb-2">
                            {proposal && (
                                <div className="space-y-2 rounded-md border p-3">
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
                                    <div className="text-xs text-muted-foreground">
                                        {proposal.source === 'draft' && proposal.reason === 'Drafted from your consultation'
                                            ? t('projectCard.draftedFromConsult')
                                            : proposal.reason}
                                    </div>
                                    <div className="flex justify-end gap-2 pt-1">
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
                                // A flex row, not inline text: an inline-flex button takes its
                                // baseline from the icon and sat higher than the sentence.
                                <p className="flex flex-wrap items-center gap-x-1 gap-y-1 text-left text-xs leading-relaxed text-muted-foreground">
                                    <span>{t('projectCard.draftIntro')}</span>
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

                            <div>
                                <Label htmlFor="project-card-brief">{t('projectCard.brief')}</Label>
                                <Textarea
                                    id="project-card-brief"
                                    value={brief}
                                    onChange={e => {
                                        setBrief(e.target.value);
                                        setDirty(true);
                                    }}
                                    placeholder={t('projectCard.briefPlaceholder')}
                                    rows={2}
                                />
                            </div>
                            <div>
                                <Label htmlFor="project-card-focus">{t('projectCard.focus')}</Label>
                                <Textarea
                                    id="project-card-focus"
                                    value={focus}
                                    onChange={e => {
                                        setFocus(e.target.value);
                                        setDirty(true);
                                    }}
                                    placeholder={t('projectCard.focusPlaceholder')}
                                    rows={2}
                                />
                            </div>

                            <div>
                                <Label className="mb-3">{t('projectCard.resume')}</Label>
                                {resume.length > 0 && (
                                    <div className="-mx-2 mb-2">
                                        {resume.map((p, i) => (
                                            <div key={`${p.uri}-${i}`} className="group flex items-center gap-1 rounded-md pr-1 hover:bg-muted">
                                                <button
                                                    type="button"
                                                    className="flex min-w-0 flex-1 items-center gap-2 px-2 py-1.5 text-left text-sm"
                                                    onClick={() => openUri(p.uri)}
                                                    title={p.uri}
                                                >
                                                    <ExternalLink size={12} className="shrink-0 text-muted-foreground" />
                                                    <span className="flex-1 truncate text-left">{p.label}</span>
                                                </button>
                                                <Button
                                                    variant="ghost"
                                                    size="icon-xs"
                                                    className="opacity-0 group-hover:opacity-100 focus-visible:opacity-100"
                                                    onClick={() => {
                                                        setResume(prev => prev.filter((_, j) => j !== i));
                                                        setDirty(true);
                                                    }}
                                                >
                                                    <Trash2 size={12} />
                                                </Button>
                                            </div>
                                        ))}
                                    </div>
                                )}
                                <div className="relative flex items-center gap-2">
                                    <ReferencePicker
                                        open={resumePickerOpen && !/^alma:\/\//.test(newResumeUri.trim())}
                                        onOpenChange={setResumePickerOpen}
                                        searchValue={resumeSearchValue}
                                        onSelect={addResumeCandidate}
                                        onKindPick={handleResumeKindPick}
                                        onKindClear={handleResumeKindClear}
                                        workspaceId={wsId}
                                        inputRef={resumeInputRef}
                                    />
                                    <Input
                                        ref={resumeInputRef}
                                        value={newResumeUri}
                                        onChange={e => {
                                            setNewResumeUri(e.target.value);
                                            setResumePickerOpen(true);
                                        }}
                                        onFocus={() => setResumePickerOpen(true)}
                                        placeholder={t('projectCard.resumeSearchPlaceholder')}
                                        className="flex-1"
                                        onKeyDown={e => e.key === 'Enter' && /^alma:\/\//.test(newResumeUri.trim()) && addResume()}
                                    />
                                    {/^alma:\/\//.test(newResumeUri.trim()) && (
                                        <Button variant="outline" size="icon" onClick={addResume} title={t('projectCard.addResume')}>
                                            <Plus size={14} />
                                        </Button>
                                    )}
                                </div>
                                {resume.length === 0 && <p className="mt-2 text-left text-xs text-muted-foreground">{t('projectCard.resumeEmpty')}</p>}
                            </div>

                            {starred.length > 0 && (
                                <div>
                                    <Label className="mb-3 flex items-center gap-1.5">
                                        <Star size={12} className="text-amber-500" /> {t('projectCard.starred')}
                                    </Label>
                                    <div className="-mx-2">
                                        {starred.map(th => (
                                            <button
                                                key={th.id}
                                                type="button"
                                                className="block w-full truncate rounded-md px-2 py-1.5 text-left text-sm hover:bg-muted"
                                                onClick={() => {
                                                    navigate(`/chat/${th.id}`);
                                                    onClose();
                                                }}
                                            >
                                                {th.title}
                                            </button>
                                        ))}
                                    </div>
                                </div>
                            )}

                            <div className="border-t pt-5">
                                <div className="mb-3 flex items-center justify-between">
                                    <Label>{t('projectCard.runConfig')}</Label>
                                    {!cfgEditing && (
                                        <Button variant="ghost" size="icon-xs" onClick={beginCfgEdit} title={t('projectCard.editConfig')}>
                                            <Pencil size={12} />
                                        </Button>
                                    )}
                                </div>
                                {!cfgEditing ? (
                                    configRows.length > 0 ? (
                                        <dl className="grid grid-cols-[max-content_1fr] gap-x-6 gap-y-2 text-sm">
                                            {configRows.map(row => (
                                                <div key={row.label} className="contents">
                                                    <dt className="text-muted-foreground">{row.label}</dt>
                                                    <dd className="min-w-0 break-words text-left">{row.value}</dd>
                                                </div>
                                            ))}
                                        </dl>
                                    ) : (
                                        <p className="text-left text-sm text-muted-foreground">{t('projectCard.noConfig')}</p>
                                    )
                                ) : (
                                    <div className="space-y-4">
                                        <div className="grid grid-cols-2 gap-3">
                                            <label className="block text-sm">
                                                <span className="mb-2 block text-xs text-muted-foreground">{t('projectCard.defaultModel')}</span>
                                                <select
                                                    className="h-9 w-full rounded-md border bg-background px-2 text-sm"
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
                                            <label className="block text-sm">
                                                <span className="mb-2 block text-xs text-muted-foreground">{t('projectCard.defaultEffort')}</span>
                                                <select
                                                    className="h-9 w-full rounded-md border bg-background px-2 text-sm"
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
                                        <div>
                                            <span className="mb-2 block text-xs text-muted-foreground">{t('projectCard.residents')}</span>
                                            <ConfigListPicker
                                                value={cfgAgents}
                                                onChange={setCfgAgents}
                                                options={agentOptions}
                                                placeholder={t('projectCard.picker.pickAgents')}
                                            />
                                        </div>
                                        <div>
                                            <span className="mb-2 block text-xs text-muted-foreground">{t('projectCard.preferredSkills')}</span>
                                            <ConfigListPicker
                                                value={cfgSkills}
                                                onChange={setCfgSkills}
                                                options={skillOptions}
                                                placeholder={t('projectCard.picker.pickSkills')}
                                            />
                                        </div>
                                        <div>
                                            <span className="mb-2 block text-xs text-muted-foreground">{t('projectCard.boundaryEditor')}</span>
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
                                            <p className="mt-2 text-left text-xs text-muted-foreground">{t('projectCard.boundaryEditorHint')}</p>
                                        </div>
                                        <div>
                                            <span className="mb-2 block text-xs text-muted-foreground">{t('projectCard.templates')}</span>
                                            {cfgTemplates.map((tp, i) => (
                                                <div key={i} className="mb-2 flex items-center gap-2">
                                                    <Input
                                                        value={tp.name}
                                                        onChange={e =>
                                                            setCfgTemplates(prev => prev.map((x, j) => (j === i ? { ...x, name: e.target.value } : x)))
                                                        }
                                                        placeholder={t('projectCard.templateName')}
                                                        className="w-32"
                                                    />
                                                    <Input
                                                        value={tp.condition}
                                                        onChange={e =>
                                                            setCfgTemplates(prev => prev.map((x, j) => (j === i ? { ...x, condition: e.target.value } : x)))
                                                        }
                                                        placeholder={t('projectCard.templateCondition')}
                                                        className="flex-1"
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
                                                variant="ghost"
                                                size="sm"
                                                className="-ml-2 gap-1.5 text-muted-foreground"
                                                onClick={() => setCfgTemplates(prev => [...prev, { name: '', condition: '' }])}
                                            >
                                                <Plus size={13} /> {t('projectCard.addTemplate')}
                                            </Button>
                                        </div>
                                        <div className="flex justify-end gap-2">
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
                            {consultOpen ? (
                                <span />
                            ) : (
                                <Button
                                    variant="ghost"
                                    size="sm"
                                    className="-ml-3 gap-1.5 text-muted-foreground"
                                    onClick={() => setConsultOpen(true)}
                                    title={t('projectCard.consult.paneSubtitle')}
                                >
                                    <MessagesSquare size={14} />
                                    {t('projectCard.consult.title')}
                                </Button>
                            )}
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
