import { useMemo } from 'react';

/**
 * The subset of a (possibly still-streaming) chart data array that can actually
 * be plotted: every entry needs a label and a finite numeric value.
 *
 * Tool arguments now reach the renderer WHILE the call streams, so the tail of
 * `data` is routinely a half-parsed object — `{label: "Bash"}` with no value
 * yet, or a value that is still a fragment. Drawing those produced NaN geometry
 * and a crash on the missing field, which is why the charts used to wait for
 * the whole turn. Skipping the incomplete tail instead lets a chart grow a
 * point at a time while always being in a valid state.
 */
export function usePlottable(data: unknown): Array<{ label: string; value: number }> {
    return useMemo(() => {
        if (!Array.isArray(data)) return [];
        const out: Array<{ label: string; value: number }> = [];
        for (const item of data) {
            if (!item || typeof item !== 'object') continue;
            const { label, value } = item as { label?: unknown; value?: unknown };
            const numeric = typeof value === 'number' ? value : typeof value === 'string' ? Number(value) : NaN;
            if (typeof label !== 'string' || !label || !Number.isFinite(numeric)) continue;
            out.push({ label, value: numeric });
        }
        return out;
    }, [data]);
}
