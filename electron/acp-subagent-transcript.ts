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
