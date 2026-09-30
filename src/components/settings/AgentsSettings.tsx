import { useEffect, useMemo, useState } from 'react';
import { ArrowRight, Bot, CheckCircle2, Plus, RotateCcw, Sparkles, Trash2 } from 'lucide-react';
import { useI18n } from '@/hooks';
import { AppSettings } from '@/types';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { Textarea } from '@/components/ui/textarea';
import { AgentModelSelector } from '@/components/settings/AgentModelSelector';
import { cn } from '@/lib/utils';
import {
    DEFAULT_MANAGED_AGENT_PROFILES,
    MANAGED_AGENT_CATEGORY_META,
    MANAGED_AGENT_EXECUTION_MODE_META,
    createCustomManagedAgentProfile,
    formatAgentLines,
    getManagedAgentById,
    normalizeManagedAgentsSettings,
    parseAgentLines,
    type AgentOrchestrationSettings,
    type ManagedAgentCategory,
    type ManagedAgentExecutionMode,
    type ManagedAgentProfile,
    type SubagentFastMode,
} from '@/lib/managedAgents';

interface AgentsSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
    onNavigateToProviders?: () => void;
}

const executionModeEntries = Object.entries(MANAGED_AGENT_EXECUTION_MODE_META) as Array<[ManagedAgentExecutionMode, { label: string; description: string }]>;

function cloneProfile(profile: ManagedAgentProfile): ManagedAgentProfile {
    return {
        ...profile,
        focus: [...profile.focus],
        delegatesTo: [...profile.delegatesTo],
    };
}

function buildRestoredProfiles(currentProfiles: ManagedAgentProfile[]): ManagedAgentProfile[] {
    const customProfiles = currentProfiles.filter(profile => !profile.builtIn).map(cloneProfile);
    return [...DEFAULT_MANAGED_AGENT_PROFILES.map(cloneProfile), ...customProfiles];
}

function getCategoryLabel(category: ManagedAgentCategory): string {
    return MANAGED_AGENT_CATEGORY_META[category]?.label || 'Custom';
}

