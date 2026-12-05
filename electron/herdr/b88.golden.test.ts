/**
 * The differential golden for the Go port of the B88 routes
 * (server-go/internal/herdr: prompt.go, task.go, restart.go, prs.go): every case in
 * testdata/b88-cases.json run through the TypeScript code, one JSON line
 * each. `HERDR_GOLDEN_UPDATE=1` writes b88-golden.jsonl; otherwise the
 * output must equal it. The Go test (TestB88Golden) compares its own output
 * to the same file, byte for byte.
 */
import fs from 'fs';
import path from 'path';
import { afterAll, describe, expect, it } from 'vitest';
import { parsePrompt } from '../../shared/lib/herdr/prompt';
import { appendAttachmentPaths, type SavedAttachment } from '../services/turnAttachments';
import { trustPrompt } from './prompt';
import { parsePR, rollUpChecks } from './prs';
import { keptFlags, resumeArgs, type ResumableAgent } from './restart';
import { findWorkspace, listWorkspaces, taskLine, type TaskResult } from './task';
import { answerSteps } from './watch';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'b88-golden.jsonl');

interface Case {
    name: string;
    op: string;
    [k: string]: unknown;
}

function run(c: Case): unknown {
    switch (c.op) {
        case 'parsePrompt':
            return parsePrompt(c.screen as string);
        case 'trustPrompt':
            return trustPrompt(c.screen as string);
        case 'answerSteps': {
            const p = parsePrompt(c.screen as string);
            return p ? answerSteps(p, c.choice as { option?: number; text?: string; submit?: boolean }) : null;
        }
        case 'listWorkspaces':
            return listWorkspaces(c.snapshot);
        case 'findWorkspace': {
            const home = process.env.HOME;
            process.env.HOME = c.home as string;
            try {
                return findWorkspace(listWorkspaces(c.snapshot), c.query as string)?.workspace_id ?? null;
            } finally {
                process.env.HOME = home;
            }
        }
        case 'taskLine':
            return taskLine(c.result as TaskResult);
        case 'appendAttachmentPaths':
            return appendAttachmentPaths(c.task as string, c.attachments as SavedAttachment[]);
        case 'keptFlags': {
            const kept = keptFlags(c.agent as ResumableAgent, c.argv as string[]);
            return { kept, resume: resumeArgs(c.agent as ResumableAgent, kept, c.session as string) };
        }
        case 'parsePR':
            return parsePR(c.json as string, c.branch as string);
        case 'rollUpChecks':
            return rollUpChecks(c.rollup);
    }
    throw new Error('unknown op ' + c.op);
}

describe('B88 golden', () => {
    const cases = JSON.parse(fs.readFileSync(path.join(TESTDATA, 'b88-cases.json'), 'utf8')) as Case[];
    const lines: string[] = [];
    for (const c of cases) {
        it(c.name, () => {
            lines.push(JSON.stringify({ name: c.name, out: run(c) ?? null }));
        });
    }
    afterAll(() => {
        const text = lines.join('\n') + '\n';
        if (process.env.HERDR_GOLDEN_UPDATE === '1') fs.writeFileSync(GOLDEN, text);
        else expect(text).toBe(fs.readFileSync(GOLDEN, 'utf8'));
    });
});
