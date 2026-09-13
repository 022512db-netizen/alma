import path from 'node:path';

export function shellQuote(value: string): string {
    return `'${value.split("'").join("'\\''")}'`;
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
    const dir = process.platform === 'win32' ? directory.split(path.win32.sep).join('/') : directory;
    return `export PATH=${shellQuote(dir)}:"$PATH"; ${command}`;
}
