// Pure helpers for shaping run_script (PTC) results. Kept dependency-free so they
// are unit-testable without booting Electron.

/** Bounded string preview of a value for UI observability (never sent to the model). */
export function serializeForUiPreview(value: unknown, max: number): string {
    let s: string;
    try {
        s = typeof value === 'string' ? value : JSON.stringify(value);
    } catch {
        s = String(value);
    }
    if (s == null) return '';
    return s.length > max ? `${s.slice(0, max)}…` : s;
}

/**
 * run_script returns rich per-inner-call detail (args, resultPreview) for the UI.
 * Strip those before the model sees the result so inner tool results never re-enter
 * the model's context — the whole point of PTC. Leaves name/ok/durationMs/error for
 * a lean summary the model can still reason about.
 */
export function stripPtcInnerCallDetailForModel(output: unknown): unknown {
    if (!output || typeof output !== 'object') return output;
    const o = output as Record<string, unknown>;
    if (!Array.isArray(o.toolCalls)) return output;
    return {
        ...o,
        toolCalls: o.toolCalls.map((c: unknown) => {
            if (!c || typeof c !== 'object') return c;
            const call = c as Record<string, unknown>;
            return { name: call.name, ok: call.ok, durationMs: call.durationMs, error: call.error };
        }),
    };
}
