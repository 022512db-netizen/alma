import { accessSync, constants as fsConstants, statSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import type { AgyUsageWindow } from './agy-usage';

const BUILTIN_REMOTE_ACP_COMMANDS = new Set(['remote-acp', 'alma-remote-acp', 'agy-remote', 'agy-remote-acp', '__alma_remote_acp__']);

const AGY_COMMAND_NAMES = new Set(['agy', 'agy-acp']);

const PLACEHOLDER_ACP_API_KEY = 'acp-provider';

export interface RemoteAcpProviderInput {
    acpCommand?: string | null;
    acpArgs?: readonly string[] | null;
    baseURL?: string | null;
    apiKey?: string | null;
    acpEnv?: Record<string, unknown> | null;
}

export interface ResolvedRemoteAcpConfig {
    baseURL: string;
    token: string;
    bridge?: string;
    allowExec?: string;
    machine?: string;
    shell?: string;
    autoApprove?: string;
    coalesceMs?: string;
    fixedRoot?: string;
    targetMachine?: string;
    protocol?: string;
}

export interface ResolveGoServerBinaryOptions {
    env?: Record<string, string | undefined>;
    platform?: NodeJS.Platform;
    execPath?: string | null;
    entryPath?: string | null;
    resourcesPath?: string | null;
    cwd?: string | null;
    exists?: (filePath: string) => boolean;
}

export interface RemoteAcpSpawn {
    command: string;
    args: string[];
    env: Record<string, string>;
}

export interface FetchRemoteAgyUsageOptions {
    timeoutMs?: number;
    fetch?: typeof fetch;
}

function normalizeCommandBase(command: string | null | undefined): string {
    const trimmed = (command ?? '').trim();
    if (!trimmed) return '';
    const base = trimmed.split(/[\\/]/).pop() ?? '';
    return base.replace(/\.(cmd|exe|ps1)$/i, '').toLowerCase();
}

function readEnvStrings(acpEnv: Record<string, unknown> | null | undefined): Record<string, string> {
    const out: Record<string, string> = {};
    if (!acpEnv || typeof acpEnv !== 'object' || Array.isArray(acpEnv)) return out;
    for (const [k, v] of Object.entries(acpEnv)) {
        if (typeof v === 'string') out[k] = v;
    }
    return out;
}

function firstNonEmpty(...values: Array<string | null | undefined>): string | undefined {
    for (const raw of values) {
        if (typeof raw !== 'string') continue;
        const trimmed = raw.trim();
        if (trimmed) return trimmed;
    }
    return undefined;
}

function parseHttpUrl(raw: string | undefined): string | null {
    if (!raw) return null;
    try {
        const parsed = new URL(raw);
        if ((parsed.protocol !== 'http:' && parsed.protocol !== 'https:') || !parsed.hostname) return null;
        return raw.replace(/\/+$/, '');
    } catch {
        return null;
    }
}

function isExecutableBinary(filePath: string, platform: NodeJS.Platform): boolean {
    try {
        const st = statSync(filePath);
        if (!st.isFile()) return false;
        if (platform !== 'win32') accessSync(filePath, fsConstants.X_OK);
        return true;
    } catch {
        return false;
    }
}

function currentModuleDir(): string | null {
    try {
        return path.dirname(fileURLToPath(import.meta.url));
    } catch {
        return null;
    }
}

/** 判定命令是否属于内置远程 ACP 标识（忽略路径前缀、大小写与可执行后缀）。 */
export function isBuiltinRemoteAcpCommand(command: string | null | undefined): boolean {
    return BUILTIN_REMOTE_ACP_COMMANDS.has(normalizeCommandBase(command));
}

/** 从 Provider 配置与 acpEnv 解析内置远程 ACP 连接参数，不命中时返回 null。 */
export function resolveRemoteAcpConfig(provider: RemoteAcpProviderInput | null | undefined): ResolvedRemoteAcpConfig | null {
    if (!provider) return null;

    const cmdBase = normalizeCommandBase(provider.acpCommand);
    const cmdAllowed = !cmdBase || BUILTIN_REMOTE_ACP_COMMANDS.has(cmdBase) || AGY_COMMAND_NAMES.has(cmdBase);
    if (!cmdAllowed) return null;

    const env = readEnvStrings(provider.acpEnv);
    const rawUrl = firstNonEmpty(env.REMOTE_ACP_URL, env.AGY_ACP_URL, env.ALMA_REMOTE_ACP_URL, provider.baseURL);
    const baseURL = parseHttpUrl(rawUrl);
    if (!baseURL) return null;

    const tokenCandidates = [env.REMOTE_ACP_TOKEN, env.AGY_ACP_TOKEN, env.ALMA_REMOTE_ACP_TOKEN, provider.apiKey];
    const token = tokenCandidates.map(v => (typeof v === 'string' ? v.trim() : '')).find(v => v.length > 0 && v !== PLACEHOLDER_ACP_API_KEY);
    if (!token) return null;

    const config: ResolvedRemoteAcpConfig = { baseURL, token };
    const bridge = firstNonEmpty(env.REMOTE_ACP_BRIDGE, env.AGY_ACP_BRIDGE);
    if (bridge) config.bridge = bridge;
    const allowExec = firstNonEmpty(env.REMOTE_ACP_ALLOW_EXEC, env.AGY_ACP_ALLOW_EXEC);
    if (allowExec) config.allowExec = allowExec;
    const machine = firstNonEmpty(env.REMOTE_ACP_MACHINE, env.AGY_ACP_MACHINE);
    if (machine) config.machine = machine;
    const shell = firstNonEmpty(env.REMOTE_ACP_SHELL, env.AGY_ACP_SHELL);
    if (shell) config.shell = shell;
    const autoApprove = firstNonEmpty(env.REMOTE_ACP_AUTO_APPROVE, env.AGY_ACP_AUTO_APPROVE);
    if (autoApprove) config.autoApprove = autoApprove;
    const coalesceMs = firstNonEmpty(env.REMOTE_ACP_COALESCE_MS, env.AGY_STREAM_COALESCE_MS);
    if (coalesceMs) config.coalesceMs = coalesceMs;
    const fixedRoot = firstNonEmpty(env.REMOTE_ACP_FIXED_ROOT);
    if (fixedRoot) config.fixedRoot = fixedRoot;
    const targetMachine = firstNonEmpty(env.REMOTE_ACP_TARGET_MACHINE);
    if (targetMachine) config.targetMachine = targetMachine;
    const protocol = firstNonEmpty(env.REMOTE_ACP_PROTOCOL);
    if (protocol) config.protocol = protocol;

    return config;
}

/** 跨平台探测内置 Go `alma-server` 二进制路径。 */
export function resolveGoServerBinary(options: ResolveGoServerBinaryOptions = {}): string {
    const env = options.env ?? process.env;
    const platform = options.platform ?? process.platform;
    const pathApi = platform === 'win32' ? path.win32 : path.posix;
    const binName = platform === 'win32' ? 'alma-server.exe' : 'alma-server';
    const cwd = options.cwd === undefined ? process.cwd() : options.cwd;
    const exists = options.exists ?? ((filePath: string) => isExecutableBinary(filePath, platform));

    const envBin = firstNonEmpty(env.ALMA_GO_BIN);
    if (envBin) {
        const candidate = cwd && !pathApi.isAbsolute(envBin) ? pathApi.resolve(cwd, envBin) : envBin;
        if (exists(candidate)) return candidate;
    }

    const baseDirs: string[] = [];
    const pushDir = (dir: string | null | undefined) => {
        if (!dir) return;
        const normalized = pathApi.normalize(dir);
        if (!baseDirs.includes(normalized)) baseDirs.push(normalized);
    };

    const nodeServerEnv = firstNonEmpty(env.ALMA_NODE_SERVER);
    if (nodeServerEnv) pushDir(pathApi.dirname(nodeServerEnv));

    if (options.entryPath) {
        pushDir(pathApi.dirname(options.entryPath));
    } else if (options.entryPath === undefined && process.argv[1]) {
        pushDir(pathApi.dirname(process.argv[1]));
    }

    if (options.entryPath === undefined && options.execPath === undefined) {
        pushDir(currentModuleDir());
    }

    const execPath = options.execPath === undefined ? process.execPath : options.execPath;
    if (execPath) pushDir(pathApi.dirname(execPath));

    const appPathEnv = firstNonEmpty(env.ALMA_APP_PATH);
    if (appPathEnv) pushDir(appPathEnv);

    const resourcesPath =
        options.resourcesPath === undefined
            ? ((process as { resourcesPath?: string }).resourcesPath ?? firstNonEmpty(env.ALMA_RESOURCES_PATH) ?? null)
            : options.resourcesPath;
    if (resourcesPath) pushDir(resourcesPath);

    if (cwd) pushDir(cwd);

    const candidates: string[] = [];
    const pushCandidate = (candidate: string) => {
        const normalized = pathApi.normalize(candidate);
        if (!candidates.includes(normalized)) candidates.push(normalized);
    };

    for (const dir of baseDirs) {
        pushCandidate(pathApi.join(dir, '..', 'go', binName));
        pushCandidate(pathApi.join(dir, 'go', binName));
        pushCandidate(pathApi.join(dir, 'alma-server', 'go', binName));
        pushCandidate(pathApi.join(dir, '..', 'Resources', 'alma-server', 'go', binName));
        pushCandidate(pathApi.join(dir, 'bin', binName));
        pushCandidate(pathApi.join(dir, '..', 'bin', binName));
    }

    for (const candidate of candidates) {
        if (exists(candidate)) return candidate;
    }

    throw new Error(
        `Built-in Go "${binName}" binary was not found. Remote ACP requires the bundled Go alma-server executable (set ALMA_GO_BIN or place it under go/${binName} or bin/${binName}).`
    );
}

/** 构造调用 Go `alma-server remote-acp-stdio` 的启动命令、参数和规范化环境变量。 */
export function buildRemoteAcpSpawn(cfg: ResolvedRemoteAcpConfig, options?: ResolveGoServerBinaryOptions): RemoteAcpSpawn {
    const command = resolveGoServerBinary(options);
    const env: Record<string, string> = {
        ALMA_REMOTE_ACP_URL: cfg.baseURL,
        ALMA_REMOTE_ACP_TOKEN: cfg.token,
    };

    const setOpt = (key: string, value: string | undefined) => {
        if (!value) return;
        env[`ALMA_REMOTE_ACP_${key}`] = value;
        env[`REMOTE_ACP_${key}`] = value;
    };

    setOpt('BRIDGE', cfg.bridge);
    setOpt('ALLOW_EXEC', cfg.allowExec);
    setOpt('MACHINE', cfg.machine);
    setOpt('SHELL', cfg.shell);
    setOpt('AUTO_APPROVE', cfg.autoApprove);
    setOpt('COALESCE_MS', cfg.coalesceMs);
    setOpt('FIXED_ROOT', cfg.fixedRoot);
    setOpt('TARGET_MACHINE', cfg.targetMachine);
    setOpt('PROTOCOL', cfg.protocol);

    return {
        command,
        args: ['remote-acp-stdio'],
        env,
    };
}

/** 将远程 ACP 规范化环境变量覆盖到用户自定义 acpEnv 之上。 */
export function mergeRemoteAcpEnv(remoteEnv: Record<string, string>, userEnv?: unknown): Record<string, string> {
    const merged: Record<string, string> = {};
    if (userEnv && typeof userEnv === 'object' && !Array.isArray(userEnv)) {
        for (const [k, v] of Object.entries(userEnv as Record<string, unknown>)) {
            if (/^[A-Za-z_][A-Za-z0-9_]*$/.test(k) && typeof v === 'string') {
                merged[k] = v;
            }
        }
    }
    return { ...merged, ...remoteEnv };
}

function mapQuotaWindowName(raw: unknown): string | null {
    if (typeof raw !== 'string') return null;
    const trimmed = raw.trim();
    if (!trimmed) return null;
    if (/^(?:5\s*h|five\s*hour)/i.test(trimmed)) return 'fiveHour';
    if (/week/i.test(trimmed)) return 'weekly';
    return trimmed;
}

/** 从远端 ACP 服务拉取 `/api/quota` 并映射为本地一致的 AgyUsageWindow 数组。 */
export async function fetchRemoteAgyUsage(
    cfg: Pick<ResolvedRemoteAcpConfig, 'baseURL' | 'token'>,
    timeoutOrOptions: number | FetchRemoteAgyUsageOptions = 15_000
): Promise<AgyUsageWindow[]> {
    const timeoutMs = typeof timeoutOrOptions === 'number' ? timeoutOrOptions : (timeoutOrOptions.timeoutMs ?? 15_000);
    const fetchFn = typeof timeoutOrOptions === 'number' ? globalThis.fetch : (timeoutOrOptions.fetch ?? globalThis.fetch);
    if (typeof fetchFn !== 'function') {
        throw new Error('fetch is not available in this runtime');
    }

    const baseURL = cfg.baseURL.replace(/\/+$/, '');
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), timeoutMs);
    try {
        const res = await fetchFn(`${baseURL}/api/quota`, {
            method: 'GET',
            headers: {
                Authorization: `Bearer ${cfg.token}`,
                Accept: 'application/json',
            },
            signal: controller.signal,
        });
        if (!res.ok) {
            throw new Error(`Failed to fetch remote AGY usage: HTTP ${res.status}`);
        }

        const payload = (await res.json()) as {
            groups?: Array<{
                name?: unknown;
                group?: unknown;
                label?: unknown;
                title?: unknown;
                buckets?: Array<{
                    window?: unknown;
                    remaining_pct?: unknown;
                    remaining?: unknown;
                    reset_time?: unknown;
                    resetsAt?: unknown;
                    resetTime?: unknown;
                }>;
            }>;
        } | null;

        if (!payload || !Array.isArray(payload.groups)) {
            throw new Error('Invalid remote quota response: missing groups array');
        }

        const rows: AgyUsageWindow[] = [];
        for (const groupEntry of payload.groups) {
            if (!groupEntry || !Array.isArray(groupEntry.buckets)) continue;
            const groupName = firstNonEmpty(
                typeof groupEntry.name === 'string' ? groupEntry.name : undefined,
                typeof groupEntry.group === 'string' ? groupEntry.group : undefined,
                typeof groupEntry.label === 'string' ? groupEntry.label : undefined,
                typeof groupEntry.title === 'string' ? groupEntry.title : undefined
            );
            if (!groupName) continue;

            for (const bucket of groupEntry.buckets) {
                if (!bucket) continue;
                const windowName = mapQuotaWindowName(bucket.window);
                const rawRemaining = typeof bucket.remaining_pct === 'number' ? bucket.remaining_pct : bucket.remaining;
                const numRemaining = typeof rawRemaining === 'number' ? rawRemaining : Number(rawRemaining);
                if (!windowName || !Number.isFinite(numRemaining)) continue;

                const row: AgyUsageWindow = {
                    group: groupName,
                    window: windowName,
                    remaining: Math.max(0, Math.min(100, numRemaining)),
                };
                const rawReset = firstNonEmpty(
                    typeof bucket.reset_time === 'string' ? bucket.reset_time : undefined,
                    typeof bucket.resetsAt === 'string' ? bucket.resetsAt : undefined,
                    typeof bucket.resetTime === 'string' ? bucket.resetTime : undefined
                );
                const parsedReset = rawReset ? Date.parse(rawReset) : NaN;
                if (Number.isFinite(parsedReset) && parsedReset > 0) {
                    row.resetsAt = new Date(parsedReset).toISOString();
                }
                rows.push(row);
            }
        }
        return rows;
    } finally {
        clearTimeout(timer);
    }
}
