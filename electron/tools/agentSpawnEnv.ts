import * as os from 'os';
import * as path from 'path';

/**
 * The environment for a Claude Code CLI subagent (executeWithClaudeCode).
 *
 * On Windows the search path is stored as `Path`, not `PATH`. `process.env` is
 * case-insensitive there, but a spread copy of it is a plain object, so the old
 * `cleanEnv.PATH = [...extra, cleanEnv.PATH]` read `undefined` and added a
 * second key holding only the two npm/node directories. Node keeps one of the
 * case-variant duplicates when it builds the child's environment block — the
 * `PATH` one — so the child lost C:\Windows\System32 and the spawn of the
 * `cmd.exe /c claude.cmd` wrapper failed with `spawn cmd.exe ENOENT` (-4058),
 * even though cmd.exe was right where COMSPEC said (Discord report, Windows 11).
 *
 * Here every case variant collapses into the one key the platform uses, with
 * the extra directories in front of the inherited value.
 */
export function buildClaudeCodeAgentEnv(
    baseEnv: NodeJS.ProcessEnv,
    taskId: string,
    platform: NodeJS.Platform = process.platform,
    homeDir: string = os.homedir()
): NodeJS.ProcessEnv {
    const win = platform === 'win32';
    const p = win ? path.win32 : path.posix;
    const env: NodeJS.ProcessEnv = { ...baseEnv };
    // Clean env to prevent "cannot be launched inside another Claude Code session" errors
    delete env.CLAUDECODE;
    delete env.CLAUDE_CODE_ENTRYPOINT;
    env.ALMA_AGENT_ID = taskId;

    const pathKeys = Object.keys(env).filter(k => (win ? k.toLowerCase() === 'path' : k === 'PATH'));
    const key = pathKeys.find(k => k === 'Path') ?? pathKeys[0] ?? (win ? 'Path' : 'PATH');
    const inherited = pathKeys.map(k => env[k]).find(v => typeof v === 'string' && v.length > 0) ?? '';
    for (const k of pathKeys) delete env[k];

    // Common tool locations a GUI-launched Electron may not have on its PATH.
    const extraPaths = win
        ? [
              p.join(baseEnv.APPDATA || p.join(homeDir, 'AppData', 'Roaming'), 'npm'),
              p.join(baseEnv.LOCALAPPDATA || p.join(homeDir, 'AppData', 'Local'), 'Programs', 'nodejs'),
          ]
        : [p.join(homeDir, '.local/bin'), p.join(homeDir, '.local/share/mise/installs/node/22.22.0/bin'), '/usr/local/bin', '/opt/homebrew/bin'];
    env[key] = [...extraPaths, inherited].filter(Boolean).join(p.delimiter);
    return env;
}
