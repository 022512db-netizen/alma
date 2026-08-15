import { useState } from 'react';
import i18n from '@/lib/i18n';
import { useLocation } from 'react-router-dom';
import { Target } from 'lucide-react';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { chatApiClient } from '@/services';

/**
 * Where a goal or a loop gets created.
 *
 * Until now both existed only behind the CLI, which meant the feature was
 * invisible to anyone who does not open a terminal: the strip above the thread
 * could show a goal and stop it, but nothing in the app could start one.
 *
 * It reads the thread from the route rather than taking a prop, the same way
 * the strip does, so it needs nothing threaded through the composer.
 */
export function GoalLoopComposerAction({ model, disabled }: { model?: string; disabled?: boolean }) {
    const location = useLocation();
    const threadId = location.pathname.startsWith('/chat/') ? location.pathname.slice('/chat/'.length) : null;
    const [open, setOpen] = useState(false);
    const [condition, setCondition] = useState('');
    const [loopPrompt, setLoopPrompt] = useState('');
    const [busy, setBusy] = useState(false);

    if (!threadId) return null;

    const submitGoal = async () => {
        if (!condition.trim() || busy) return;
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
        setBusy(true);
        try {
            await chatApiClient.setThreadLoop(threadId, loopPrompt.trim(), model);
            setLoopPrompt('');
            setOpen(false);
        } finally {
            setBusy(false);
        }
    };

    return (
        <Popover open={open} onOpenChange={setOpen}>
            <PopoverTrigger asChild>
                <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    disabled={disabled}
                    className="composer-action h-7 gap-1 px-2 text-xs"
                    title={i18n.t('goalLoop.keepWorking')}
                >
                    <Target size={14} />
                </Button>
            </PopoverTrigger>
            <PopoverContent align="start" className="w-[340px] p-3">
                <div className="space-y-3">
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
