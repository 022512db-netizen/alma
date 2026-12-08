// What a Claude Code subagent said and thought, for ACP Task cards.
//
// acp-extension-claude forwards a subagent's tool calls (tagged with the parent
// Task's id) but drops its text and thinking, so an ACP Task card showed only
// "used 8 tools" (Discord: ferock). Claude Code writes every subagent's turn to
// `<config>/projects/<project>/<session>/subagents/agent-<id>.jsonl`, with a
// `agent-<id>.meta.json` beside it naming the Task tool call (`toolUseId`).
// The ACP session id is the Claude session id, so the card can be filled from
// that file.

import fs from 'fs';
import os from 'os';
import path from 'path';

export interface SubagentBlock {
    key: string;
    type: 'text' | 'reasoning';
    text: string;
}

function configDirs(home: string): string[] {
    const dirs = [process.env.CLAUDE_CONFIG_DIR, path.join(home, '.claude')].filter((d): d is string => !!d);
    return [...new Set(dirs)];
}

/** The transcript of the subagent the Task tool call `toolUseId` started in `sessionId`, if written yet. */
export function findSubagentTranscript(sessionId: string, toolUseId: string, home = os.homedir()): string | null {
    if (!/^[\w-]+$/.test(sessionId)) return null;
    for (const config of configDirs(home)) {
        const projects = path.join(config, 'projects');
        let names: string[];
        try {
            names = fs.readdirSync(projects);
        } catch {
            continue;
        }
        for (const project of names) {
            const dir = path.join(projects, project, sessionId, 'subagents');
            let files: string[];
            try {
                files = fs.readdirSync(dir);
            } catch {
                continue;
            }
            for (const f of files) {
                if (!f.endsWith('.meta.json')) continue;
                try {
                    const meta = JSON.parse(fs.readFileSync(path.join(dir, f), 'utf8')) as { toolUseId?: unknown };
                    if (meta.toolUseId === toolUseId) {
                        const transcript = path.join(dir, f.replace(/\.meta\.json$/, '.jsonl'));
                        if (fs.existsSync(transcript)) return transcript;
                    }
                } catch {
                    /* being written */
                }
            }
        }
    }
    return null;
}

/** The text and thinking blocks in transcript lines, in order. */
export function subagentBlocks(lines: string[]): SubagentBlock[] {
    const out: SubagentBlock[] = [];
    for (const line of lines) {
        if (!line.trim()) continue;
        let record: { type?: unknown; uuid?: unknown; message?: { content?: unknown } };
        try {
            record = JSON.parse(line);
        } catch {
            continue;
        }
        if (record.type !== 'assistant' || !Array.isArray(record.message?.content)) continue;
        const uuid = typeof record.uuid === 'string' ? record.uuid : '';
        record.message.content.forEach((block: { type?: unknown; text?: unknown; thinking?: unknown }, i: number) => {
            if (block?.type === 'text' && typeof block.text === 'string' && block.text.trim()) {
                out.push({ key: `${uuid}:${i}`, type: 'text', text: block.text });
            } else if (block?.type === 'thinking' && typeof block.thinking === 'string' && block.thinking.trim()) {
                out.push({ key: `${uuid}:${i}`, type: 'reasoning', text: block.thinking });
            }
        });
    }
    return out;
}

/**
 * Follows one subagent transcript while it grows: each `read()` returns the
 * text and thinking blocks written since the last one. Only whole lines count,
 * so a line caught mid-write is read the next time.
 */
export class SubagentTranscriptReader {
    private file: string | null = null;
    private offset = 0;
    private seen = new Set<string>();
    private lastLookup = 0;

    constructor(
        private readonly sessionId: string,
        private readonly toolUseId: string,
        private readonly home = os.homedir()
    ) {}

