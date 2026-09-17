import path from 'node:path';

export function shellQuote(value: string): string {
    return `'${value.split("'").join("'\\''")}'`;
}

/**
 * Windows path → the form Git Bash (MSYS) keeps in `$PATH`: `C:\a\b` becomes
 * `/c/a/b`, `\\srv\share\x` becomes `//srv/share/x`. A `C:/a/b` entry is NOT
 * usable there — bash splits `$PATH` on `:`, so the drive letter becomes its
 * own entry ("C") and the rest a path relative to the MSYS root; every child
 * then gets a broken PATH back.
 */
export function toMsysPath(windowsPath: string): string {
    const forward = windowsPath.split(path.win32.sep).join('/');
    const drive = forward.match(/^([A-Za-z]):\/(.*)$/);
    if (drive) return `/${drive[1].toLowerCase()}/${drive[2]}`;
    return forward;
}

/** Process-owned wrappers, never a rewrite of the user's installed CLI. */
export function runningCliWrappers(runtime: string, source: string, electronRuntime: boolean) {
    const cmdQuote = (value: string) => `"${value.split('%').join('%%')}"`;
    return {
        posix: `#!/bin/sh\nexec ${electronRuntime ? 'env ELECTRON_RUN_AS_NODE=1 ' : ''}${shellQuote(runtime)} ${shellQuote(source)} "$@"\n`,
        windows: `@echo off\r\nsetlocal\r\n${electronRuntime ? 'set "ELECTRON_RUN_AS_NODE=1"\r\n' : ''}${cmdQuote(runtime)} ${cmdQuote(source)} %*\r\n`,
    };
}

/** Login shell startup files may reset PATH; bind the CLI after they run. */
export function bindRunningCli(command: string, directory: string | null, shellType: 'bash' | 'powershell' | 'cmd'): string {
    if (!directory) return command;
    // getShellInfo currently never selects cmd; do not emit POSIX syntax for
    // legacy callers. Its inherited PATH still points at the owned .cmd wrapper.
    if (shellType === 'cmd') return command;
    if (shellType === 'powershell') return `$env:PATH = '${directory.split("'").join("''")};' + $env:PATH; ${command}`;
    const dir = process.platform === 'win32' ? toMsysPath(directory) : directory;
    return `export PATH=${shellQuote(dir)}:"$PATH"; ${command}`;
}
