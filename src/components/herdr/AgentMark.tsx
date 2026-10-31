import { CLAUDE, CODEX, PI, PI_COLORS } from '@/lib/herdr/agentMarks';
import { cn } from '@/lib/utils';

/**
 * Which agent runs a tab. Anything else (a shell) gets an empty slot of the
 * same size, so titles line up whatever runs beside them. `small` is the
 * sidebar row's 11px mark, and `muted` draws it in the row's grey: a list of
 * mostly one agent need not repeat its colours down the whole column.
 */
export function AgentMark({ agent, small, muted, className }: { agent: string | null; small?: boolean; muted?: boolean; className?: string }) {
    const box = small ? 11 : 14;
    return (
        <span
            aria-hidden
            className={cn('flex shrink-0 items-center justify-center', muted && 'text-foreground/40', className)}
            style={{ width: box, height: box }}
        >
            {agent === 'claude' ? (
                <svg width={box - 1} height={box - 1} viewBox="0 0 24 24">
                    <path fill={muted ? 'currentColor' : '#D97757'} d={CLAUDE} />
                </svg>
            ) : agent === 'codex' ? (
                <svg width={box} height={box} viewBox="0 0 24 24" className={muted ? undefined : 'text-foreground/75'}>
                    <path fill="currentColor" fillRule="evenodd" clipRule="evenodd" d={CODEX} />
                </svg>
            ) : agent === 'pi' ? (
                <svg width={box - 2} height={box - 2} viewBox="165.29 165.29 469.43 469.43">
                    {PI.map((d, i) => (
                        <path key={i} fill={muted ? 'currentColor' : PI_COLORS[i]} d={d} />
                    ))}
                </svg>
            ) : null}
        </span>
    );
}
