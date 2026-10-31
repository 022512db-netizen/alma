import codexLogo from '@/assets/herdr/codex.png';
import codexMask from '@/assets/herdr/codex-mask.png';
import { CLAUDE, PI, PI_COLORS } from '@/lib/herdr/agentMarks';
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
                muted ? (
                    // The real mark's silhouette (cloud with the prompt cut out), in the row's grey.
                    <span
                        className="block bg-current"
                        style={{
                            width: box,
                            height: box,
                            mask: `url(${codexMask}) center / contain no-repeat`,
                            WebkitMask: `url(${codexMask}) center / contain no-repeat`,
                        }}
                    />
                ) : (
                    <img src={codexLogo} width={box} height={box} alt="" draggable={false} />
                )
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
