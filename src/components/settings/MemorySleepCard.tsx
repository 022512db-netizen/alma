import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Slider } from '@/components/ui/slider';
import { Input } from '@/components/ui/input';
import { Loader2, Moon, RotateCcw, AlertTriangle, Trash2, Archive, Play, ChevronDown, ChevronUp, Clock, Download, Eye, X } from 'lucide-react';
import { apiClient, type MemorySleepStatusResponse, type MemorySleepRun, type MemoryArchiveEntry, type MemorySleepDryRunReport } from '@/services';
import type { AppSettings } from '@/types';
import { useI18n } from '@/hooks';

interface Props {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

// Backend stages emitted via the memory-sleep-progress WS event. Kept in
// sync with runSleepCycle() in memory-sleep-service.ts.
type SleepStage = 'exact' | 'expired' | 'similarity' | 'purge';

type SleepProgressEvent =
    | { type: 'memory-sleep-started'; data: { runId: string; trigger: string } }
    | {
          type: 'memory-sleep-progress';
          data: {
              runId: string;
              stage: SleepStage;
              archived?: number;
              archivedSimilarity?: number;
              archivedLlm?: number;
              examined?: number;
              purged?: number;
          };
      }
    | { type: 'memory-sleep-completed'; data: { runId: string; status: string } };

interface SleepProgressState {
    stage: SleepStage;
    archivedExact: number;
    archivedExpired: number;
    archivedSimilarity: number;
    archivedLlm: number;
}

const EMPTY_PROGRESS: SleepProgressState = {
    stage: 'exact',
    archivedExact: 0,
    archivedExpired: 0,
    archivedSimilarity: 0,
    archivedLlm: 0,
};

export function MemorySleepCard({ settings, onUpdate }: Props) {
    const { t } = useI18n();
    // Defaults mirror DEFAULT_SLEEP_SETTINGS in memory-sleep-service.ts.
    // Sleep ships ON by default, modeled after biological sleep.
    const sleep = settings.memory.sleep ?? {
        enabled: true,
        dailyTime: '03:00',
        temporaryTtlDays: 30,
        archiveRetentionDays: 30,
        similarityMergeThreshold: 0.95,
        llmMergeLow: 0.75,
        llmEnabled: true,
        llmBatchSize: 20,
        dedupAcrossUserIds: true,
    };

    const ARCHIVE_PAGE_SIZE = 25;
    const [status, setStatus] = useState<MemorySleepStatusResponse | null>(null);
    const [runs, setRuns] = useState<MemorySleepRun[]>([]);
    const [archive, setArchive] = useState<MemoryArchiveEntry[]>([]);
    const [archiveTotal, setArchiveTotal] = useState(0);
    const [archivePage, setArchivePage] = useState(0);
    const [advancedOpen, setAdvancedOpen] = useState(false);
    const [archiveOpen, setArchiveOpen] = useState(false);
    const [running, setRunning] = useState(false);
    const [exporting, setExporting] = useState(false);
    const [previewing, setPreviewing] = useState(false);
    const [previewReport, setPreviewReport] = useState<MemorySleepDryRunReport | null>(null);
    const [progress, setProgress] = useState<SleepProgressState | null>(null);
    const [errorMsg, setErrorMsg] = useState<string | null>(null);
    const [restoreNotice, setRestoreNotice] = useState<string | null>(null);
    const wsRef = useRef<WebSocket | null>(null);

    const fetchStatus = useCallback(async () => {
        try {
            const s = await apiClient.getMemorySleepStatus();
            setStatus(s);
        } catch (e) {
            console.error('[MemorySleep] status fetch failed:', e);
        }
    }, []);

    const fetchRuns = useCallback(async () => {
        try {
            const { runs } = await apiClient.getMemorySleepRuns(10);
            setRuns(runs);
        } catch (e) {
            console.error('[MemorySleep] runs fetch failed:', e);
        }
    }, []);

    const fetchArchive = useCallback(async (page = 0) => {
        try {
            const { items, total } = await apiClient.listMemoryArchive({
                limit: ARCHIVE_PAGE_SIZE,
                offset: page * ARCHIVE_PAGE_SIZE,
            });
            setArchive(items);
            setArchiveTotal(total);
            setArchivePage(page);
        } catch (e) {
            console.error('[MemorySleep] archive fetch failed:', e);
        }
    }, []);

    // Chain map: originalId → mergedInto for every archive entry. Used to
    // walk archive chains so the UI can show the eventual surviving target
    // even when an intermediate entry was itself later archived. Built once
    // when the archive panel opens and refreshed when it changes.
    const [chainMap, setChainMap] = useState<Map<string, string>>(new Map());
    const fetchChainMap = useCallback(async () => {
        try {
            const { items } = await apiClient.listMemoryArchive({ limit: 100_000 });
            const m = new Map<string, string>();
            for (const e of items) {
                if (e.mergedInto) m.set(e.originalId, e.mergedInto);
            }
            setChainMap(m);
        } catch (e) {
            console.error('[MemorySleep] chain map fetch failed:', e);
        }
    }, []);

    const followChain = useCallback(
        (start: string): { finalId: string; depth: number } => {
            let current = start;
            let depth = 0;
            const seen = new Set<string>();
            while (chainMap.has(current) && depth < 10 && !seen.has(current)) {
                seen.add(current);
                current = chainMap.get(current)!;
                depth++;
            }
            return { finalId: current, depth };
        },
        [chainMap]
    );

    useEffect(() => {
        fetchStatus();
        fetchRuns();
    }, [fetchStatus, fetchRuns]);

    useEffect(() => {
        let cancelled = false;
        const setup = async () => {
            await apiClient.ensureInitialized();
            const url = apiClient.getWebSocketURL('/ws/memory');
            if (!url || cancelled) return;
            const ws = new WebSocket(url);
            wsRef.current = ws;
            ws.onmessage = ev => {
                try {
                    const msg = JSON.parse(ev.data) as SleepProgressEvent;
                    if (msg.type === 'memory-sleep-started') {
                        setRunning(true);
                        setProgress({ ...EMPTY_PROGRESS });
                        setErrorMsg(null);
                    } else if (msg.type === 'memory-sleep-progress') {
                        // Backend emits one event per stage transition with
                        // running totals. We snap the displayed state to
                        // whatever it last reported instead of re-summing,
                        // since stage events can arrive out of order during
                        // a multi-namespace run.
                        setProgress(prev => ({
                            stage: msg.data.stage,
                            archivedExact: msg.data.stage === 'exact' && typeof msg.data.archived === 'number' ? msg.data.archived : (prev?.archivedExact ?? 0),
                            archivedExpired:
                                msg.data.stage === 'expired' && typeof msg.data.archived === 'number' ? msg.data.archived : (prev?.archivedExpired ?? 0),
                            archivedSimilarity: typeof msg.data.archivedSimilarity === 'number' ? msg.data.archivedSimilarity : (prev?.archivedSimilarity ?? 0),
                            archivedLlm: typeof msg.data.archivedLlm === 'number' ? msg.data.archivedLlm : (prev?.archivedLlm ?? 0),
                        }));
                    } else if (msg.type === 'memory-sleep-completed') {
                        setRunning(false);
                        setProgress(null);
                        fetchStatus();
                        fetchRuns();
                        if (archiveOpen) {
                            fetchArchive();
                            fetchChainMap();
                        }
                    }
                } catch {
                    /* ignore */
                }
            };
        };
        setup();
        return () => {
            cancelled = true;
            wsRef.current?.close();
        };
    }, [fetchStatus, fetchRuns, fetchArchive, fetchChainMap, archiveOpen]);

    const updateSleep = (patch: Partial<typeof sleep>) => {
        onUpdate({
            memory: {
                ...settings.memory,
                sleep: { ...sleep, ...patch },
            },
        });
    };

    const handleRunNow = async () => {
        setRunning(true);
        setErrorMsg(null);
        try {
            const result = await apiClient.runMemorySleepCycle();
            if (!result.success) {
                setErrorMsg(result.error || t('settings.memory.sleep.genericFailure'));
            }
        } catch (e) {
            setErrorMsg(e instanceof Error ? e.message : t('settings.memory.sleep.failedToRun'));
        } finally {
            // Status WS may have already flipped this; defensive reset.
            setRunning(false);
            fetchStatus();
            fetchRuns();
        }
    };

    const handleCancel = async () => {
        try {
            await apiClient.cancelMemorySleepCycle();
        } catch {
            /* swallow */
        }
    };

    const handleRestore = async (id: string) => {
        try {
            const result = await apiClient.restoreMemoryArchive(id);
            if (!result.success) {
                setErrorMsg(result.error || t('settings.memory.sleep.failedToRestore'));
                return;
            }
            // If the restored entry was originally folded into an LLM-merged
            // memory that's still alive, surface that to the user — bringing
            // back the original means the merged version is probably stale.
            if (result.mergedTarget) {
                setRestoreNotice(
                    t('settings.memory.sleep.restoreMergedNotice', {
                        content: result.mergedTarget.content,
                    })
                );
            } else {
                setRestoreNotice(null);
            }
            fetchArchive(archivePage);
            fetchStatus();
        } catch (e) {
            setErrorMsg(e instanceof Error ? e.message : t('settings.memory.sleep.failedToRestore'));
        }
    };

    const handlePreview = async () => {
        setPreviewing(true);
        setErrorMsg(null);
        try {
            const result = await apiClient.previewMemorySleepCycle();
            if (!result.success || !result.report) {
                setErrorMsg(result.error || t('settings.memory.sleep.genericFailure'));
                return;
            }
            setPreviewReport(result.report);
        } catch (e) {
            setErrorMsg(e instanceof Error ? e.message : t('settings.memory.sleep.genericFailure'));
        } finally {
            setPreviewing(false);
        }
    };

    // Export the entire memory state (live + archive) as a JSON file. This
    // is the primary safety net against an over-aggressive sleep cycle —
    // users can grab a snapshot before tweaking thresholds. We hit the
    // existing list endpoints with a generous limit instead of adding a
    // dedicated /export route.
    const handleExportSnapshot = async () => {
        setExporting(true);
        setErrorMsg(null);
        try {
            await apiClient.ensureInitialized();
            const baseURL = apiClient.getBaseURL();
            if (!baseURL) throw new Error('API base URL unavailable');
            const [memoriesResp, archiveResp] = await Promise.all([
                fetch(`${baseURL}/api/memories?limit=100000`),
                apiClient.listMemoryArchive({ limit: 100000 }),
            ]);
            if (!memoriesResp.ok) throw new Error(`Memories endpoint returned ${memoriesResp.status}`);
            const memoriesData = await memoriesResp.json();
            const memoriesItems = Array.isArray(memoriesData) ? memoriesData : (memoriesData.items ?? []);
            const snapshot = {
                exportedAt: new Date().toISOString(),
                schemaVersion: 1,
                memories: memoriesItems,
                archive: archiveResp.items,
                archiveTotal: archiveResp.total,
            };
            const blob = new Blob([JSON.stringify(snapshot, null, 2)], { type: 'application/json' });
            const url = URL.createObjectURL(blob);
            const a = document.createElement('a');
            a.href = url;
            a.download = `alma-memory-snapshot-${new Date().toISOString().slice(0, 10)}.json`;
            document.body.appendChild(a);
            a.click();
            document.body.removeChild(a);
            URL.revokeObjectURL(url);
        } catch (e) {
            setErrorMsg(e instanceof Error ? e.message : t('settings.memory.sleep.exportFailed'));
        } finally {
            setExporting(false);
        }
    };

    const lastRun = status?.lastRun;
    const reasonLabel = useMemo(
        () =>
            ({
                exact_dup: t('settings.memory.sleep.reason.exact_dup'),
                expired: t('settings.memory.sleep.reason.expired'),
                orphan: t('settings.memory.sleep.reason.orphan'),
                similarity_merge: t('settings.memory.sleep.reason.similarity_merge'),
                llm_merge: t('settings.memory.sleep.reason.llm_merge'),
                manual: t('settings.memory.sleep.reason.manual'),
            }) as Record<string, string>,
        [t]
    );

    return (
        <Card className="p-6">
            <div className="flex items-center justify-between mb-4">
                <h3 className="text-lg font-medium flex items-center gap-2">
                    <Moon className="w-4 h-4" />
                    {t('settings.memory.sleep.title')}
                </h3>
                {status && (
                    <span className="text-xs text-muted-foreground">
                        {t('settings.memory.sleep.summary', {
                            archived: status.archiveCount,
                            date: status.nextRunDate,
                            time: sleep.dailyTime,
                        })}
                    </span>
                )}
            </div>

            <div className="space-y-4">
                <label className="flex items-center gap-3">
                    <Checkbox checked={sleep.enabled} onCheckedChange={c => updateSleep({ enabled: !!c })} />
                    <span className="text-sm font-medium">{t('settings.memory.sleep.enable')}</span>
                </label>
                <p className="text-xs text-muted-foreground ml-7">{t('settings.memory.sleep.enableDesc')}</p>
            </div>

            {sleep.enabled && (
                <div className="space-y-6 mt-6">
                    {errorMsg && (
                        <div className="p-3 rounded-lg border border-red-500/30 bg-red-500/10 flex items-start gap-2">
                            <AlertTriangle className="w-4 h-4 text-red-500 shrink-0 mt-0.5" />
                            <p className="text-sm text-red-600 dark:text-red-400 flex-1">{errorMsg}</p>
                        </div>
                    )}

                    {/* Last run summary */}
                    {lastRun && (
                        <div className="p-3 rounded-lg border border-border/60 bg-muted/30 text-xs space-y-1">
                            <div className="flex items-center justify-between">
                                <span className="font-medium">
                                    {t('settings.memory.sleep.lastCycle', { status: lastRun.status, trigger: lastRun.trigger })}
                                </span>
                                <span className="text-muted-foreground">{new Date(lastRun.startedAt).toLocaleString()}</span>
                            </div>
                            <div className="text-muted-foreground">
                                {t('settings.memory.sleep.examined', {
                                    examined: lastRun.examined,
                                    exact: lastRun.archivedExact,
                                    expired: lastRun.archivedExpired,
                                    similarity: lastRun.archivedSimilarity,
                                    llm: lastRun.archivedLlm,
                                })}
                            </div>
                            {(lastRun.inputTokens > 0 || lastRun.outputTokens > 0) && (
                                <div className="text-muted-foreground">
                                    {t('settings.memory.sleep.tokensUsed', { input: lastRun.inputTokens, output: lastRun.outputTokens })}
                                </div>
                            )}
                            {lastRun.error && (
                                <div className="flex items-start justify-between gap-2">
                                    <span className="text-red-600 dark:text-red-400 flex-1">
                                        {t('settings.memory.sleep.errorPrefix', { message: lastRun.error })}
                                    </span>
                                    {lastRun.status === 'failed' && (
                                        <Button onClick={handleRunNow} disabled={running} variant="ghost" size="sm" className="h-6 px-2 text-xs">
                                            <RotateCcw className="w-3 h-3 mr-1" />
                                            {t('settings.memory.sleep.retry')}
                                        </Button>
                                    )}
                                </div>
                            )}
                        </div>
                    )}

                    {/* Live progress strip — only while a cycle is in flight. */}
                    {running && progress && (
                        <div className="p-3 rounded-lg border border-primary/20 bg-primary/5 text-xs space-y-1.5">
                            <div className="flex items-center gap-2 text-primary/80 font-medium">
                                <Loader2 className="w-3 h-3 animate-spin" />
                                <span>{t('settings.memory.sleep.progressTitle')}</span>
                            </div>
                            <div className="text-muted-foreground">{t(`settings.memory.sleep.stage.${progress.stage}`)}</div>
                            <div className="text-muted-foreground">
                                {t('settings.memory.sleep.progressArchived', {
                                    exact: progress.archivedExact,
                                    expired: progress.archivedExpired,
                                    similarity: progress.archivedSimilarity,
                                    llm: progress.archivedLlm,
                                })}
                            </div>
                        </div>
                    )}

                    {/* Run / preview / cancel */}
                    <div className="flex items-center gap-2 flex-wrap">
                        <Button onClick={handleRunNow} disabled={running || previewing} variant="outline" size="sm">
                            {running ? (
                                <>
                                    <Loader2 className="w-4 h-4 mr-2 animate-spin" /> {t('settings.memory.sleep.running')}
                                </>
                            ) : (
                                <>
                                    <Play className="w-4 h-4 mr-2" /> {t('settings.memory.sleep.runNow')}
                                </>
                            )}
                        </Button>
                        <Button onClick={handlePreview} disabled={running || previewing} variant="ghost" size="sm">
                            {previewing ? (
                                <>
                                    <Loader2 className="w-4 h-4 mr-2 animate-spin" /> {t('settings.memory.sleep.previewing')}
                                </>
                            ) : (
                                <>
                                    <Eye className="w-4 h-4 mr-2" /> {t('settings.memory.sleep.previewCycle')}
                                </>
                            )}
                        </Button>
                        {running && (
                            <Button onClick={handleCancel} variant="ghost" size="sm">
                                {t('settings.memory.sleep.cancel')}
                            </Button>
                        )}
                    </div>

                    {/* Restore-aware notice — surfaces when a restored entry's
                        merged-into target is still live. */}
                    {restoreNotice && (
                        <div className="p-3 rounded-lg border border-amber-500/30 bg-amber-500/10 flex items-start justify-between gap-2">
                            <p className="text-xs text-amber-700 dark:text-amber-400 flex-1">{restoreNotice}</p>
                            <button onClick={() => setRestoreNotice(null)} className="text-amber-700/70 dark:text-amber-400/70 hover:text-amber-700">
                                <X className="w-4 h-4" />
                            </button>
                        </div>
                    )}

                    {/* Dry-run preview report. */}
                    {previewReport && (
                        <div className="p-3 rounded-lg border border-primary/20 bg-primary/5 text-xs space-y-2">
                            <div className="flex items-center justify-between">
                                <span className="font-medium text-primary/80">{t('settings.memory.sleep.previewCycle')}</span>
                                <button onClick={() => setPreviewReport(null)} className="text-muted-foreground hover:text-foreground">
                                    <X className="w-3.5 h-3.5" />
                                </button>
                            </div>
                            {previewReport.skipped ? (
                                <p className="text-muted-foreground">{t('settings.memory.sleep.previewSkipped', { reason: previewReport.skipped })}</p>
                            ) : (
                                <>
                                    <p className="text-muted-foreground">
                                        {t('settings.memory.sleep.previewArchive', { count: previewReport.archiveProposed.length })} ·{' '}
                                        {t('settings.memory.sleep.previewSynthesize', { count: previewReport.synthesisProposed.length })}
                                    </p>
                                    {(previewReport.inputTokens > 0 || previewReport.outputTokens > 0) && (
                                        <p className="text-muted-foreground">
                                            {t('settings.memory.sleep.tokensUsed', {
                                                input: previewReport.inputTokens,
                                                output: previewReport.outputTokens,
                                            })}
                                        </p>
                                    )}
                                    {previewReport.synthesisProposed.length > 0 && (
                                        <div className="space-y-1 pl-2 border-l border-primary/30">
                                            {previewReport.synthesisProposed.map((s, i) => (
                                                <p key={i} className="text-foreground/80 break-words">
                                                    + {s.content}
                                                </p>
                                            ))}
                                        </div>
                                    )}
                                </>
                            )}
                        </div>
                    )}

                    {/* Daily time */}
                    <div className="flex items-start gap-4">
                        <div className="flex-1">
                            <label className="block text-sm font-medium flex items-center gap-1.5">
                                <Clock className="w-3.5 h-3.5" /> {t('settings.memory.sleep.time')}
                            </label>
                            <p className="text-xs text-muted-foreground mt-0.5">{t('settings.memory.sleep.timeDesc')}</p>
                        </div>
                        <Input type="time" value={sleep.dailyTime} onChange={e => updateSleep({ dailyTime: e.target.value })} className="w-32" />
                    </div>

                    {/* Retention */}
                    <div className="space-y-4">
                        <h4 className="text-sm font-medium">{t('settings.memory.sleep.retention')}</h4>
                        <NumberRow
                            label={t('settings.memory.sleep.temporaryTtl')}
                            description={t('settings.memory.sleep.temporaryTtlDesc')}
                            value={sleep.temporaryTtlDays}
                            min={1}
                            max={365}
                            onChange={v => updateSleep({ temporaryTtlDays: v })}
                        />
                        <NumberRow
                            label={t('settings.memory.sleep.archiveRetention')}
                            description={t('settings.memory.sleep.archiveRetentionDesc')}
                            value={sleep.archiveRetentionDays}
                            min={1}
                            max={365}
                            onChange={v => updateSleep({ archiveRetentionDays: v })}
                        />
                    </div>

                    {/* Advanced toggles */}
                    <button
                        type="button"
                        onClick={() => setAdvancedOpen(o => !o)}
                        className="flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground"
                    >
                        {advancedOpen ? <ChevronUp className="w-3 h-3" /> : <ChevronDown className="w-3 h-3" />}
                        {t('settings.memory.sleep.advancedToggle')}
                    </button>

                    {advancedOpen && (
                        <div className="space-y-5 ml-1 pl-4 border-l border-border/40">
                            <div>
                                <label className="block text-sm font-medium mb-1">
                                    {t('settings.memory.sleep.similarityLabel', { percent: Math.round(sleep.similarityMergeThreshold * 100) })}
                                </label>
                                <p className="text-xs text-muted-foreground mb-2">{t('settings.memory.sleep.similarityDesc')}</p>
                                <Slider
                                    min={0.8}
                                    max={1}
                                    step={0.01}
                                    value={[sleep.similarityMergeThreshold]}
                                    onValueChange={v => updateSleep({ similarityMergeThreshold: v[0] })}
                                />
                            </div>

                            <label className="flex items-center gap-3">
                                <Checkbox checked={sleep.llmEnabled} onCheckedChange={c => updateSleep({ llmEnabled: !!c })} />
                                <span className="text-sm font-medium">{t('settings.memory.sleep.useLlm')}</span>
                            </label>

                            {sleep.llmEnabled && (
                                <>
                                    <div>
                                        <label className="block text-sm font-medium mb-1">
                                            {t('settings.memory.sleep.llmLowLabel', { percent: Math.round(sleep.llmMergeLow * 100) })}
                                        </label>
                                        <p className="text-xs text-muted-foreground mb-2">{t('settings.memory.sleep.llmLowDesc')}</p>
                                        <Slider
                                            min={0.7}
                                            max={0.95}
                                            step={0.01}
                                            value={[sleep.llmMergeLow]}
                                            onValueChange={v => updateSleep({ llmMergeLow: v[0] })}
                                        />
                                    </div>
                                    <NumberRow
                                        label={t('settings.memory.sleep.llmBatchSize')}
                                        description={t('settings.memory.sleep.llmBatchSizeDesc')}
                                        value={sleep.llmBatchSize}
                                        min={2}
                                        max={50}
                                        onChange={v => updateSleep({ llmBatchSize: v })}
                                    />
                                </>
                            )}

                            <div className="space-y-2">
                                <label className="flex items-center gap-3">
                                    <Checkbox checked={sleep.dedupAcrossUserIds ?? true} onCheckedChange={c => updateSleep({ dedupAcrossUserIds: !!c })} />
                                    <span className="text-sm font-medium">{t('settings.memory.sleep.dedupAcrossUserIds')}</span>
                                </label>
                                <p className="text-xs text-muted-foreground ml-7">{t('settings.memory.sleep.dedupAcrossUserIdsDesc')}</p>
                            </div>
                        </div>
                    )}

                    {/* Snapshot export — sits right above the archive block so it
                        reads as "back up before you commit to a destructive cycle". */}
                    <div className="flex justify-end pt-1">
                        <Button onClick={handleExportSnapshot} disabled={exporting} variant="outline" size="sm">
                            {exporting ? (
                                <>
                                    <Loader2 className="w-4 h-4 mr-2 animate-spin" /> {t('settings.memory.sleep.exporting')}
                                </>
                            ) : (
                                <>
                                    <Download className="w-4 h-4 mr-2" /> {t('settings.memory.sleep.exportSnapshot')}
                                </>
                            )}
                        </Button>
                    </div>

                    {/* Archive */}
                    <button
                        type="button"
                        onClick={() => {
                            const next = !archiveOpen;
                            setArchiveOpen(next);
                            if (next) {
                                fetchArchive();
                                fetchChainMap();
                            }
                        }}
                        className="flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground"
                    >
                        {archiveOpen ? <ChevronUp className="w-3 h-3" /> : <ChevronDown className="w-3 h-3" />}
                        <Archive className="w-3 h-3" /> {t('settings.memory.sleep.archiveSection', { total: archiveTotal })}
                    </button>

                    {archiveOpen && (
                        <div className="space-y-2">
                            {archive.length === 0 ? (
                                <p className="text-xs text-muted-foreground italic">{t('settings.memory.sleep.noArchive')}</p>
                            ) : (
                                <>
                                    {archive.map(entry => (
                                        <div key={entry.id} className="p-3 rounded-lg border border-border/40 bg-muted/20">
                                            <div className="flex justify-between items-start gap-3">
                                                <p className="text-sm flex-1 break-words">{entry.content}</p>
                                                <Button
                                                    variant="ghost"
                                                    size="sm"
                                                    onClick={() => handleRestore(entry.id)}
                                                    className="h-7"
                                                    title={t('settings.memory.sleep.restore')}
                                                >
                                                    <RotateCcw className="w-3 h-3 mr-1" />
                                                    {t('settings.memory.sleep.restore')}
                                                </Button>
                                            </div>
                                            <div className="flex flex-wrap items-center gap-2 mt-2 text-[11px] text-muted-foreground">
                                                <span className="px-1.5 py-0.5 rounded border border-border/60">
                                                    {reasonLabel[entry.archivedReason] ?? entry.archivedReason}
                                                </span>
                                                <span>{new Date(entry.archivedAt).toLocaleString()}</span>
                                                {entry.mergedInto &&
                                                    (() => {
                                                        const { finalId, depth } = followChain(entry.mergedInto);
                                                        const label = `#${finalId.slice(-6)}`;
                                                        if (depth <= 1) {
                                                            return <span className="font-mono opacity-70">→ {label}</span>;
                                                        }
                                                        return (
                                                            <span
                                                                className="font-mono opacity-70"
                                                                title={t('settings.memory.sleep.archiveChain', { visible: label, depth })}
                                                            >
                                                                {t('settings.memory.sleep.archiveChain', { visible: label, depth })}
                                                            </span>
                                                        );
                                                    })()}
                                            </div>
                                        </div>
                                    ))}
                                    {archiveTotal > ARCHIVE_PAGE_SIZE && (
                                        <div className="flex items-center justify-between pt-2 px-1">
                                            <span className="text-xs text-muted-foreground">
                                                {t('settings.memory.sleep.archivePage', {
                                                    start: archivePage * ARCHIVE_PAGE_SIZE + 1,
                                                    end: Math.min((archivePage + 1) * ARCHIVE_PAGE_SIZE, archiveTotal),
                                                    total: archiveTotal,
                                                })}
                                            </span>
                                            <div className="flex gap-1">
                                                <Button variant="outline" size="sm" disabled={archivePage === 0} onClick={() => fetchArchive(archivePage - 1)}>
                                                    ←
                                                </Button>
                                                <Button
                                                    variant="outline"
                                                    size="sm"
                                                    disabled={(archivePage + 1) * ARCHIVE_PAGE_SIZE >= archiveTotal}
                                                    onClick={() => fetchArchive(archivePage + 1)}
                                                >
                                                    →
                                                </Button>
                                            </div>
                                        </div>
                                    )}
                                </>
                            )}
                        </div>
                    )}

                    {/* Recent runs */}
                    {runs.length > 0 && (
                        <details className="group">
                            <summary className="text-xs text-muted-foreground hover:text-foreground cursor-pointer flex items-center gap-1">
                                <Trash2 className="w-3 h-3" /> {t('settings.memory.sleep.recentRuns', { count: runs.length })}
                            </summary>
                            <div className="mt-2 space-y-1">
                                {runs.map(r => (
                                    <div key={r.id} className="text-[11px] text-muted-foreground font-mono">
                                        {new Date(r.startedAt).toLocaleString()} · {r.status} · {r.trigger} ·{' '}
                                        {r.archivedExact + r.archivedExpired + r.archivedSimilarity + r.archivedLlm} archived
                                    </div>
                                ))}
                            </div>
                        </details>
                    )}
                </div>
            )}
        </Card>
    );
}

function NumberRow({
    label,
    description,
    value,
    min,
    max,
    onChange,
}: {
    label: string;
    description?: string;
    value: number;
    min: number;
    max: number;
    onChange: (v: number) => void;
}) {
    return (
        <div className="flex items-start gap-4">
            <div className="flex-1">
                <label className="block text-sm font-medium">{label}</label>
                {description && <p className="text-xs text-muted-foreground mt-0.5">{description}</p>}
            </div>
            <Input
                type="number"
                value={value}
                min={min}
                max={max}
                onChange={e => {
                    const n = parseInt(e.target.value, 10);
                    if (!Number.isNaN(n)) onChange(Math.min(max, Math.max(min, n)));
                }}
                className="w-24 text-right"
            />
        </div>
    );
}
