import { useMemo, useState, useEffect, useRef } from 'react';
import { CheckCircle2, XCircle, Loader2, Clock3, ChevronDown, ChevronRight, FileText, Target, SkipForward, ArrowUpRight } from 'lucide-react';
import type {
    AgentMissionWithTimeline,
    AgentRunRecord,
    MissionSprintRecord,
    SprintContractRecord,
    SprintEvaluationRecord,
    SprintGrade,
    HarnessPhase,
} from '@/types';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import { Badge } from '@/components/ui/badge';

// ─── Utilities ──────────────────────────────────────────────────

function phaseLabel(phase: HarnessPhase | string | null | undefined, t: (key: string, fallback: string) => string): string {
    switch (phase) {
        case 'planning':
            return t('chat.crew.planning', 'Planning');
        case 'contracting':
            return t('chat.crew.contracting', 'Contracting');
        case 'generating':
            return t('chat.crew.generating', 'Building');
        case 'evaluating':
            return t('chat.crew.evaluating', 'Evaluating');
        case 'completed':
            return t('chat.crew.completed', 'Done');
        case 'failed':
            return t('chat.crew.failed', 'Failed');
        default:
            return t('chat.crew.running', 'Running');
    }
}

function phaseTone(phase: HarnessPhase | string | null | undefined): string {
    switch (phase) {
        case 'failed':
            return 'border-border/60 text-red-600 dark:text-red-400';
        default:
            return 'border-border/60 text-muted-foreground';
    }
}

function sprintStatusConfig(status: MissionSprintRecord['status']) {
    switch (status) {
        case 'passed':
            return { icon: CheckCircle2, color: 'text-muted-foreground' };
        case 'failed':
            return { icon: XCircle, color: 'text-red-500 dark:text-red-400' };
        case 'active':
            return { icon: Loader2, color: 'text-muted-foreground' };
        case 'skipped':
            return { icon: SkipForward, color: 'text-muted-foreground/40' };
        default:
            return { icon: Clock3, color: 'text-muted-foreground/60' };
    }
}

// ─── Animation wrapper ──────────────────────────────────────────

function FadeSlideIn({ children, delay = 0, className }: { children: React.ReactNode; delay?: number; className?: string }) {
    const [visible, setVisible] = useState(false);
    const ref = useRef<HTMLDivElement>(null);

    useEffect(() => {
        const timer = setTimeout(() => setVisible(true), delay);
        return () => clearTimeout(timer);
    }, [delay]);

    return (
        <div ref={ref} className={cn('transition-opacity duration-500 ease-out', visible ? 'opacity-100' : 'opacity-0', className)}>
            {children}
        </div>
    );
}

// ─── Grade Badge ────────────────────────────────────────────────

function GradeBadge({ grade }: { grade: SprintGrade }) {
    return (
        <div className="flex items-center gap-2 py-0.5 text-[11px]">
            {grade.passed ? <CheckCircle2 className="size-3 shrink-0 text-muted-foreground/60" /> : <XCircle className="size-3 shrink-0 text-red-500" />}
            <span className="font-mono font-medium text-muted-foreground">{grade.criterionId}</span>
            <span className="flex-1 truncate text-left text-muted-foreground/70">{grade.feedback.slice(0, 100)}</span>
            <span className="shrink-0 tabular-nums font-medium text-foreground/80">{grade.score}</span>
        </div>
    );
}

// ─── Attempt Card ───────────────────────────────────────────────

function SprintAttemptCard({ evaluation, expanded, onToggle }: { evaluation: SprintEvaluationRecord; expanded: boolean; onToggle: () => void }) {
    const { t } = useI18n();
    const passedCount = evaluation.grades.filter((g: SprintGrade) => g.passed).length;
    const totalCount = evaluation.grades.length;
    const ratio = totalCount > 0 ? passedCount / totalCount : 0;

    return (
        <div>
            <button
                type="button"
                onClick={onToggle}
                className="flex w-full items-center gap-2.5 rounded-md px-1 py-1.5 text-left text-xs transition-colors hover:bg-muted/30"
            >
                <ChevronRight className={cn('size-3 shrink-0 text-muted-foreground transition-transform duration-200', expanded && 'rotate-90')} />
                <span className="font-medium">
                    {t('chat.crew.attempt', 'Attempt')} {evaluation.attemptNumber}
                </span>

                {/* Mini progress bar */}
                <div className="mx-1 h-1.5 flex-1 overflow-hidden rounded-full bg-muted/50">
                    <div
                        className={cn(
                            'h-full rounded-full transition-all duration-700 ease-out',
                            evaluation.overallPassed ? 'bg-foreground/60' : 'bg-muted-foreground/40'
                        )}
                        style={{ width: `${ratio * 100}%` }}
                    />
                </div>

                <span className="tabular-nums text-muted-foreground">
                    {passedCount}/{totalCount}
                </span>
                {evaluation.overallPassed ? <CheckCircle2 className="size-3.5 text-muted-foreground/60" /> : <XCircle className="size-3.5 text-red-500" />}
            </button>

            <div className={cn('grid transition-all duration-300 ease-out', expanded ? 'grid-rows-[1fr]' : 'grid-rows-[0fr]')}>
                <div className="overflow-hidden">
                    <div className="space-y-0.5 py-1 pl-[22px]">
                        {evaluation.grades.map((grade: SprintGrade) => (
                            <GradeBadge key={grade.criterionId} grade={grade} />
                        ))}
                        {evaluation.feedbackSummary && (
                            <p className="mt-1.5 text-[11px] italic leading-4 text-muted-foreground/80">{evaluation.feedbackSummary}</p>
                        )}
                    </div>
                </div>
            </div>
        </div>
    );
}