    read(now = Date.now()): SubagentBlock[] {
        if (!this.file) {
            // The meta file may not exist yet when the first child call arrives.
            if (now - this.lastLookup < 500) return [];
            this.lastLookup = now;
            this.file = findSubagentTranscript(this.sessionId, this.toolUseId, this.home);
            if (!this.file) return [];
        }
        let chunk: string;
        try {
            const size = fs.statSync(this.file).size;
            if (size <= this.offset) return [];
            const fd = fs.openSync(this.file, 'r');
            try {
                const buf = Buffer.alloc(size - this.offset);
                fs.readSync(fd, buf, 0, buf.length, this.offset);
                chunk = buf.toString('utf8');
            } finally {
                fs.closeSync(fd);
            }
        } catch {
            return [];
        }
        const end = chunk.lastIndexOf('\n');
        if (end < 0) return [];
        this.offset += Buffer.byteLength(chunk.slice(0, end + 1), 'utf8');
        return subagentBlocks(chunk.slice(0, end).split('\n')).filter(b => {
            if (this.seen.has(b.key)) return false;
            this.seen.add(b.key);
            return true;
        });
    }
}

/** One part of a subagent's run, in the shape of a UIMessage part. */
export type SubagentRunPart =
    | { type: 'text' | 'reasoning'; text: string }
    | {
          type: 'dynamic-tool';
          toolName: string;
          toolCallId: string;
          state: 'input-available' | 'output-available' | 'output-error';
          input: unknown;
          output?: unknown;
          errorText?: string;
      };

export interface SubagentRun {
    found: boolean;
    finished: boolean;
    parts: SubagentRunPart[];
}

const RUN_OUTPUT_CHARS = 4000;
// A transcript nobody has written to for this long belongs to a run that is
// over, whatever its meta file says (Claude Code was killed mid-run).
const RUN_STALE_MS = 10 * 60_000;

function resultText(content: unknown): string {
    if (typeof content === 'string') return content;
    if (!Array.isArray(content)) return '';
    return content
        .map((c: { type?: unknown; text?: unknown }) => (c?.type === 'text' && typeof c.text === 'string' ? c.text : c?.type === 'image' ? '[image]' : ''))
        .filter(Boolean)
        .join('\n');
}

function clip(text: string): string {
    return text.length > RUN_OUTPUT_CHARS ? `${text.slice(0, RUN_OUTPUT_CHARS)}\n…` : text;
}

/**
 * Folds transcript lines into `parts`: the subagent's words and thinking, and
 * its tool calls with their results. `tools` maps a call id to its part.
 */
export function foldSubagentRun(lines: string[], parts: SubagentRunPart[], tools: Map<string, number>): void {
    for (const line of lines) {
        // Request shapes and blobs are large and never a turn: skip them unparsed.
        if (!line.trim() || (line.startsWith('{"type":"') && !line.startsWith('{"type":"assistant"') && !line.startsWith('{"type":"user"'))) continue;
        let record: { type?: unknown; message?: { content?: unknown } };
        try {
            record = JSON.parse(line);
        } catch {
            continue;
        }
        const content = record.message?.content;
        if (!Array.isArray(content)) continue;
        for (const block of content as Array<Record<string, unknown>>) {
            if (!block || typeof block !== 'object') continue;
            if (record.type === 'assistant') {
                if (block.type === 'text' && typeof block.text === 'string' && block.text.trim()) {
                    parts.push({ type: 'text', text: block.text });
                } else if (block.type === 'thinking' && typeof block.thinking === 'string' && block.thinking.trim()) {
                    parts.push({ type: 'reasoning', text: block.thinking });
                } else if (block.type === 'tool_use' && typeof block.id === 'string' && typeof block.name === 'string' && !tools.has(block.id)) {
                    tools.set(block.id, parts.length);
                    parts.push({ type: 'dynamic-tool', toolName: block.name, toolCallId: block.id, state: 'input-available', input: block.input ?? {} });
                }
            } else if (record.type === 'user' && block.type === 'tool_result' && typeof block.tool_use_id === 'string') {
                const i = tools.get(block.tool_use_id);
                const part = i === undefined ? undefined : parts[i];
                if (!part || part.type !== 'dynamic-tool') continue;
                const text = clip(resultText(block.content));
                if (block.is_error === true) {
                    part.state = 'output-error';
                    part.errorText = text || 'Error';
                } else {
                    part.state = 'output-available';
                    part.output = text;
                }
            }
        }
    }
}

/**
 * The meta file of the subagent the Task call `toolUseId` started, in any
 * session: Alma keeps no ACP session id once the turn is over. Only subagent
 * folders and meta files touched since `sinceMs` (less a minute) are read.
 */
