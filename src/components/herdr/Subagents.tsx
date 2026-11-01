// The subagents at work, beside the working bar: a small pill with her face
// and how many there are, which lifts a card listing each one. A row opens
// that subagent's own log. A port of the iOS client's SubagentPill,
// SubagentList and SubagentFace.

import { useEffect, useState } from 'react';
import { AnimatePresence, motion, useReducedMotion } from 'framer-motion';
import { ChevronRight } from 'lucide-react';
import { useI18n } from '@/hooks/useI18n';
import { cn } from '@/lib/utils';
import { useNow } from '@/lib/herdr/hooks';
import type { HerdrBackend } from '@/lib/herdr/backend';
import type { HerdrChatItem, HerdrToolCall } from '@/lib/herdr/models';
import { SubagentDialog } from './ChatItems';
import { stopwatch } from './PaneBars';
import { ENTER, LEAVE } from './motion';
import face1 from '@/assets/subagent-face-1.png';
import face2 from '@/assets/subagent-face-2.png';
import face3 from '@/assets/subagent-face-3.png';
import face4 from '@/assets/subagent-face-4.png';
import face5 from '@/assets/subagent-face-5.png';
import face6 from '@/assets/subagent-face-6.png';
import face7 from '@/assets/subagent-face-7.png';
import face8 from '@/assets/subagent-face-8.png';
import face9 from '@/assets/subagent-face-9.png';

const FACES = [face1, face2, face3, face4, face5, face6, face7, face8, face9];

/** A subagent (an Agent/Task tool call) that hasn't returned yet. */
export const isRunningSubagent = (item: HerdrChatItem) =>
    item.kind === 'tool' && !!item.tool && !item.tool.done && (item.tool.name === 'Agent' || item.tool.name === 'Task');

/** Soft, with a touch of give: the glass should feel poured, not snapped. */
const MORPH = { type: 'spring', duration: 0.46, bounce: 0.16 } as const;

/**
 * Her face while she works, cut like anime keyframes: she blinks, looks up
 * to think, frowns in focus, brightens when it clicks, now and then winks.
 * Cuts are instant, as drawn animation is; the timing does the acting.
 */
// prettier-ignore
const BEATS: [face: number, hold: number][] = [
    [1, 1.6], [2, 0.11], [1, 0.9], [3, 1.0], [1, 0.35], [4, 1.3],
    [2, 0.11], [1, 0.6], [5, 0.85], [8, 0.55], [1, 1.2], [2, 0.11],
    [1, 0.7], [9, 0.6], [1, 0.9], [6, 0.75],
];
const LOOP = BEATS.reduce((sum, [, hold]) => sum + hold, 0);

/** The face at `t` seconds, and how long until the next cut. */
function beatAt(t: number): { face: number; left: number } {
    let at = ((t % LOOP) + LOOP) % LOOP;
    for (const [face, hold] of BEATS) {
        if (at < hold) return { face, left: hold - at };
        at -= hold;
    }
    return { face: 1, left: 0.1 };
}

function useExpression(phase: number, still: boolean): number {
    const [face, setFace] = useState(1);
    useEffect(() => {
        if (still) {
            setFace(1);
            return;
        }
        let timer: ReturnType<typeof setTimeout>;
        const tick = () => {
            const { face, left } = beatAt(Date.now() / 1000 + phase * 4.3);
            setFace(face);
            timer = setTimeout(tick, left * 1000 + 5);
        };
        tick();
        return () => clearTimeout(timer);
    }, [phase, still]);
    return face;
}

/** The little subagent face, bobbing gently while it works. */
function SubagentFace({ size, phase = 0 }: { size: number; phase?: number }) {
    const still = useReducedMotion() ?? false;
    const face = useExpression(phase, still);
    // Lengthens her rest a touch, so several faces drift out of step.
    const rest = 0.9 + phase * 0.35;
    const total = 0.32 + 0.34 + 0.7 + rest;
    const at = (s: number) => s / total;
    const lift = (n: number) => n * size;
    return (
        <motion.span
            aria-hidden
            className="relative block shrink-0 drop-shadow-[0_0.5px_1.5px_rgba(0,0,0,0.16)]"
            style={{ width: size, height: size, transformOrigin: '50% 100%', transformPerspective: size * 4 }}
            animate={
                still
                    ? undefined
                    : {
                          // A soft nod: settle in, rise, overshoot a hair, come to rest;
                          // the head follows the body a beat late.
                          y: [0, lift(0.025), lift(-0.08), lift(0.01), 0, 0],
                          scaleY: [1, 0.965, 1.025, 0.995, 1, 1],
                          scaleX: [1, 1.035, 0.975, 1.005, 1, 1],
                          rotate: [0, -1.5, -3.5, 2, 0, 0],
                          rotateY: [0, 4, 8, -3.5, 0, 0],
                      }
            }
            transition={still ? undefined : { duration: total, repeat: Infinity, ease: 'easeInOut', times: [0, at(0.32), at(0.66), at(1.0), at(1.36), 1] }}
        >
            {/* All nine stay loaded, so a cut never waits on an image. */}
            {FACES.map((src, i) => (
                <img
                    key={src}
                    src={src}
                    alt=""
                    draggable={false}
                    className="absolute inset-0 size-full select-none"
                    style={{ visibility: face === i + 1 ? 'visible' : 'hidden' }}
                />
            ))}
        </motion.span>
    );
}