// ─── Sprint Card ────────────────────────────────────────────────

function SprintCard({
    sprint,
    contracts,
    evaluations,
    isActive,
    index,
    isLast,
    onJump,
}: {
    sprint: MissionSprintRecord;
    contracts: SprintContractRecord[];
    evaluations: SprintEvaluationRecord[];
    isActive: boolean;
    index: number;
    isLast: boolean;
    /** Jump to where this sprint's agent is working in the thread. */
    onJump?: () => void;
}) {
    const { t } = useI18n();
    const jumpLabel = t('chat.crew.jumpToWork', 'View in thread');
    const [expanded, setExpanded] = useState(isActive);
    const [expandedAttempt, setExpandedAttempt] = useState<number | null>(evaluations.length > 0 ? evaluations[evaluations.length - 1].attemptNumber : null);

    const config = sprintStatusConfig(sprint.status);
    const StatusIcon = config.icon;
    const activeContract = contracts.find(c => c.status === 'agreed') || contracts[0];
    const criteriaCount = activeContract?.criteria?.length || 0;

    return (
        <FadeSlideIn delay={index * 80}>
            <div className="flex gap-3">
                {/* Timeline rail */}
                <div className="flex flex-col items-center pt-0.5">
                    <div className="flex size-7 items-center justify-center rounded-full bg-background ring-1 ring-border/60">
                        {/* Animate a wrapping <span>, not the <svg> itself — Chromium reliably GPU-composites
                            transform animations on regular elements (so they stay smooth while the main
                            thread is busy re-rendering), but not on SVG roots. */}
                        <span className={cn('inline-flex', sprint.status === 'active' && 'animate-spin [will-change:transform]')}>
                            <StatusIcon className={cn('size-4', config.color)} />
                        </span>
                    </div>
                    {!isLast && <div className="mt-1 w-px flex-1 bg-border/50" />}
                </div>

                {/* Timeline entry (flat — the rail, not a nested card, separates sprints) */}
                <div className="mb-3 min-w-0 flex-1">
                    <button
                        type="button"
                        onClick={() => setExpanded(!expanded)}
                        className="group flex w-full items-center gap-3 rounded-lg px-2 py-2 text-left transition-colors hover:bg-muted/30"
                    >
                        <div className="min-w-0 flex-1">
                            <div className="flex items-center gap-2">
                                <span className="text-[10px] font-bold uppercase tracking-widest text-muted-foreground/50">S{sprint.sprintNumber}</span>
                                <p className="truncate text-sm font-semibold text-foreground">{sprint.title}</p>
                                {sprint.agentId && (
                                    <span className="shrink-0 rounded bg-muted/50 px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground">
                                        {sprint.agentId}
                                    </span>
                                )}
                            </div>
                            {criteriaCount > 0 && (
                                <p className="mt-0.5 text-[11px] text-muted-foreground/70">
                                    {criteriaCount} {t('chat.crew.criteria', 'criteria')}
                                    {evaluations.length > 0 && ` · ${evaluations.length} attempt${evaluations.length > 1 ? 's' : ''}`}
                                </p>
                            )}
                        </div>
                        {onJump && (
                            <span
                                role="button"
                                tabIndex={0}
                                title={jumpLabel}
                                aria-label={jumpLabel}
                                onClick={e => {
                                    e.stopPropagation();
                                    onJump();
                                }}
                                onKeyDown={e => {
                                    if (e.key === 'Enter' || e.key === ' ') {
                                        e.preventDefault();
                                        e.stopPropagation();
                                        onJump();
                                    }
                                }}
                                className="shrink-0 rounded p-1 text-muted-foreground/50 opacity-0 transition-opacity hover:bg-muted/60 hover:text-foreground focus-visible:opacity-100 group-hover:opacity-100"
                            >
                                <ArrowUpRight className="size-3.5" />
                            </span>
                        )}
                        <Badge
                            variant="outline"
                            className={cn(
                                'shrink-0 border border-border/50 px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wider',
                                sprint.status === 'passed' && 'text-muted-foreground',
                                sprint.status === 'failed' && 'text-red-600 dark:text-red-400',
                                sprint.status === 'active' && 'text-muted-foreground',
                                sprint.status === 'pending' && 'text-muted-foreground/50',
                                sprint.status === 'skipped' && 'text-muted-foreground/30'
                            )}
                        >
                            {sprint.status}
                        </Badge>
                        <ChevronDown className={cn('size-3.5 text-muted-foreground/50 transition-transform duration-200', !expanded && '-rotate-90')} />
                    </button>

                    {/* Expandable content */}
                    <div className={cn('grid transition-all duration-300 ease-out', expanded ? 'grid-rows-[1fr]' : 'grid-rows-[0fr]')}>
                        <div className="overflow-hidden">
                            <div className="mt-1 space-y-3 px-2 pt-2">
                                {/* Contract criteria */}
                                {activeContract && activeContract.criteria.length > 0 && (
                                    <div>
                                        <div className="mb-1.5 flex items-center gap-1.5 text-[10px] font-bold uppercase tracking-widest text-muted-foreground/50">
                                            <Target className="size-3" />
                                            {t('chat.crew.contract', 'Contract')}
                                        </div>
                                        <div className="space-y-1">
                                            {activeContract.criteria.map(c => (
                                                <div
                                                    key={c.id}
                                                    role={onJump ? 'button' : undefined}
                                                    tabIndex={onJump ? 0 : undefined}
                                                    title={onJump ? jumpLabel : undefined}
                                                    onClick={onJump}
                                                    onKeyDown={e => {
                                                        if (onJump && (e.key === 'Enter' || e.key === ' ')) {
                                                            e.preventDefault();
                                                            onJump();
                                                        }
                                                    }}
                                                    className={cn(
                                                        'flex items-start gap-2 rounded-md px-1 py-0.5 text-[11px]',
                                                        onJump && 'cursor-pointer transition-colors hover:bg-muted/40'
                                                    )}
                                                >
                                                    <span className="shrink-0 font-mono font-semibold text-muted-foreground">{c.id}</span>
                                                    <span className="flex-1 text-left text-muted-foreground/80">{c.description}</span>
                                                    <span className="shrink-0 tabular-nums text-muted-foreground/50">≥{c.threshold}</span>
                                                </div>
                                            ))}
                                        </div>
                                    </div>
                                )}

                                {/* Evaluations */}
                                {evaluations.length > 0 && (
                                    <div>
                                        <div className="mb-1.5 flex items-center gap-1.5 text-[10px] font-bold uppercase tracking-widest text-muted-foreground/50">
                                            <FileText className="size-3" />
                                            {t('chat.crew.evaluation', 'Evaluations')}
                                        </div>
                                        <div className="space-y-1.5">
                                            {evaluations.map(evaluation => (
                                                <SprintAttemptCard
                                                    key={evaluation.id}
                                                    evaluation={evaluation}
                                                    expanded={expandedAttempt === evaluation.attemptNumber}
                                                    onToggle={() =>
                                                        setExpandedAttempt(expandedAttempt === evaluation.attemptNumber ? null : evaluation.attemptNumber)
                                                    }
                                                />
                                            ))}
                                        </div>
                                    </div>
                                )}

                                {/* Active indicator */}
                                {sprint.status === 'active' && evaluations.length === 0 && (
                                    <div className="flex items-center gap-2 text-[11px] text-muted-foreground">
                                        <span className="inline-flex animate-spin [will-change:transform]">
                                            <Loader2 className="size-3" />
                                        </span>
                                        <span>{t('chat.crew.generating', 'Building')}...</span>
                                    </div>
                                )}
                            </div>
                        </div>
                    </div>
                </div>
            </div>
        </FadeSlideIn>
    );
}