export function findSubagentMeta(toolUseId: string, sinceMs = 0, home = os.homedir()): string | null {
    if (!/^[\w-]+$/.test(toolUseId)) return null;
    const floor = sinceMs > 0 ? sinceMs - 60_000 : 0;
    const fresh = (p: string) => {
        try {
            return fs.statSync(p).mtimeMs >= floor;
        } catch {
            return false;
        }
    };
    for (const config of configDirs(home)) {
        const projects = path.join(config, 'projects');
        let names: string[];
        try {
            names = fs.readdirSync(projects);
        } catch {
            continue;
        }
        for (const project of names) {
            let sessions: string[];
            try {
                sessions = fs.readdirSync(path.join(projects, project));
            } catch {
                continue;
            }
            for (const session of sessions) {
                const dir = path.join(projects, project, session, 'subagents');
                if (!fresh(dir)) continue;
                let files: string[];
                try {
                    files = fs.readdirSync(dir);
                } catch {
                    continue;
                }
                for (const f of files) {
                    if (!f.endsWith('.meta.json')) continue;
                    const meta = path.join(dir, f);
                    if (floor && !fresh(meta)) continue;
                    try {
                        if (fs.readFileSync(meta, 'utf8').includes(`"${toolUseId}"`)) return meta;
                    } catch {
                        /* gone */
                    }
                }
            }
        }
    }
    return null;
}

interface RunState {
    meta: string;
    offset: number;
    parts: SubagentRunPart[];
    tools: Map<string, number>;
    finished: boolean;
}

const runs = new Map<string, RunState>();
const misses = new Map<string, number>();

/**
 * The run of the Claude Code subagent a Task call started, read from its
 * transcript: what it said and thought, and each tool it called with the
 * result. A background (async) subagent goes on after the turn that started
 * it ends, so its Task card is filled from here, not from the turn's stream
 * (Discord: Kotori0629). Reads only what was appended since the last call.
 */
export function readSubagentRun(toolUseId: string, sinceMs = 0, home = os.homedir(), now = Date.now()): SubagentRun {
    let state = runs.get(toolUseId);
    if (!state) {
        if (now - (misses.get(toolUseId) ?? 0) < 2_000) return { found: false, finished: false, parts: [] };
        const meta = findSubagentMeta(toolUseId, sinceMs, home);
        if (!meta) {
            misses.set(toolUseId, now);
            if (misses.size > 500) misses.delete(misses.keys().next().value as string);
            return { found: false, finished: false, parts: [] };
        }
        misses.delete(toolUseId);
        state = { meta, offset: 0, parts: [], tools: new Map(), finished: false };
        runs.set(toolUseId, state);
        if (runs.size > 200) runs.delete(runs.keys().next().value as string);
    }
    const file = state.meta.replace(/\.meta\.json$/, '.jsonl');
    let mtime = 0;
    if (!state.finished) {
        // Finished is read before the transcript, so the lines written before
        // the meta file said so are all in this read.
        let done = false;
        try {
            done = (JSON.parse(fs.readFileSync(state.meta, 'utf8')) as { finished?: unknown }).finished === true;
        } catch {
            /* being written */
        }
        try {
            const st = fs.statSync(file);
            mtime = st.mtimeMs;
            if (st.size > state.offset) {
                const fd = fs.openSync(file, 'r');
                try {
                    const buf = Buffer.alloc(st.size - state.offset);
                    fs.readSync(fd, buf, 0, buf.length, state.offset);
                    const end = buf.lastIndexOf(10);
                    if (end >= 0) {
                        state.offset += end + 1;
                        foldSubagentRun(buf.subarray(0, end).toString('utf8').split('\n'), state.parts, state.tools);
                    }
                } finally {
                    fs.closeSync(fd);
                }
            }
        } catch {
            /* not written yet */
        }
        state.finished = done || (mtime > 0 && now - mtime > RUN_STALE_MS);
    }
    return { found: true, finished: state.finished, parts: state.parts };
}

/** Test hook: forget what was read. */
export function resetSubagentRuns(): void {
    runs.clear();
    misses.clear();
}
