// What sits above a pane's composer: the turn under way, a restart, or the
// question the agent waits on. A port of the iOS client's WorkingBar,
// RestartBar and AgentPromptBanner.

import { useEffect, useRef, useState } from 'react';
import { AlertTriangle, Check, CheckCircle2, ChevronDown, ChevronUp, Copy, Loader2, RotateCw, ScanText, Square, SquareCheck, SquareTerminal, X } from 'lucide-react';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { useI18n } from '@/hooks/useI18n';
import { cn } from '@/lib/utils';
import { useNow } from '@/lib/herdr/hooks';
import type { AgentRestart, AgentsStore } from '@/lib/herdr/agentsStore';
import type { HerdrPane } from '@/lib/herdr/models';
import {
    isFreeText,
    isSameQuestion,
    moveKeys,
    parsePrompt,
    rowOfOption,
    samePrompt,
    stepsTo,
    type PendingPrompt,
    type PromptContext,
} from '@/lib/herdr/prompt';
import { stripAnsi, textWidth } from '@/lib/herdr/terminal';
import { TerminalText } from './ScreenView';
import almaBusyUrl from '@/assets/alma-busy.png';

const sleep = (ms: number) => new Promise(r => setTimeout(r, ms));

/** 0:07, 1:42, 1:02:09. */
export function stopwatch(ms: number): string {
    const s = Math.max(0, Math.floor(ms / 1000));
    const h = Math.floor(s / 3600);
    const m = Math.floor((s % 3600) / 60);
    const ss = String(s % 60).padStart(2, '0');
    return h ? `${h}:${String(m).padStart(2, '0')}:${ss}` : `${m}:${ss}`;
}

/** Alma at her laptop, typing away, as on iOS. Still under Reduce Motion. */
function AlmaBusy() {
    return <span aria-hidden className="alma-busy size-6 shrink-0" style={{ backgroundImage: `url(${almaBusyUrl})` }} />;
}

const BAR = 'flex items-center gap-2.5 rounded-full border border-border/70 bg-background/95 py-1.5 pr-1.5 pl-3.5 shadow-sm backdrop-blur';

export function WorkingBar({ store, pane, activity, turnStart }: { store: AgentsStore; pane: HerdrPane; activity: string | null; turnStart: Date | null }) {
    const { t } = useI18n();
    const [appeared] = useState(() => Date.now());
    const now = useNow(1000);
    // The turn's start, unless it's missing or implausible (clocks apart, or
    // a turn no message started); then when this bar showed up.
    const ts = turnStart?.getTime();
    const start = ts !== undefined && ts < appeared + 60_000 && appeared - ts < 6 * 3600_000 ? ts : appeared;
    return (
        <div className={BAR}>
            <AlmaBusy />
            <span className="shimmer-text shimmer-text-active min-w-0 flex-1 truncate text-left text-[13px]">{activity ?? t('herdr.pane.working')}</span>
            <span className="shrink-0 text-[12px] tabular-nums text-muted-foreground">{stopwatch(now - start)}</span>
            <button
                type="button"
                onClick={() => void store.sendKeys(pane, ['esc']).catch(() => {})}
                className="flex shrink-0 items-center gap-1 rounded-full bg-muted px-2.5 py-1 text-[12px] font-medium text-foreground transition-colors hover:bg-muted/70"
            >
                <Square className="size-2.5 fill-current" />
                {t('common.stop')}
            </button>
        </div>
    );
}

