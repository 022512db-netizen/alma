import { useEffect, useLayoutEffect, useRef } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import useSWR from 'swr';
import almaIcon from '@/assets/alma-icon.png';
import herdrIcon from '@/assets/herdr-icon.png';
import { useUnreadThreads } from '@/contexts/useUnreadThreads';
import { shownUnreadCount } from '@/contexts/unreadThreadsCount';
import { useI18n } from '@/hooks/useI18n';
import type { ChatThread } from '@/lib/newChatThreads';
import { cn } from '@/lib/utils';
import { isAgentsPath, lastSidePath, useNeedsYouCount, useRememberSidePaths } from '@/lib/herdr/hooks';

// The side the thumb last showed. Each sidebar renders its own toggle, so
// switching sides mounts a new one; it starts from here and slides over
// instead of appearing at its end.
let shownAgents: boolean | null = null;

/**
 * Alma threads that finished a reply the user hasn't seen, for the Alma
 * side's count while herdr shows, as herdr's agents get one on the Alma side
 * (Discord: Been). Read from the thread lists Alma already keeps (no fetch
 * of its own), so a mark whose thread is gone doesn't count.
 */
function useAlmaUnreadCount(on: boolean): number {
    const { unreadIds } = useUnreadThreads();
    const { data: threads } = useSWR<ChatThread[]>(on ? 'threads' : null, null);
    const { data: withExternal } = useSWR<ChatThread[]>(on ? 'threads?showExternal=true' : null, null);
    return on ? shownUnreadCount(unreadIds, [threads, withExternal]) : 0;
}

/**
 * Which sidebar the card shows: Alma's threads or the agents in herdr. The
 * side follows the route (/agents… is herdr), so going back and forward,
 * deep links and ⌘⇧A all agree with it.
 */
export function SidebarSideToggle({ className }: { className?: string }) {
    const { t } = useI18n();
    const navigate = useNavigate();
    const { pathname } = useLocation();
    const agents = isAgentsPath(pathname);
    const waiting = useNeedsYouCount();
    const almaUnread = useAlmaUnreadCount(agents);
    useRememberSidePaths();
    const thumbRef = useRef<HTMLSpanElement>(null);

    useLayoutEffect(() => {
        const thumb = thumbRef.current;
        if (!thumb) return;
        const at = (side: boolean) => (side ? 'translateX(100%)' : 'translateX(0)');
        const from = shownAgents;
        shownAgents = agents;
        if (thumb.style.transform || from === null || from === agents) {
            thumb.style.transform = at(agents);
            return;
        }
        // A new sidebar: start at the side it came from, and slide only once
        // that has been painted. Alma's sidebar takes long enough to mount
        // that a transition started now would be over before the first frame.
        thumb.style.transform = at(from);
        let frame = requestAnimationFrame(() => {
            frame = requestAnimationFrame(() => {
                thumb.style.transform = at(agents);
            });
        });
        return () => {
            cancelAnimationFrame(frame);
            thumb.style.transform = at(agents);
        };
    }, [agents]);

    useEffect(() => {
        const onKey = (e: KeyboardEvent) => {
            if (e.key.toLowerCase() !== 'a' || !e.shiftKey || !(e.metaKey || e.ctrlKey) || e.altKey) return;
            e.preventDefault();
            navigate(lastSidePath(!agents));
        };
        window.addEventListener('keydown', onKey);
        return () => window.removeEventListener('keydown', onKey);
    }, [agents, navigate]);

    // Each side by its own app's icon; the side not shown fades back.
    const segment = (side: boolean, label: string, icon: string, badge?: number) => (
        <button
            type="button"
            role="radio"
            aria-checked={agents === side}
            onClick={() => agents !== side && navigate(lastSidePath(side))}
            className={cn(
                'group relative z-10 flex h-7 flex-1 items-center justify-center gap-[7px] rounded-[8px] text-[12.5px] font-medium tracking-[-0.005em] transition-[color,transform] duration-200 active:scale-[0.97]',
                agents === side ? 'text-foreground' : 'text-muted-foreground hover:text-foreground'
            )}
        >
            <img
                src={icon}
                alt=""
                draggable={false}
                className={cn(
                    '-my-1 size-[18px] shrink-0 transition-[opacity,filter] duration-200',
                    agents === side ? 'opacity-100' : 'opacity-60 grayscale group-hover:opacity-90'
                )}
            />
            {/* The count hangs off the label, outside the layout, so the
                icon and name sit in the same place with or without it. */}
            <span className="relative">
                {label}
                {badge !== undefined && (
                    <span
                        aria-hidden={!badge}
                        className={cn(
                            'absolute top-1/2 left-full ml-1.5 min-w-4 -translate-y-1/2 rounded-full bg-foreground/[0.08] px-1 text-center text-[10px] font-semibold leading-4 text-foreground/80 tabular-nums transition-[opacity,scale] duration-200',
                            badge ? 'scale-100 opacity-100' : 'scale-75 opacity-0'
                        )}
                    >
                        {badge || null}
                    </span>
                )}
            </span>
        </button>
    );

    return (
        <div className={cn('relative z-10 px-2.5 pb-1.5', className)} style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
            <div
                role="radiogroup"
                aria-label={t('herdr.toggle.label')}
                title={t('herdr.toggle.shortcut')}
                className="relative flex rounded-[10px] bg-foreground/[0.045] p-[2px] ring-1 ring-foreground/[0.04] ring-inset"
            >
                <span
                    ref={thumbRef}
                    aria-hidden
                    className="absolute top-[2px] bottom-[2px] left-[2px] w-[calc(50%-2px)] rounded-[8px] bg-background shadow-[0_1px_2px_rgba(0,0,0,0.08),0_0_0_0.5px_rgba(0,0,0,0.06)] transition-transform duration-[280ms] ease-[cubic-bezier(0.32,0.72,0,1)] motion-reduce:transition-none dark:bg-white/[0.09] dark:shadow-[0_1px_2px_rgba(0,0,0,0.3),inset_0_0.5px_0_rgba(255,255,255,0.06)]"
                />
                {segment(false, 'Alma', almaIcon, almaUnread)}
                {segment(true, 'Herdr', herdrIcon, agents ? 0 : waiting)}
            </div>
        </div>
    );
}
