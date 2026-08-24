import { useState } from 'react';
import i18n from '@/lib/i18n';
import { useLocation } from 'react-router-dom';
import { Target, X } from 'lucide-react';
import { cn } from '@/lib/utils';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { chatApiClient } from '@/services';
import { peekPendingGoal, setPendingGoal } from '@/lib/pendingGoal';

/**
 * Where a goal or a loop gets created.
 *
 * Until now both existed only behind the CLI, which meant the feature was
 * invisible to anyone who does not open a terminal: the strip above the thread
 * could show a goal and stop it, but nothing in the app could start one.
 *
 * It reads the thread from the route rather than taking a prop, the same way
 * the strip does, so it needs nothing threaded through the composer.
 *
 * On the MAIN page there is no thread yet, which used to hide the control
 * entirely — the one place you are most likely to be starting a piece of work
 * was the one place you could not say when it should stop. There the intent is
 * parked in pendingGoal and applied by Main.tsx the moment the first message
 * mints a thread.
 */
export function GoalLoopComposerAction({ model, disabled }: { model?: string; disabled?: boolean }) {
    const location = useLocation();
    const threadId = location.pathname.startsWith('/chat/') ? location.pathname.slice('/chat/'.length) : null;
    const [open, setOpen] = useState(false);
    const [condition, setCondition] = useState('');
    const [loopPrompt, setLoopPrompt] = useState('');
    const [busy, setBusy] = useState(false);
    const [pending, setPending] = useState(() => peekPendingGoal());

    const submitGoal = async () => {
        if (!condition.trim() || busy) return;
        if (!threadId) {
            // No thread yet: park it for the first send (see pendingGoal).
            const next = { kind: 'goal' as const, text: condition.trim(), model };
            setPendingGoal(next);
            setPending(next);
            setCondition('');
            setOpen(false);
            return;
        }
        setBusy(true);
        try {
            await chatApiClient.setThreadGoal(threadId, condition.trim(), model);
            setCondition('');
            setOpen(false);
        } finally {
            setBusy(false);
        }
    };

    const submitLoop = async () => {
        if (!loopPrompt.trim() || busy) return;
        if (!threadId) {
            const next = { kind: 'loop' as const, text: loopPrompt.trim(), model };
            setPendingGoal(next);
            setPending(next);
            setLoopPrompt('');
            setOpen(false);
            return;
        }
        setBusy(true);
        try {
            await chatApiClient.setThreadLoop(threadId, loopPrompt.trim(), model);
            setLoopPrompt('');
            setOpen(false);
        } finally {
            setBusy(false);
        }
    };

    const clearPending = () => {
        setPendingGoal(null);
        setPending(null);
    };

    return (
        <Popover open={open} onOpenChange={setOpen}>
            <PopoverTrigger asChild>
                <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    disabled={disabled}
                    className={cn('composer-action h-7 gap-1 px-2 text-xs', pending && 'text-primary')}
                    title={pending ? i18n.t('goalLoop.pendingTitle', { text: pending.text }) : i18n.t('goalLoop.keepWorking')}
                >
                    <Target size={14} />
                    {pending && <span className="max-w-[7rem] truncate">{pending.text}</span>}
                </Button>
            </PopoverTrigger>
            <PopoverContent align="start" className="w-[340px] p-3">
                <div className="space-y-3">
                    {!threadId && <p className="text-left text-[11px] leading-snug text-muted-foreground">{i18n.t('goalLoop.appliesToNextChat')}</p>}
                    {pending && (
                        <div className="flex items-center gap-1.5 rounded-md bg-primary/10 px-2 py-1.5 text-left text-[11px] text-primary">
                            <Target size={11} className="shrink-0" />
                            <span className="min-w-0 flex-1 truncate">
                                {i18n.t(pending.kind === 'loop' ? 'goalLoop.pendingLoop' : 'goalLoop.pendingGoal', { text: pending.text })}
                            </span>
                            <button type="button" onClick={clearPending} aria-label={i18n.t('common.cancel')} className="shrink-0 hover:opacity-70">
                                <X size={11} />
                            </button>
                        </div>
                    )}
                    <div className="space-y-1.5">
                        <div className="text-left text-xs font-medium">{i18n.t('goalLoop.untilCondition')}</div>
                        <Input
                            value={condition}
                            onChange={e => setCondition(e.target.value)}
                            onKeyDown={e => {
                                if (e.key === 'Enter') void submitGoal();
                            }}
                            placeholder="npm test exits 0 and lint is clean"
                            className="h-8 text-xs"
                        />
                        {/* Saying what makes a condition work is worth the two
                            lines: the evaluator cannot run anything, so a
                            condition it cannot see proved will never be met. */}
                        <p className="text-left text-[11px] leading-snug text-muted-foreground">
                            Checked after every turn by a separate model. Name evidence it can see in the conversation.
                        </p>
                    </div>

                    <div className="h-px bg-border" />

                    <div className="space-y-1.5">
                        <div className="text-left text-xs font-medium">{i18n.t('goalLoop.repeatSchedule')}</div>
                        <Input
                            value={loopPrompt}
                            onChange={e => setLoopPrompt(e.target.value)}
                            onKeyDown={e => {
                                if (e.key === 'Enter') void submitLoop();
                            }}
                            placeholder="5m check whether the deploy finished"
                            className="h-8 text-xs"
                        />
                        <p className="text-left text-[11px] leading-snug text-muted-foreground">Lead with an interval — 5m, 2h, 1d. Stops after 7 days.</p>
                    </div>

                    <div className="flex justify-end gap-2">
                        <Button type="button" size="sm" variant="ghost" className="h-7 text-xs" onClick={() => setOpen(false)}>
                            Cancel
                        </Button>
                        <Button
                            type="button"
                            size="sm"
                            className="h-7 text-xs"
                            disabled={busy || (!condition.trim() && !loopPrompt.trim())}
                            onClick={() => void (condition.trim() ? submitGoal() : submitLoop())}
                        >
                            Start
                        </Button>
                    </div>
                </div>
            </PopoverContent>
        </Popover>
    );
}
