/** A computer as a Legion base: its size, load and toolchains (GET /api/herdr/sysinfo on others). */
import { execFile } from 'child_process';
import os from 'os';

const TOOLS: [string, string][] = [
    ['go', 'go'],
    ['node', 'node'],
    ['xcode', 'xcodebuild'],
    ['gradle', 'gradle'],
    ['rust', 'cargo'],
    ['python', 'python3'],
];

let cached: { at: number; tools: string[] } | null = null;

function has(bin: string): Promise<boolean> {
    return new Promise(resolve => {
        const cmd = process.platform === 'win32' ? 'where' : 'sh';
        const args = process.platform === 'win32' ? [bin] : ['-lc', `command -v ${bin}`];
        execFile(cmd, args, { timeout: 4000, windowsHide: true }, err => resolve(!err));
    });
}

/** Toolchains found on PATH (looked up again every ten minutes). */
export async function toolchains(): Promise<string[]> {
    if (cached && Date.now() - cached.at < 10 * 60_000) return cached.tools;
    const found = await Promise.all(TOOLS.map(async ([name, bin]) => ((await has(bin)) ? name : null)));
    const tools = found.filter((x): x is string => !!x);
    cached = { at: Date.now(), tools };
    return tools;
}

export interface SysInfo {
    label: string;
    cores: number;
    load: number;
    memUsed: number;
    memTotal: number;
    tools: string[];
}

export async function sysInfo(label?: string): Promise<SysInfo> {
    const cores = os.cpus().length || 1;
    const [l1] = os.loadavg();
    const total = os.totalmem();
    return {
        label: label || os.hostname().replace(/\.local$/, ''),
        cores,
        // Windows reports no load average.
        load: Math.max(0, Math.min(1, process.platform === 'win32' ? 0.3 : l1 / cores)),
        memUsed: total - os.freemem(),
        memTotal: total,
        tools: await toolchains(),
    };
}
