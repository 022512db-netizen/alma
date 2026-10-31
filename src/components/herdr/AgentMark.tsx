import { cn } from '@/lib/utils';

/**
 * Which agent runs a tab, as a 14px mark: Claude's starburst, Codex's
 * prompt, pi's letter. Anything else (a shell) gets an empty slot of the
 * same size, so titles line up whatever runs beside them.
 */
export function AgentMark({ agent, className }: { agent: string | null; className?: string }) {
    return (
        <span aria-hidden className={cn('flex size-[14px] shrink-0 items-center justify-center', className)}>
            {agent === 'claude' ? (
                <svg width="14" height="14" viewBox="0 0 16 16" className="text-[#D97757]">
                    <g stroke="currentColor" strokeWidth="1.9" strokeLinecap="round">
                        <path d="M8 1.6v3.6M8 10.8v3.6M1.6 8h3.6M10.8 8h3.6M3.5 3.5l2.5 2.5M10 10l2.5 2.5M12.5 3.5L10 6M6 10l-2.5 2.5" />
                    </g>
                </svg>
            ) : agent === 'codex' ? (
                <svg width="14" height="14" viewBox="0 0 16 16" fill="none" className="text-foreground/60">
                    <rect x="1.5" y="2" width="13" height="12" rx="3.2" stroke="currentColor" strokeWidth="1.4" />
                    <path d="M5 6.2 7 8l-2 1.8M8.6 10.2h2.6" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
                </svg>
            ) : agent === 'pi' ? (
                <svg width="14" height="14" viewBox="0 0 16 16" fill="none" className="text-[#6474F0] dark:text-[#9DA9FF]">
                    <path d="M2.6 4.6h10.8M6.2 4.6v8.4M10.2 4.6v6.4c0 1.3.6 2 1.8 2" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" />
                </svg>
            ) : null}
        </span>
    );
}