export function RestartBar({
    restart,
    onShowScreen,
    onDismiss,
    onRetry,
}: {
    restart: AgentRestart;
    onShowScreen: () => void;
    onDismiss: () => void;
    onRetry: () => void;
}) {
    const { t } = useI18n();
    const now = useNow(1000, restart.phase.kind === 'quitting' || restart.phase.kind === 'reopening');
    const phase = restart.phase;
    if (phase.kind === 'failed') {
        return (
            <div className="flex flex-col gap-2.5 rounded-2xl border border-destructive/30 bg-background/95 p-3 shadow-sm">
                <div className="flex items-start gap-2">
                    <AlertTriangle className="mt-0.5 size-3.5 shrink-0 text-destructive" />
                    <span className="flex-1 text-left text-[13px]">{phase.message}</span>
                    <Button type="button" variant="ghost" size="icon-xs" onClick={onDismiss} aria-label={t('common.close')}>
                        <X className="size-3.5" />
                    </Button>
                </div>
                <div className="flex gap-2">
                    <Button type="button" variant="outline" size="sm" onClick={onRetry}>
                        <RotateCw className="size-3.5" />
                        {t('herdr.restart.retry')}
                    </Button>
                    <Button type="button" variant="outline" size="sm" onClick={onShowScreen}>
                        <SquareTerminal className="size-3.5" />
                        {t('herdr.pane.showScreen')}
                    </Button>
                </div>
            </div>
        );
    }
    const step = phase.kind === 'quitting' ? 0 : phase.kind === 'reopening' ? 1 : 2;
    const title =
        step === 0
            ? t('herdr.restart.quitting', { name: restart.agentName })
            : step === 1
              ? t('herdr.restart.reopening')
              : t('herdr.restart.back', { name: restart.agentName });
    return (
        <div className={cn(BAR, 'pr-3.5')}>
            {step === 2 ? (
                <CheckCircle2 className="size-3.5 shrink-0 text-muted-foreground" />
            ) : (
                <Loader2 className="size-3.5 shrink-0 animate-spin text-muted-foreground" />
            )}
            <span className="min-w-0 flex-1 truncate text-left text-[13px]">{title}</span>
            <span className="flex gap-1">
                {[0, 1, 2].map(i => (
                    <span key={i} className={cn('size-1.5 rounded-full bg-foreground transition-opacity', i <= step ? 'opacity-75' : 'opacity-15')} />
                ))}
            </span>
            {step < 2 && <span className="text-[12px] tabular-nums text-muted-foreground">{stopwatch(now - restart.started)}</span>}
        </div>
    );
}

/** How many rows of a command the card shows before "Show all". */
const COMMAND_FOLD = 12;

/** About how many rows cmd takes in the card: its lines, a long one wrapping at about 88 columns. */
const commandRows = (cmd: string) => cmd.split('\n').reduce((n, l) => n + Math.max(1, Math.ceil(textWidth(l) / 88)), 0);

function ContextView({ context }: { context: PromptContext }) {
    const { t } = useI18n();
    const [openFor, setOpenFor] = useState<string | null>(null);
    const command = context.command;
    const title = context.title || (command !== null ? t('herdr.prompt.command') : '');
    // The start of a panel taller than the screen is above it.
    const shown = command === null ? '' : (context.clipped ? '⋯\n' : '') + command.replaceAll('\t', '    ');
    const fold = commandRows(shown) > COMMAND_FOLD;
    const open = fold && openFor === command;
    return (
        <div className="flex flex-col gap-1.5 px-3">
            {title && <div className="text-left text-[12px] text-muted-foreground">{title}</div>}
            {context.detail.map((line, i) => (
                <div key={i} className="text-left text-[12.5px] text-foreground/80">
                    {line}
                </div>
            ))}
            {command !== null && (
                <div className="group relative">
                    <div
                        className={cn(
                            'w-full overflow-y-auto pr-7 text-left font-mono text-[12.5px] leading-[1.5] whitespace-pre-wrap break-all text-foreground/80 select-text',
                            fold && !open && 'line-clamp-12',
                            open && 'max-h-[50vh]'
                        )}
                    >
                        {shown}
                    </div>
                    <Button
                        type="button"
                        variant="ghost"
                        size="icon-xs"
                        className="absolute -top-0.5 right-0 opacity-0 group-hover:opacity-100"
                        aria-label={t('common.copy')}
                        onClick={() => void navigator.clipboard.writeText(command)}
                    >
                        <Copy className="size-3" />
                    </Button>
                </div>
            )}
            {fold && (
                <button
                    type="button"
                    onClick={() => setOpenFor(open ? null : command)}
                    className="flex items-center gap-1 self-start text-[12px] text-muted-foreground transition-colors hover:text-foreground"
                >
                    {open ? t('herdr.prompt.showLess') : t('herdr.prompt.showAll', { count: shown.split('\n').length })}
                    {open ? <ChevronUp className="size-3" /> : <ChevronDown className="size-3" />}
                </button>
            )}
            {context.raw && (
                <div className="max-h-[18em] overflow-auto text-left font-mono text-[12px] leading-[1.5] whitespace-pre text-muted-foreground select-text">
                    {context.raw.replaceAll('\t', '    ')}
                </div>
            )}
            {context.notes.map((note, i) => (
                <div key={i} className="flex items-start gap-1.5 text-[12px] text-muted-foreground">
                    <AlertTriangle className="mt-0.5 size-3 shrink-0" />
                    <span className="text-left">{note}</span>
                </div>
            ))}
        </div>
    );
}

