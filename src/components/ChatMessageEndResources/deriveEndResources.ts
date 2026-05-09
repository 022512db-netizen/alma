import type { UIMessage } from 'ai';
import type { AssistantEndResource } from '../../../electron/database-schema';

/**
 * Walks a single assistant message's tool parts and returns one card per
 * unique file the turn wrote/edited. Mirrors the server-side logic in
 * /api/threads/:id/file-writes but scoped to a single message.
 */
export function deriveEndResourcesFromMessage(message: UIMessage, workspacePath: string | null): AssistantEndResource[] {
    if (!message?.parts) return [];

    const seen = new Set<string>();
    const out: AssistantEndResource[] = [];

    for (const part of message.parts) {
        if (part.type !== 'tool-Write' && part.type !== 'tool-Edit') continue;

        const tp = part as {
            state?: string;
            input?: { file_path?: unknown };
            output?: { file_path?: unknown };
        };

        // Only show cards for completed tool calls — both 'done' (built-in tools)
        // and 'output-available' (ACP providers) signal completion.
        const isDone = tp.state === 'output-available' || tp.state === 'done';
        if (!isDone) continue;

        const outputPath = typeof tp.output?.file_path === 'string' ? tp.output.file_path : null;
        const inputPath = typeof tp.input?.file_path === 'string' ? tp.input.file_path : null;
        // Prefer output (always workspace-relative, post-resolve) over input (raw, may be either)
        const candidate = outputPath ?? inputPath;
        if (!candidate) continue;

        const absolute = toAbsolutePath(candidate, workspacePath);
        if (!absolute) continue;

        if (seen.has(absolute)) continue;
        seen.add(absolute);

        out.push({ type: 'file', path: absolute });
    }

    return out;
}

/** Merge explicit (skill-supplied) and derived (auto from tool parts) resources, dedup by path/target. */
export function mergeEndResources(explicit: AssistantEndResource[] | undefined, derived: AssistantEndResource[]): AssistantEndResource[] {
    const seen = new Set<string>();
    const out: AssistantEndResource[] = [];
    for (const r of [...(explicit ?? []), ...derived]) {
        const key = r.path ?? r.target;
        if (!key) {
            out.push(r);
            continue;
        }
        if (seen.has(key)) continue;
        seen.add(key);
        out.push(r);
    }
    return out;
}

function toAbsolutePath(p: string, workspacePath: string | null): string | null {
    if (!p) return null;
    // Already absolute (Unix `/` or Windows `X:\`)
    if (p.startsWith('/') || /^[A-Za-z]:[/\\]/.test(p)) return p;
    if (!workspacePath) return null;
    return joinPath(workspacePath, p);
}

function joinPath(base: string, rel: string): string {
    const cleanRel = rel.replace(/^\.\//, '').replace(/^[/\\]+/, '');
    const sep = base.includes('\\') && !base.includes('/') ? '\\' : '/';
    return base.endsWith(sep) ? `${base}${cleanRel}` : `${base}${sep}${cleanRel}`;
}