// ─── Main View ──────────────────────────────────────────────────

export function HarnessTimelineView({
    mission,
    onJumpToRun,
}: {
    mission: AgentMissionWithTimeline;
    /** Jump to the thread location of a run (undefined run = the mission root). */
    onJumpToRun?: (run?: AgentRunRecord | null) => void;
}) {
    const { t } = useI18n();

    // Latest run per sprint — the anchor a sprint card jumps to.
    const latestRunBySprint = useMemo(() => {
        const map = new Map<string, AgentRunRecord>();
        for (const run of mission.runs || []) {
            if (!run.sprintId) continue;
            const prev = map.get(run.sprintId);
            if (!prev || run.createdAt.localeCompare(prev.createdAt) >= 0) map.set(run.sprintId, run);
        }
        return map;
    }, [mission.runs]);

    const sprints = useMemo(() => mission.sprints || [], [mission.sprints]);
    const contracts = useMemo(() => mission.contracts || [], [mission.contracts]);
    const evaluations = useMemo(() => mission.evaluations || [], [mission.evaluations]);

    const contractsBySprint = useMemo(() => {
        const map = new Map<string, SprintContractRecord[]>();
        for (const c of contracts) {
            const list = map.get(c.sprintId) || [];
            list.push(c);
            map.set(c.sprintId, list);
        }
        return map;
    }, [contracts]);

    const evaluationsBySprint = useMemo(() => {
        const map = new Map<string, SprintEvaluationRecord[]>();
        for (const e of evaluations) {
            const list = map.get(e.sprintId) || [];
            list.push(e);
            map.set(e.sprintId, list);
        }
        return map;
    }, [evaluations]);

    const passedSprints = sprints.filter(s => s.status === 'passed').length;
    const totalSprints = sprints.length;
    const progress = totalSprints > 0 ? passedSprints / totalSprints : 0;
    const activeSprint = sprints.find(s => s.status === 'active');

    return (
        <section>
            {/* Header — flat on the popup surface; no nested card wrapper */}
            <FadeSlideIn>
                <div className="flex items-start justify-between gap-3">
                    <div className="min-w-0">
                        <p className="text-[11px] font-medium text-muted-foreground/70">{t('chat.crew.harnessMode', 'Sprint Harness')}</p>
                        <h4 className="mt-1 text-sm font-semibold text-foreground">{mission.title}</h4>
                    </div>
                    <Badge
                        variant="outline"
                        className={cn('shrink-0 border px-2.5 py-1 text-[10px] font-semibold uppercase tracking-wider', phaseTone(mission.currentPhase))}
                    >
                        {phaseLabel(mission.currentPhase, t)}
                    </Badge>
                </div>
            </FadeSlideIn>

            {/* Progress bar */}
            {totalSprints > 0 && (
                <FadeSlideIn delay={100}>
                    <div className="mt-3">
                        <div className="mb-1.5 flex items-baseline justify-between">
                            <span className="text-[11px] font-medium text-muted-foreground/70">
                                {passedSprints}/{totalSprints} sprints
                            </span>
                            {activeSprint && (
                                <span className="text-[11px] text-muted-foreground">
                                    {phaseLabel(mission.currentPhase, t)}: S{activeSprint.sprintNumber}
                                </span>
                            )}
                        </div>
                        <div className="h-1.5 overflow-hidden rounded-full bg-muted/40">
                            <div
                                className="h-full rounded-full bg-foreground/70 transition-all duration-1000 ease-out"
                                style={{ width: `${Math.max(progress * 100, totalSprints > 0 ? 2 : 0)}%` }}
                            />
                        </div>
                    </div>
                </FadeSlideIn>
            )}

            {/* Sprint timeline */}
            {sprints.length > 0 && (
                <div className="mt-4">
                    {sprints.map((sprint, index) => (
                        <SprintCard
                            key={sprint.id}
                            sprint={sprint}
                            contracts={contractsBySprint.get(sprint.id) || []}
                            evaluations={evaluationsBySprint.get(sprint.id) || []}
                            isActive={sprint.status === 'active'}
                            index={index}
                            isLast={index === sprints.length - 1}
                            onJump={onJumpToRun ? () => onJumpToRun(latestRunBySprint.get(sprint.id)) : undefined}
                        />
                    ))}
                </div>
            )}

            {/* Empty state during planning */}
            {sprints.length === 0 && mission.currentPhase === 'planning' && (
                <FadeSlideIn delay={200}>
                    <div className="mt-4 flex items-center justify-center gap-2 rounded-2xl border border-dashed border-border/40 py-6 text-xs text-muted-foreground/60">
                        <span className="inline-flex animate-spin [will-change:transform]">
                            <Loader2 className="size-3.5" />
                        </span>
                        {t('chat.crew.planning', 'Planning')}...
                    </div>
                </FadeSlideIn>
            )}
        </section>
    );
}
