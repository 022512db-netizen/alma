// How an agent Alma starts in a herdr pane learns to hand the user a file:
// one line added to its system prompt on the command line Alma types
// (`agent.start`), never a file in the user's own folders. Without it
// agents print a path, or mail the file.

import fs from 'fs';
import os from 'os';
import path from 'path';

export const SEND_HINT =
    'You run in a Herdr pane and the user follows this chat in Alma, on their computer or phone. To give them a file, run: alma send file "/absolute/path" "caption" (alma send photo for a picture; ~/.local/bin/alma if alma is not on PATH). It shows in their chat as a file they can open. Never email or upload a file to deliver it.';

/**
 * The agent's arguments with the hint added, when the agent takes one
 * without replacing something the user set: Claude Code and pi append it to
 * their prompt; Codex takes it as developer_instructions only when the
 * user's config has none. A command line that already sets the prompt
 * (a restart keeps its flags) is left as it is.
 */
export function withSendHint(kind: string, args: string[], home = os.homedir(), env: Partial<NodeJS.ProcessEnv> = process.env): string[] {
    const has = (...flags: string[]) => args.some(a => flags.some(f => a === f || a.startsWith(`${f}=`)));
    if (kind === 'claude') {
        if (has('--append-system-prompt', '--system-prompt', '-p', '--print')) return args;
        return [...args, '--append-system-prompt', SEND_HINT];
    }
    if (kind === 'pi') {
        if (has('--append-system-prompt', '--system-prompt')) return args;
        // pi's own APPEND_SYSTEM.md would give way to the flag.
        if (exists(path.join(home, '.pi', 'agent', 'APPEND_SYSTEM.md'))) return args;
        return [...args, '--append-system-prompt', SEND_HINT];
    }
    if (kind === 'codex') {
        if (args.some(a => a.includes('developer_instructions'))) return args;
        if (args.some(a => a === 'resume' || a === 'fork' || a === 'exec' || a === 'e')) return args;
        const config = path.join(env.CODEX_HOME || path.join(home, '.codex'), 'config.toml');
        if (read(config).includes('developer_instructions')) return args;
        return ['-c', `developer_instructions=${JSON.stringify(SEND_HINT)}`, ...args];
    }
    return args;
}

/**
 * Alma 0.4.997 wrote an alma-send-file skill into the agents' skills
 * folders; this takes back the copies it wrote (those still carrying its
 * marker) and the folder, when nothing else is in it.
 */
export function removeSendSkill(home = os.homedir(), env: Partial<NodeJS.ProcessEnv> = process.env): string[] {
    const roots = [
        env.CLAUDE_CONFIG_DIR || path.join(home, '.claude'),
        env.CODEX_HOME || path.join(home, '.codex'),
        path.join(home, '.agents'),
        path.join(home, '.pi', 'agent'),
        path.join(home, '.omp', 'agent'),
    ];
    const removed: string[] = [];
    for (const root of new Set(roots)) {
        const dir = path.join(root, 'skills', 'alma-send-file');
        const file = path.join(dir, 'SKILL.md');
        if (!read(file).includes('<!-- alma-managed-skill:')) continue;
        try {
            fs.unlinkSync(file);
            if (fs.readdirSync(dir).length === 0) fs.rmdirSync(dir);
            removed.push(file);
        } catch {
            // left as it is
        }
    }
    return removed;
}

function read(file: string): string {
    try {
        return fs.readFileSync(file, 'utf8');
    } catch {
        return '';
    }
}

function exists(file: string): boolean {
    try {
        return fs.existsSync(file);
    } catch {
        return false;
    }
}