/**
 * The agent's pending question and its choices, as buttons. Keys move the
 * cursor relative to where it was read, so every answer reads the screen
 * again first and goes only to the question it was meant for.
 */
export function PromptBanner({ store, pane, onChat }: { store: AgentsStore; pane: HerdrPane; onChat: () => void }) {
    const { t } = useI18n();
    const [prompt, setPrompt] = useState<PendingPrompt | null>(null);
    const [screen, setScreen] = useState('');
    const [showScreen, setShowScreen] = useState(false);
    /** The choice just sent, ticked until the agent moves on. */
    const [chosen, setChosen] = useState<string | null>(null);
    const [submitting, setSubmitting] = useState(false);
    /** The "Type something" row being written in, and what is written. */
    const [editing, setEditing] = useState<string | null>(null);
    const [draft, setDraft] = useState('');
    const alive = useRef(true);
    useEffect(() => () => void (alive.current = false), []);

    const reread = async () => {
        let text: string;
        try {
            text = await store.screen(pane, true);
        } catch {
            return;
        }
        if (!alive.current) return;
        setScreen(text);
        const next = parsePrompt(stripAnsi(text));
        setPrompt(prev => (samePrompt(prev, next) ? prev : next));
    };

    useEffect(() => {
        setChosen(null);
        let cancelled = false;
        // The prompt may still be drawing when the status flips: read twice.
        void (async () => {
            for (let i = 0; i < 2 && !cancelled; i++) {
                await reread();
                await sleep(700);
            }
        })();
        return () => void (cancelled = true);
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [pane.id, pane.agentStatus]);

    /** The question on screen now, if it is still `seen`; anything else shows instead and nothing is sent. */
    const confirm = async (seen: PendingPrompt): Promise<PendingPrompt | null> => {
        let text: string;
        try {
            text = await store.screen(pane, true);
        } catch {
            return null;
        }
        setScreen(text);
        const now = parsePrompt(stripAnsi(text));
        if (!now || !isSameQuestion(now, seen)) {
            setPrompt(now);
            setChosen(null);
            toast.warning(t('herdr.prompt.changed'));
            return null;
        }
        setPrompt(prev => (samePrompt(prev, now) ? prev : now));
        return now;
    };

    /** Enter on `row`, or the option's number when the cursor can't be seen. */
    const press = async (number: string, row: number, p: PendingPrompt) => {
        const steps = stepsTo(p, row);
        if (steps !== null) await store.sendKeys(pane, [...moveKeys(steps), 'enter']);
        else await store.sendText(pane, number);
    };

    const choose = (index: number, seen: PendingPrompt) => {
        const option = seen.options[index];
        if (isFreeText(seen, index)) {
            setDraft(option.label.startsWith('Type something') ? '' : option.label);
            setEditing(option.number);
        } else if (option.checked !== null) {
            // A box toggles and the question stays: read it again.
            void (async () => {
                const now = await confirm(seen);
                if (!now) return;
                await press(option.number, rowOfOption(now, index), now).catch(() => {});
                await sleep(300);
                await reread();
            })();
        } else {
            setChosen(option.number);
            void (async () => {
                const now = await confirm(seen);
                if (!now) return;
                await press(option.number, rowOfOption(now, index), now).catch(() => {});
                if (option.label.startsWith('Chat about this')) onChat();
            })();
        }
    };

    /** The user's own words on the "Type something" row. */
    const type = (text: string, index: number, seen: PendingPrompt) => {
        const words = text.trim();
        setEditing(null);
        if (!words) return;
        void (async () => {
            const now = await confirm(seen);
            const steps = now && stepsTo(now, rowOfOption(now, index));
            if (!now || steps === null) return;
            const old = now.options[index].label;
            const erase = old.startsWith('Type something') ? 0 : [...old].length;
            try {
                await store.sendKeys(pane, [...moveKeys(steps), ...Array<string>(erase).fill('backspace')]);
                await store.sendText(pane, words);
                if (!now.submit) {
                    setChosen(now.options[index].number);
                    await store.sendKeys(pane, ['enter']);
                }
            } catch {
                /* the reread shows where it got */
            }
            await sleep(300);
            await reread();
        })();
    };

    const submit = (seen: PendingPrompt) => {
        setSubmitting(true);
        void (async () => {
            const now = await confirm(seen);
            const row = now?.submit?.row;
            const steps = now && row !== undefined ? stepsTo(now, row) : null;
            if (steps !== null) {
                await store.sendKeys(pane, [...moveKeys(steps), 'enter']).catch(() => {});
                await sleep(400);
                await reread();
            }
            if (alive.current) setSubmitting(false);
        })();
    };

    const ready = !!prompt?.options.some(o => o.checked === true);

    return (
        <div className="flex flex-col gap-2 rounded-[14px] bg-background px-1.5 pt-3 pb-1.5 shadow-[0_0_0_0.5px_var(--border),0_1px_3px_rgba(0,0,0,0.04)] dark:bg-foreground/[0.04]">
            <div className="flex items-center gap-2 pr-1.5 pl-3">
                <span className="min-w-0 flex-1 text-left text-[13.5px]">{prompt?.question ?? t('herdr.prompt.waiting')}</span>
                <Button
                    type="button"
                    variant="ghost"
                    size="icon-xs"
                    onClick={() => setShowScreen(true)}
                    aria-label={t('herdr.pane.showScreen')}
                    title={t('herdr.pane.showScreen')}
                    className="text-muted-foreground/70 hover:text-foreground"
                >
                    <ScanText className="size-3.5" />
                </Button>
            </div>
            {prompt?.context && <ContextView context={prompt.context} />}
            {prompt && (
                <div className="flex flex-col">
                    {prompt.options.map((option, index) => (
                        <div
                            key={option.number}
                            role="button"
                            tabIndex={0}
                            onClick={() => editing !== option.number && choose(index, prompt)}
                            onKeyDown={e => e.key === 'Enter' && editing !== option.number && choose(index, prompt)}
                            className={cn(
                                'flex min-h-[34px] cursor-pointer items-center gap-3 rounded-lg px-3 py-1.5 text-[13.5px] outline-none transition-colors',
                                option.selected
                                    ? 'bg-foreground/[0.045] text-foreground'
                                    : 'text-foreground/80 hover:bg-foreground/[0.03] focus-visible:bg-foreground/[0.03]'
                            )}
                        >
                            <span className="w-3.5 shrink-0 text-[12px] tabular-nums text-muted-foreground/60">{option.number}</span>
                            {option.checked !== null &&
                                (option.checked ? (
                                    <SquareCheck className="size-3.5 shrink-0 text-primary" />
                                ) : (
                                    <Square className="size-3.5 shrink-0 text-muted-foreground" />
                                ))}
                            {editing === option.number ? (
                                <input
                                    autoFocus
                                    value={draft}
                                    onChange={e => setDraft(e.target.value)}
                                    onBlur={() => setEditing(null)}
                                    onKeyDown={e => {
                                        if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                                            e.preventDefault();
                                            type(draft, index, prompt);
                                        } else if (e.key === 'Escape') setEditing(null);
                                    }}
                                    placeholder={option.label.startsWith('Type something') ? t('herdr.prompt.typeSomething') : option.label}
                                    className="min-w-0 flex-1 bg-transparent outline-none placeholder:text-muted-foreground/70"
                                />
                            ) : (
                                <span className="min-w-0 flex-1 text-left">{option.label}</span>
                            )}
                            {chosen === option.number && <Check className="size-3.5 shrink-0 text-foreground" strokeWidth={2.5} />}
                        </div>
                    ))}
                    {prompt.submit && prompt.cursor !== null && (
                        <Button type="button" className="mx-1.5 mt-1.5 mb-0.5 rounded-full" disabled={!ready || submitting} onClick={() => submit(prompt)}>
                            {submitting && <Loader2 className="size-3.5 animate-spin" />}
                            {prompt.submit.label}
                        </Button>
                    )}
                </div>
            )}
            {showScreen && (
                <Dialog open onOpenChange={o => !o && setShowScreen(false)}>
                    <DialogContent className="flex max-h-[80vh] max-w-[860px] flex-col">
                        <DialogHeader>
                            <DialogTitle>{t('herdr.pane.screen')}</DialogTitle>
                        </DialogHeader>
                        <div className="min-h-0 flex-1 overflow-auto px-6 pb-6">
                            <TerminalText raw={screen} />
                        </div>
                    </DialogContent>
                </Dialog>
            )}
        </div>
    );
}