export function AgentsSettings({ settings, onUpdate, onNavigateToProviders }: AgentsSettingsProps) {
    const { t } = useI18n();
    const orchestration = useMemo(() => normalizeManagedAgentsSettings(settings.agents), [settings.agents]);
    const [selectedAgentId, setSelectedAgentId] = useState(orchestration.profiles[0]?.id ?? '');

    useEffect(() => {
        if (!orchestration.profiles.some(profile => profile.id === selectedAgentId)) {
            setSelectedAgentId(orchestration.profiles[0]?.id ?? '');
        }
    }, [orchestration.profiles, selectedAgentId]);

    const selectedProfile = orchestration.profiles.find(profile => profile.id === selectedAgentId) || orchestration.profiles[0];
    const enabledCount = orchestration.profiles.filter(profile => profile.enabled).length;
    const customCount = orchestration.profiles.filter(profile => !profile.builtIn).length;
    const activeDelegationLinks = orchestration.profiles.reduce((count, profile) => count + profile.delegatesTo.length, 0);
    const delegationSummary = selectedProfile?.delegatesTo.length
        ? selectedProfile.delegatesTo.map(targetId => getManagedAgentById(orchestration, targetId)?.name || targetId).join(', ')
        : t('settings.agents.noDelegates', 'This specialist currently has no explicit handoff targets.');

    const commitAgents = (nextAgents: AgentOrchestrationSettings) => {
        onUpdate({
            agents: normalizeManagedAgentsSettings(nextAgents),
        });
    };

    const updateProfile = (agentId: string, updater: (profile: ManagedAgentProfile) => ManagedAgentProfile) => {
        commitAgents({
            ...orchestration,
            profiles: orchestration.profiles.map(profile => (profile.id === agentId ? updater(cloneProfile(profile)) : cloneProfile(profile))),
        });
    };

    const updateSelectedProfile = <K extends keyof ManagedAgentProfile>(field: K, value: ManagedAgentProfile[K]) => {
        if (!selectedProfile) return;
        updateProfile(selectedProfile.id, profile => ({
            ...profile,
            [field]: value,
        }));
    };

    const toggleDelegateTarget = (targetId: string) => {
        if (!selectedProfile || targetId === selectedProfile.id) return;

        updateProfile(selectedProfile.id, profile => {
            const delegatesTo = profile.delegatesTo.includes(targetId) ? profile.delegatesTo.filter(id => id !== targetId) : [...profile.delegatesTo, targetId];

            return {
                ...profile,
                delegatesTo,
            };
        });
    };

    const addCustomAgent = () => {
        const candidate = createCustomManagedAgentProfile(`custom-agent-${customCount + 1}`);
        const next = normalizeManagedAgentsSettings({
            ...orchestration,
            profiles: [...orchestration.profiles.map(cloneProfile), candidate],
        });
        setSelectedAgentId(candidate.id);
        commitAgents(next);
    };

    const deleteSelectedAgent = () => {
        if (!selectedProfile || selectedProfile.builtIn) return;
        const remainingProfiles = orchestration.profiles.filter(profile => profile.id !== selectedProfile.id).map(cloneProfile);
        const next = normalizeManagedAgentsSettings({
            ...orchestration,
            profiles: remainingProfiles,
        });
        setSelectedAgentId(next.profiles[0]?.id ?? '');
        commitAgents(next);
    };

    const restoreBuiltIns = () => {
        const next = normalizeManagedAgentsSettings({
            ...orchestration,
            profiles: buildRestoredProfiles(orchestration.profiles),
        });
        commitAgents(next);
    };

    const resetSelectedBuiltIn = () => {
        if (!selectedProfile?.builtIn) return;
        const restored = DEFAULT_MANAGED_AGENT_PROFILES.find(profile => profile.id === selectedProfile.id);
        if (!restored) return;

        updateProfile(selectedProfile.id, () => cloneProfile(restored));
    };

    return (
        <div className="space-y-6">
            <Card className="overflow-hidden shadow-sm">
                <CardContent className="px-6 py-6 sm:px-8">
                    <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_340px]">
                        <div className="space-y-5">
                            <div className="inline-flex items-center gap-2 rounded-full border border-black/10 bg-white/55 px-3 py-1 text-xs font-medium tracking-[0.18em] text-foreground/70 uppercase dark:border-white/10 dark:bg-white/5 dark:text-white/75">
                                <Sparkles className="size-3.5" />
                                {t('settings.agents.kicker', 'Agent Crew')}
                            </div>
                            <div className="space-y-3">
                                <div className="flex flex-wrap items-center gap-3">
                                    <h3 className="text-3xl font-semibold tracking-tight text-foreground">{t('settings.agents.title')}</h3>
                                    <Badge className="rounded-full bg-black/85 px-3 py-1 text-[11px] tracking-[0.2em] text-white uppercase hover:bg-black/85 dark:bg-white/12 dark:text-white">
                                        {t('settings.agents.tagline', 'Delegate with intent')}
                                    </Badge>
                                </div>
                                <p className="max-w-2xl text-sm leading-6 text-foreground/75 dark:text-white/70">
                                    {t(
                                        'settings.agents.description',
                                        'Define a specialist roster for Alma. These managed agents sit above raw subagent types, so a subagent can hand work to Designer, Product Manager, Developer, Researcher, or Operator with a clearer brief and execution lane.'
                                    )}
                                </p>
                            </div>
                            <div className="grid gap-3 sm:grid-cols-3">
                                <div className="rounded-2xl border border-black/10 bg-white/55 p-4 dark:border-white/10 dark:bg-white/5">
                                    <div className="text-[11px] uppercase tracking-[0.2em] text-foreground/55 dark:text-white/50">
                                        {t('settings.agents.stats.active', 'Active specialists')}
                                    </div>
                                    <div className="mt-2 text-3xl font-semibold">{enabledCount}</div>
                                    <p className="mt-1 text-xs text-foreground/60 dark:text-white/55">
                                        {t('settings.agents.stats.activeHint', 'Profiles available for routing right now.')}
                                    </p>
                                </div>
                                <div className="rounded-2xl border border-black/10 bg-white/55 p-4 dark:border-white/10 dark:bg-white/5">
                                    <div className="text-[11px] uppercase tracking-[0.2em] text-foreground/55 dark:text-white/50">
                                        {t('settings.agents.stats.links', 'Delegation links')}
                                    </div>
                                    <div className="mt-2 text-3xl font-semibold">{activeDelegationLinks}</div>
                                    <p className="mt-1 text-xs text-foreground/60 dark:text-white/55">
                                        {t('settings.agents.stats.linksHint', 'Explicit handoff paths between specialists.')}
                                    </p>
                                </div>
                                <div className="rounded-2xl border border-black/10 bg-white/55 p-4 dark:border-white/10 dark:bg-white/5">
                                    <div className="text-[11px] uppercase tracking-[0.2em] text-foreground/55 dark:text-white/50">
                                        {t('settings.agents.stats.custom', 'Custom profiles')}
                                    </div>
                                    <div className="mt-2 text-3xl font-semibold">{customCount}</div>
                                    <p className="mt-1 text-xs text-foreground/60 dark:text-white/55">
                                        {t('settings.agents.stats.customHint', 'Additional roles beyond the built-in crew.')}
                                    </p>
                                </div>
                            </div>
                        </div>

                        <div className="rounded-[28px] border border-black/10 bg-white/65 p-5 shadow-sm backdrop-blur-sm dark:border-white/10 dark:bg-black/20">
                            <div className="flex items-start justify-between gap-4">
                                <div>
                                    <div className="text-sm font-medium">{t('settings.agents.controlRing', 'Control ring')}</div>
                                    <p className="mt-1 text-xs leading-5 text-muted-foreground">
                                        {t(
                                            'settings.agents.controlRingDesc',
                                            'Turn orchestration on for the whole app, then decide whether spawned subagents may delegate to peers automatically.'
                                        )}
                                    </p>
                                </div>
                                <Bot className="size-5 text-muted-foreground" />
                            </div>

                            <div className="mt-5 space-y-4">
                                <label className="flex items-center justify-between gap-4 rounded-2xl border border-black/10 bg-background/70 px-4 py-3 dark:border-white/10 dark:bg-white/5">
                                    <div>
                                        <div className="text-sm font-medium">{t('settings.agents.enabled', 'Enable managed agents')}</div>
                                        <p className="text-xs text-muted-foreground">
                                            {t('settings.agents.enabledDesc', 'Expose the managed crew to Alma and Task routing.')}
                                        </p>
                                    </div>
                                    <Switch
                                        checked={orchestration.enabled}
                                        onCheckedChange={checked => commitAgents({ ...orchestration, enabled: !!checked })}
                                    />
                                </label>

                                <label className="flex items-center justify-between gap-4 rounded-2xl border border-black/10 bg-background/70 px-4 py-3 dark:border-white/10 dark:bg-white/5">
                                    <div>
                                        <div className="text-sm font-medium">{t('settings.agents.allowDelegation', 'Allow subagent-to-agent delegation')}</div>
                                        <p className="text-xs text-muted-foreground">
                                            {t(
                                                'settings.agents.allowDelegationDesc',
                                                'Inject the roster into subagent prompts so they can hand work to other specialists.'
                                            )}
                                        </p>
                                    </div>
                                    <Switch
                                        checked={orchestration.allowSubagentDelegation}
                                        onCheckedChange={checked => commitAgents({ ...orchestration, allowSubagentDelegation: !!checked })}
                                        disabled={!orchestration.enabled}
                                    />
                                </label>

                                <div className="flex items-center justify-between gap-4 rounded-2xl border border-black/10 bg-background/70 px-4 py-3 dark:border-white/10 dark:bg-white/5">
                                    <div>
                                        <div className="text-sm font-medium">{t('settings.agents.subagentFast', 'Fast for subagents')}</div>
                                        <p className="text-xs text-muted-foreground">
                                            {t('settings.agents.subagentFastDesc', 'On models with a Fast tier. Fast uses plan limits faster.')}
                                        </p>
                                    </div>
                                    <Select
                                        value={orchestration.subagentFastMode}
                                        onValueChange={value => commitAgents({ ...orchestration, subagentFastMode: value as SubagentFastMode })}
                                    >
                                        <SelectTrigger className="w-[150px] shrink-0" aria-label={t('settings.agents.subagentFast', 'Fast for subagents')}>
                                            <SelectValue />
                                        </SelectTrigger>
                                        <SelectContent>
                                            <SelectItem value="inherit">{t('settings.agents.subagentFastInherit', 'Follow chat')}</SelectItem>
                                            <SelectItem value="off">{t('settings.agents.subagentFastOff', 'Off')}</SelectItem>
                                            <SelectItem value="on">{t('settings.agents.subagentFastOn', 'On')}</SelectItem>
                                        </SelectContent>
                                    </Select>
                                </div>

                                <div className="rounded-2xl border border-dashed border-black/15 px-4 py-3 text-xs leading-5 text-foreground/70 dark:border-white/15 dark:text-white/65">
                                    {t(
                                        'settings.agents.flowHint',
                                        'Runtime flow: parent assistant picks an agent profile -> Alma maps it to an execution mode -> the specialist prompt is injected -> that specialist may delegate further using agent_id.'
                                    )}
                                </div>

                                {onNavigateToProviders && (
                                    <Button variant="outline" className="w-full justify-between rounded-2xl bg-transparent" onClick={onNavigateToProviders}>
                                        <span>{t('settings.agents.providersCta', 'Tune providers for stronger specialists')}</span>
                                        <ArrowRight className="size-4" />
                                    </Button>
                                )}
                            </div>
                        </div>
                    </div>
                </CardContent>
            </Card>

            <div className="grid gap-6 xl:grid-cols-[320px_minmax(0,1fr)]">
                <Card className="gap-0 overflow-hidden">
                    <CardHeader className="border-b">
                        <div className="flex items-center justify-between gap-3">
                            <div>
                                <CardTitle>{t('settings.agents.rosterTitle', 'Crew roster')}</CardTitle>
                                <CardDescription>{t('settings.agents.rosterDesc', 'Choose a profile to inspect or edit its brief.')}</CardDescription>
                            </div>
                            <Badge variant="secondary" className="rounded-full">
                                {orchestration.profiles.length}
                            </Badge>
                        </div>
                    </CardHeader>
                    <CardContent className="space-y-3 px-4 py-4">
                        <div className="flex gap-2">
                            <Button variant="outline" size="sm" className="flex-1 rounded-xl" onClick={addCustomAgent}>
                                <Plus className="mr-1.5 size-4" />
                                {t('settings.agents.addCustom', 'Custom')}
                            </Button>
                            <Button variant="outline" size="sm" className="flex-1 rounded-xl" onClick={restoreBuiltIns}>
                                <RotateCcw className="mr-1.5 size-4" />
                                {t('settings.agents.restoreBuiltIns', 'Restore')}
                            </Button>
                        </div>

                        <div className="space-y-2">
                            {orchestration.profiles.map(profile => {
                                const modeMeta = MANAGED_AGENT_EXECUTION_MODE_META[profile.executionMode];
                                const isSelected = selectedProfile?.id === profile.id;

                                return (
                                    <button
                                        key={profile.id}
                                        type="button"
                                        onClick={() => setSelectedAgentId(profile.id)}
                                        className={cn(
                                            'w-full rounded-2xl border px-4 py-3 text-left transition-all',
                                            isSelected
                                                ? 'border-foreground/20 bg-muted/70 shadow-[0_18px_40px_-32px_rgba(15,23,42,0.75)]'
                                                : 'border-border bg-background hover:border-foreground/15 hover:bg-muted/40'
                                        )}
                                    >
                                        {/* The dot sits in the title row so it centres on the name
                                            whatever the badges make that row's height; the lines
                                            below indent past it (dot 12px + gap 12px = pl-6). */}
                                        <div className="flex items-center gap-3">
                                            <div className="size-3 shrink-0 rounded-full" style={{ backgroundColor: profile.color }} />
                                            <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2">
                                                <span className="text-sm font-medium">{profile.name}</span>
                                                <Badge variant="outline" className="rounded-full text-[10px] uppercase tracking-[0.16em]">
                                                    {getCategoryLabel(profile.category)}
                                                </Badge>
                                                {!profile.enabled && (
                                                    <Badge variant="secondary" className="rounded-full text-[10px] uppercase tracking-[0.16em]">
                                                        {t('settings.agents.disabledPill', 'Paused')}
                                                    </Badge>
                                                )}
                                            </div>
                                        </div>
                                        <p className="mt-1 line-clamp-2 pl-6 text-xs leading-5 text-muted-foreground">{profile.summary}</p>
                                        <div className="mt-2 flex flex-wrap items-center gap-2 pl-6 text-[11px] text-muted-foreground">
                                            <span>{modeMeta.label}</span>
                                            <span className="text-muted-foreground/50">/</span>
                                            <span>{profile.builtIn ? t('settings.agents.builtIn', 'Built-in') : t('settings.agents.custom', 'Custom')}</span>
                                        </div>
                                    </button>
                                );
                            })}
                        </div>
                    </CardContent>
                </Card>

                {selectedProfile && (
                    <div className="space-y-6">
                        <Card className="overflow-hidden">
                            <CardContent className="px-0 py-0">
                                <div className="border-b px-6 py-5">
                                    <div className="flex flex-wrap items-start justify-between gap-4">
                                        <div className="flex items-start gap-4">
                                            <div
                                                className="flex size-14 items-center justify-center rounded-2xl text-white shadow-[0_20px_45px_-30px_rgba(15,23,42,0.8)]"
                                                style={{ backgroundColor: selectedProfile.color }}
                                            >
                                                <Bot className="size-6" />
                                            </div>
                                            <div className="space-y-2">
                                                <div className="flex flex-wrap items-center gap-2">
                                                    <h3 className="text-2xl font-semibold tracking-tight">{selectedProfile.name}</h3>
                                                    <Badge variant="outline" className="rounded-full text-[10px] uppercase tracking-[0.18em]">
                                                        {selectedProfile.id}
                                                    </Badge>
                                                    <Badge className="rounded-full bg-foreground text-background hover:bg-foreground">
                                                        {MANAGED_AGENT_EXECUTION_MODE_META[selectedProfile.executionMode].label}
                                                    </Badge>
                                                </div>
                                                <p className="max-w-3xl text-sm leading-6 text-muted-foreground">{selectedProfile.summary}</p>
                                            </div>
                                        </div>

                                        <div className="flex flex-wrap items-center gap-2">
                                            {selectedProfile.builtIn && (
                                                <Button variant="outline" size="sm" className="rounded-xl" onClick={resetSelectedBuiltIn}>
                                                    <RotateCcw className="mr-1.5 size-4" />
                                                    {t('settings.agents.resetBuiltIn', 'Reset built-in')}
                                                </Button>
                                            )}
                                            {!selectedProfile.builtIn && (
                                                <Button variant="outline" size="sm" className="rounded-xl text-destructive" onClick={deleteSelectedAgent}>
                                                    <Trash2 className="mr-1.5 size-4" />
                                                    {t('settings.agents.deleteAgent', 'Delete agent')}
                                                </Button>
                                            )}
                                        </div>
                                    </div>
                                </div>

                                <div className="grid gap-6 px-6 py-6 2xl:grid-cols-[minmax(0,1fr)_280px]">
                                    <div className="space-y-6">
                                        <div className="grid gap-6 md:grid-cols-2">
                                            <div>
                                                <label className="mb-3 block text-sm font-medium">{t('settings.agents.name', 'Name')}</label>
                                                <Input value={selectedProfile.name} onChange={event => updateSelectedProfile('name', event.target.value)} />
                                            </div>

                                            <div>
                                                <label className="mb-3 block text-sm font-medium">{t('settings.agents.executionMode', 'Execution mode')}</label>
                                                <Select
                                                    value={selectedProfile.executionMode}
                                                    onValueChange={value => updateSelectedProfile('executionMode', value as ManagedAgentExecutionMode)}
                                                >
                                                    <SelectTrigger className="w-full">
                                                        <SelectValue />
                                                    </SelectTrigger>
                                                    <SelectContent>
                                                        {executionModeEntries.map(([value, meta]) => (
                                                            <SelectItem key={value} value={value}>
                                                                {meta.label}
                                                            </SelectItem>
                                                        ))}
                                                    </SelectContent>
                                                </Select>
                                                <p className="mt-2 text-xs leading-5 text-muted-foreground">
                                                    {MANAGED_AGENT_EXECUTION_MODE_META[selectedProfile.executionMode].description}
                                                </p>
                                            </div>
                                        </div>

                                        <div className="grid gap-6 md:grid-cols-2">
                                            <div>
                                                <label className="mb-3 block text-sm font-medium">{t('settings.agents.status', 'Availability')}</label>
                                                <label className="flex items-center justify-between rounded-2xl border bg-muted/25 px-4 py-3">
                                                    <div>
                                                        <div className="text-sm font-medium">
                                                            {t('settings.agents.availableForRouting', 'Available for routing')}
                                                        </div>
                                                        <p className="text-xs text-muted-foreground">
                                                            {t(
                                                                'settings.agents.availableForRoutingDesc',
                                                                'Disabled agents stay in the roster but cannot be delegated to.'
                                                            )}
                                                        </p>
                                                    </div>
                                                    <Switch
                                                        checked={selectedProfile.enabled}
                                                        onCheckedChange={checked => updateSelectedProfile('enabled', !!checked)}
                                                    />
                                                </label>
                                            </div>

                                            <div>
                                                <label className="mb-3 block text-sm font-medium">
                                                    {t('settings.agents.preferredModel', 'Preferred model')}
                                                </label>
                                                <AgentModelSelector
                                                    value={selectedProfile.model}
                                                    placeholder={t('settings.agents.preferredModelPlaceholder', 'Inherit parent conversation model')}
                                                    onChange={value => {
                                                        // The effort belongs to the model it was picked for.
                                                        updateProfile(selectedProfile.id, profile => ({
                                                            ...profile,
                                                            model: value,
                                                            reasoningEffort: value === profile.model ? profile.reasoningEffort : undefined,
                                                        }));
                                                    }}
                                                    reasoningEffort={selectedProfile.reasoningEffort}
                                                    onReasoningEffortChange={value => updateSelectedProfile('reasoningEffort', value)}
                                                />
                                                <p className="mt-2 text-xs leading-5 text-muted-foreground">
                                                    {selectedProfile.model
                                                        ? t(
                                                              'settings.agents.preferredModelEffortDesc',
                                                              'Reasoning models also take a thinking level here; leave it on the provider default to keep the current behavior.'
                                                          )
                                                        : t('settings.agents.preferredModelDesc', 'Leave empty to inherit the parent conversation model.')}
                                                </p>
                                                <label className="mb-3 mt-6 block text-sm font-medium">{t('settings.agents.profileFast', 'Fast')}</label>
                                                <Select
                                                    value={selectedProfile.fastMode ?? 'inherit'}
                                                    onValueChange={value =>
                                                        updateSelectedProfile('fastMode', value === 'on' || value === 'off' ? value : undefined)
                                                    }
                                                >
                                                    <SelectTrigger className="w-full" aria-label={t('settings.agents.profileFast', 'Fast')}>
                                                        <SelectValue />
                                                    </SelectTrigger>
                                                    <SelectContent>
                                                        <SelectItem value="inherit">
                                                            {t('settings.agents.profileFastInherit', 'Use subagent default')}
                                                        </SelectItem>
                                                        <SelectItem value="off">{t('settings.agents.subagentFastOff', 'Off')}</SelectItem>
                                                        <SelectItem value="on">{t('settings.agents.subagentFastOn', 'On')}</SelectItem>
                                                    </SelectContent>
                                                </Select>
                                                <p className="mt-2 text-xs leading-5 text-muted-foreground">
                                                    {t(
                                                        'settings.agents.profileFastDesc',
                                                        'On models with a Fast tier. The default follows “Fast for subagents” in the overview.'
                                                    )}
                                                </p>
                                            </div>
                                        </div>

                                        <div>
                                            <label className="mb-3 block text-sm font-medium">{t('settings.agents.summary', 'Mission summary')}</label>
                                            <Textarea
                                                value={selectedProfile.summary}
                                                onChange={event => updateSelectedProfile('summary', event.target.value)}
                                                className="min-h-24"
                                            />
                                            <p className="mt-2 text-xs leading-5 text-muted-foreground">
                                                {t('settings.agents.summaryDesc', 'One sharp sentence describing what this agent owns.')}
                                            </p>
                                        </div>

                                        <div className="grid gap-6 lg:grid-cols-2">
                                            <div>
                                                <label className="mb-3 block text-sm font-medium">{t('settings.agents.focusAreas', 'Focus areas')}</label>
                                                <Textarea
                                                    value={formatAgentLines(selectedProfile.focus)}
                                                    onChange={event => updateSelectedProfile('focus', parseAgentLines(event.target.value))}
                                                    className="min-h-32"
                                                />
                                                <p className="mt-2 text-xs leading-5 text-muted-foreground">
                                                    {t('settings.agents.focusAreasDesc', 'One line per specialty so Alma can route work more confidently.')}
                                                </p>
                                            </div>

                                            <div>
                                                <label className="mb-3 block text-sm font-medium">{t('settings.agents.delegatesTo', 'Can delegate to')}</label>
                                                <div className="flex flex-wrap gap-2">
                                                    {orchestration.profiles
                                                        .filter(profile => profile.id !== selectedProfile.id)
                                                        .map(profile => (
                                                            <button
                                                                key={profile.id}
                                                                type="button"
                                                                onClick={() => toggleDelegateTarget(profile.id)}
                                                                className={cn(
                                                                    'rounded-full border px-3 py-2 text-xs transition-colors',
                                                                    selectedProfile.delegatesTo.includes(profile.id)
                                                                        ? 'border-foreground bg-foreground text-background'
                                                                        : 'border-border bg-background text-foreground hover:border-foreground/30'
                                                                )}
                                                            >
                                                                {profile.name}
                                                            </button>
                                                        ))}
                                                </div>
                                                <p className="mt-2 text-xs leading-5 text-muted-foreground">
                                                    {t(
                                                        'settings.agents.delegatesToDesc',
                                                        'These links become explicit handoff suggestions in the specialist prompt.'
                                                    )}
                                                </p>
                                            </div>
                                        </div>

                                        <div>
                                            <label className="mb-3 block text-sm font-medium">{t('settings.agents.prompt', 'Specialist prompt')}</label>
                                            <Textarea
                                                value={selectedProfile.prompt}
                                                onChange={event => updateSelectedProfile('prompt', event.target.value)}
                                                className="min-h-40"
                                            />
                                            <p className="mt-2 text-xs leading-5 text-muted-foreground">
                                                {t(
                                                    'settings.agents.promptDesc',
                                                    'This brief is injected when the profile is invoked through Task agent_id routing.'
                                                )}
                                            </p>
                                        </div>
                                    </div>

                                    <div className="space-y-4">
                                        <div className="rounded-3xl border bg-muted/25 p-5">
                                            <div className="flex items-center gap-2 text-sm font-medium">
                                                <CheckCircle2 className="size-4 text-muted-foreground" />
                                                {t('settings.agents.previewTitle', 'Routing preview')}
                                            </div>
                                            <p className="mt-2 text-sm leading-6 text-muted-foreground">
                                                {t(
                                                    'settings.agents.previewDesc',
                                                    'This is the summary other agents will see when deciding whether to hand work to this specialist.'
                                                )}
                                            </p>

                                            <div className="mt-5 rounded-2xl border bg-background p-4 shadow-sm">
                                                <div className="flex items-center gap-2">
                                                    <div className="size-2.5 rounded-full" style={{ backgroundColor: selectedProfile.color }} />
                                                    <div className="text-sm font-medium">{selectedProfile.name}</div>
                                                </div>
                                                <div className="mt-3 text-sm leading-6 text-foreground/85">{selectedProfile.summary}</div>
                                                <div className="mt-4 flex flex-wrap gap-2">
                                                    {selectedProfile.focus.map(item => (
                                                        <Badge key={item} variant="secondary" className="rounded-full">
                                                            {item}
                                                        </Badge>
                                                    ))}
                                                </div>
                                            </div>
                                        </div>

                                        <div className="rounded-3xl border bg-muted/25 p-5">
                                            <div className="text-sm font-medium">{t('settings.agents.delegationGraph', 'Delegation graph')}</div>
                                            <div className="mt-3 space-y-2">
                                                {selectedProfile.delegatesTo.length > 0 ? (
                                                    selectedProfile.delegatesTo.map(targetId => {
                                                        const target = getManagedAgentById(orchestration, targetId);
                                                        return (
                                                            <div
                                                                key={targetId}
                                                                className="grid grid-cols-[1fr_auto_1fr] items-center gap-3 rounded-2xl border bg-background px-3 py-2 text-sm"
                                                            >
                                                                <span className="truncate">{selectedProfile.name}</span>
                                                                {/* Fixed middle column: the arrow stays on one vertical line
                                                                    across rows however long the two names are. */}
                                                                <ArrowRight className="size-4 text-muted-foreground" />
                                                                <span className="truncate text-right">{target?.name || targetId}</span>
                                                            </div>
                                                        );
                                                    })
                                                ) : (
                                                    <div className="rounded-2xl border border-dashed bg-background px-3 py-4 text-sm text-muted-foreground">
                                                        {t('settings.agents.noDelegates', 'This specialist currently has no explicit handoff targets.')}
                                                    </div>
                                                )}
                                            </div>
                                        </div>

                                        <div className="rounded-3xl border bg-muted/25 p-5">
                                            <div className="text-sm font-medium">{t('settings.agents.roleFit', 'Role fit')}</div>
                                            <p className="mt-2 text-sm leading-6 text-muted-foreground">{delegationSummary}</p>
                                            <div className="mt-4 grid gap-2 text-xs text-muted-foreground">
                                                <div>{MANAGED_AGENT_CATEGORY_META[selectedProfile.category].tone}</div>
                                                <div>{MANAGED_AGENT_EXECUTION_MODE_META[selectedProfile.executionMode].description}</div>
                                            </div>
                                        </div>
                                    </div>
                                </div>
                            </CardContent>
                        </Card>
                    </div>
                )}
            </div>
        </div>
    );
}