/** A small pill beside the working bar, as tall as it: her face and how many are at work. A click opens the list. */
export function SubagentPill({ count, expanded, onToggle }: { count: number; expanded: boolean; onToggle: () => void }) {
    const { t } = useI18n();
    return (
        <motion.button
            type="button"
            layout
            onClick={onToggle}
            aria-expanded={expanded}
            aria-label={t('herdr.subagent.pill', { count })}
            title={t('herdr.subagent.pill', { count })}
            initial={{ opacity: 0, scale: 0.4 }}
            animate={{ opacity: 1, scale: 1, transition: MORPH }}
            exit={{ opacity: 0, scale: 0.4, transition: LEAVE }}
            style={{ transformOrigin: '0% 50%' }}
            className={cn(
                'flex shrink-0 items-center gap-1 rounded-full only:min-h-[38px] border border-border/70 bg-background/95 pr-3 pl-2 shadow-sm backdrop-blur',
                'transition-[background-color,transform] duration-150 ease-out hover:bg-muted/60 active:scale-[0.96]',
                expanded && 'bg-muted/60'
            )}
        >
            <SubagentFace size={24} />
            <AnimatePresence initial={false} mode="popLayout">
                <motion.span
                    key={count}
                    initial={{ opacity: 0, y: 6 }}
                    animate={{ opacity: 1, y: 0, transition: ENTER }}
                    exit={{ opacity: 0, y: -6, transition: LEAVE }}
                    className="text-[13px] font-semibold tabular-nums"
                >
                    {count}
                </motion.span>
            </AnimatePresence>
        </motion.button>
    );
}

/** The subagents at work, in a card over the working bar. A row opens that subagent's log, followed while it runs. */
export function SubagentList({ backend, paneID, subagents }: { backend: HerdrBackend; paneID: string; subagents: HerdrChatItem[] }) {
    const [open, setOpen] = useState<HerdrToolCall | null>(null);
    return (
        <>
            <motion.div
                initial={{ opacity: 0, scale: 0.2 }}
                animate={{ opacity: 1, scale: 1, transition: MORPH }}
                exit={{ opacity: 0, scale: 0.2, transition: { duration: 0.2, ease: ENTER.ease } }}
                style={{ transformOrigin: '0% 100%' }}
                className="mb-2 overflow-hidden rounded-[22px] border border-border/70 bg-background/95 shadow-md backdrop-blur"
            >
                {/* A long list scrolls inside the card rather than filling the pane. */}
                <div className="max-h-[236px] overflow-y-auto p-1.5">
                    <AnimatePresence initial={false}>
                        {subagents.map((item, index) =>
                            item.tool ? (
                                <motion.div
                                    key={item.id}
                                    layout
                                    initial={{ opacity: 0, y: 8, scale: 0.97 }}
                                    animate={{ opacity: 1, y: 0, scale: 1, transition: { ...MORPH, delay: 0.05 + 0.035 * Math.min(index, 6) } }}
                                    exit={{ opacity: 0, scale: 0.97, transition: { duration: 0.18, ease: 'easeOut' } }}
                                    style={{ transformOrigin: '50% 100%' }}
                                >
                                    <SubagentRow tool={item.tool} started={item.time} index={index} onOpen={() => setOpen(item.tool)} />
                                </motion.div>
                            ) : null
                        )}
                    </AnimatePresence>
                </div>
            </motion.div>
            {open && <SubagentDialog backend={backend} paneID={paneID} tool={open} onClose={() => setOpen(null)} />}
        </>
    );
}

/** One subagent at work: what it was asked, its kind, how long it has run. */
function SubagentRow({ tool, started, index, onOpen }: { tool: HerdrToolCall; started: Date | null; index: number; onOpen: () => void }) {
    const { t } = useI18n();
    const now = useNow(1000);
    const str = (key: string) => (typeof tool.input[key] === 'string' ? (tool.input[key] as string) : null);
    const since = started && started.getTime() < now + 60_000 ? started.getTime() : null;
    return (
        <button
            type="button"
            onClick={onOpen}
            title={t('herdr.subagent.openLog')}
            className="flex min-h-[50px] w-full items-center gap-2.5 rounded-[17px] px-2 py-1.5 text-left transition-[background-color,transform] duration-150 ease-out hover:bg-muted/70 active:scale-[0.985]"
        >
            <span className="flex size-9 shrink-0 items-center justify-center">
                <SubagentFace size={32} phase={index * 0.9} />
            </span>
            <span className="flex min-w-0 flex-1 flex-col gap-px">
                <span className="truncate text-left text-[13px] font-medium">{str('description') ?? tool.summary ?? t('herdr.subagent.title')}</span>
                <span className="shimmer-text shimmer-text-active truncate text-left text-[12px] text-muted-foreground">
                    {str('subagent_type') ?? 'general-purpose'}
                </span>
            </span>
            {since !== null && <span className="shrink-0 text-[12px] tabular-nums text-muted-foreground/80">{stopwatch(now - since)}</span>}
            <ChevronRight className="size-3.5 shrink-0 text-muted-foreground/70" />
        </button>
    );
}
