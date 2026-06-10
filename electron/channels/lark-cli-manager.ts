/* eslint-disable @typescript-eslint/no-explicit-any */
/**
 * Lark CLI Manager
 *
 * Manages the official Feishu/Lark CLI (`lark-cli`, github.com/larksuite/cli):
 * - Auto-download/install of the CLI binary (GitHub releases, npmmirror fallback)
 * - QR-scan connection via the CLI's device-flow app registration
 *   (`lark-cli config init --new`): the user scans ONE QR code with the
 *   Feishu/Lark mobile app and an app is auto-provisioned — no app_id/app_secret
 *   ever touches the UI. Works for both Feishu (CN) and Lark (international).
 * - Thin `run()` wrapper used by FeishuBot for all OpenAPI traffic, so token
 *   management, refresh and brand/domain routing all live in the CLI.
 */

import * as fs from 'fs';
import * as path from 'path';
import * as os from 'os';
import { spawn, ChildProcess } from 'child_process';

export type FeishuBrand = 'feishu' | 'lark';

export type ConnectPhase = 'idle' | 'installing' | 'pending_scan' | 'finalizing' | 'connected' | 'error';

export interface ConnectState {
    phase: ConnectPhase;
    brand: FeishuBrand;
    /** Device-flow verification URL the user opens by scanning the QR */
    verificationUrl: string | null;
    /** data:image/png;base64 QR for verificationUrl */
    qrDataUrl: string | null;
    error: string | null;
    /** Whether a lark-cli app config already exists (i.e. previously connected) */
    configured: boolean;
    /** Raw `config show` payload when configured (shape defined by the CLI) */
    appInfo: any | null;
    cliVersion: string | null;
    cliPath: string | null;
}

interface RunResult {
    code: number;
    stdout: string;
    stderr: string;
}

const FALLBACK_CLI_VERSION = '1.0.51';
const INSTALL_DIR = path.join(os.homedir(), '.config', 'alma', 'lark-cli');
const QR_URL_RE = /https?:\/\/[^\s'"]+\/page\/cli\?[^\s'"]+/;

function debugLog(msg: string, ...args: unknown[]) {
    const line = `${new Date().toISOString()} ${msg} ${args.map(a => (typeof a === 'object' ? JSON.stringify(a) : String(a))).join(' ')}\n`;
    try {
        const logDir = path.join(os.tmpdir(), 'alma-logs');
        if (!fs.existsSync(logDir)) fs.mkdirSync(logDir, { recursive: true });
        const date = new Date().toISOString().slice(0, 10);
        fs.appendFileSync(path.join(logDir, `lark-cli-${date}.log`), line);
    } catch {
        /* ignore */
    }
    console.log(msg, ...args);
}

function stripAnsi(s: string): string {
    // eslint-disable-next-line no-control-regex
    return s.replace(/\[[0-9;]*[A-Za-z]/g, '');
}

export class LarkCliManager {
    private phase: ConnectPhase = 'idle';
    private brand: FeishuBrand = 'feishu';
    private verificationUrl: string | null = null;
    private qrDataUrl: string | null = null;
    private lastError: string | null = null;
    private appInfo: any | null = null;
    private cliVersion: string | null = null;
    private resolvedCliPath: string | null = null;
    private initProcess: ChildProcess | null = null;
    private installPromise: Promise<string> | null = null;
    private onConnected: (() => void) | null = null;

    /** Called after a connect flow completes so the server can (re)start the bot. */
    setOnConnected(cb: () => void): void {
        this.onConnected = cb;
    }

    // ── Binary resolution & install ──

    private managedBinaryPath(): string {
        const ext = process.platform === 'win32' ? '.exe' : '';
        return path.join(INSTALL_DIR, 'bin', `lark-cli${ext}`);
    }

    /** Find lark-cli: Alma-managed install first, then PATH and common npm prefixes. */
    findCli(): string | null {
        if (this.resolvedCliPath && fs.existsSync(this.resolvedCliPath)) return this.resolvedCliPath;

        const candidates: string[] = [this.managedBinaryPath()];
        const ext = process.platform === 'win32' ? '.exe' : '';
        const pathDirs = (process.env.PATH || '').split(path.delimiter);
        for (const dir of pathDirs) {
            if (dir) candidates.push(path.join(dir, `lark-cli${ext}`));
        }
        // Common npm global prefixes not always on Electron's PATH
        candidates.push(path.join(os.homedir(), '.hermes', 'node', 'bin', 'lark-cli'), '/usr/local/bin/lark-cli', '/opt/homebrew/bin/lark-cli');

        for (const c of candidates) {
            try {
                if (fs.existsSync(c) && fs.statSync(c).isFile()) {
                    this.resolvedCliPath = c;
                    return c;
                }
            } catch {
                /* ignore */
            }
        }
        return null;
    }

    private async resolveLatestVersion(): Promise<string> {
        const controller = new AbortController();
        const timeout = setTimeout(() => controller.abort(), 8000);
        try {
            const resp = await fetch('https://registry.npmjs.org/@larksuite/cli/latest', { signal: controller.signal });
            if (resp.ok) {
                const data = await resp.json();
                if (typeof data?.version === 'string') return data.version.replace(/-.*$/, '');
            }
        } catch {
            /* fall through */
        } finally {
            clearTimeout(timeout);
        }
        return FALLBACK_CLI_VERSION;
    }

    /** Download + extract the lark-cli release binary into the Alma-managed dir. */
    async ensureInstalled(): Promise<string> {
        const existing = this.findCli();
        if (existing) return existing;
        if (this.installPromise) return this.installPromise;

        this.installPromise = this.installBinary().finally(() => {
            this.installPromise = null;
        });
        return this.installPromise;
    }

    private async installBinary(): Promise<string> {
        const platformMap: Record<string, string> = { darwin: 'darwin', linux: 'linux', win32: 'windows' };
        const archMap: Record<string, string> = { x64: 'amd64', arm64: 'arm64' };
        const platform = platformMap[process.platform];
        const arch = archMap[process.arch];
        if (!platform || !arch) throw new Error(`Unsupported platform for lark-cli: ${process.platform}/${process.arch}`);

        const version = await this.resolveLatestVersion();
        const ext = process.platform === 'win32' ? '.zip' : '.tar.gz';
        const archiveName = `lark-cli-${version}-${platform}-${arch}${ext}`;
        const urls = [
            `https://github.com/larksuite/cli/releases/download/v${version}/${archiveName}`,
            `https://registry.npmmirror.com/-/binary/lark-cli/v${version}/${archiveName}`,
        ];

        const binDir = path.join(INSTALL_DIR, 'bin');
        fs.mkdirSync(binDir, { recursive: true });
        const archivePath = path.join(INSTALL_DIR, archiveName);

        let lastErr: Error | null = null;
        for (const url of urls) {
            try {
                debugLog('[LarkCli] Downloading', url);
                const controller = new AbortController();
                const timeout = setTimeout(() => controller.abort(), 120_000);
                const resp = await fetch(url, { signal: controller.signal, redirect: 'follow' });
                clearTimeout(timeout);
                if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
                const buf = Buffer.from(await resp.arrayBuffer());
                fs.writeFileSync(archivePath, buf);
                lastErr = null;
                break;
            } catch (err) {
                lastErr = err instanceof Error ? err : new Error(String(err));
                debugLog('[LarkCli] Download failed:', lastErr.message);
            }
        }
        if (lastErr) throw new Error(`Failed to download lark-cli: ${lastErr.message}`);

        // Extract (tar handles both .tar.gz and .zip on win10+ bsdtar)
        await new Promise<void>((resolve, reject) => {
            const tar = spawn('tar', ['-xf', archivePath, '-C', binDir], { stdio: 'ignore' });
            tar.on('error', reject);
            tar.on('exit', code => (code === 0 ? resolve() : reject(new Error(`tar exited with ${code}`))));
        });
        try {
            fs.unlinkSync(archivePath);
        } catch {
            /* ignore */
        }

        // The archive may contain the binary at its root or under a folder — locate it.
        const binName = process.platform === 'win32' ? 'lark-cli.exe' : 'lark-cli';
        let binPath = path.join(binDir, binName);
        if (!fs.existsSync(binPath)) {
            const found = this.findFileRecursive(binDir, binName, 2);
            if (!found) throw new Error('lark-cli binary not found in extracted archive');
            binPath = found;
        }
        if (process.platform !== 'win32') fs.chmodSync(binPath, 0o755);

        this.resolvedCliPath = binPath;
        this.cliVersion = version;
        debugLog('[LarkCli] Installed lark-cli', version, 'at', binPath);
        return binPath;
    }

    private findFileRecursive(dir: string, name: string, depth: number): string | null {
        if (depth < 0) return null;
        for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
            const p = path.join(dir, entry.name);
            if (entry.isFile() && entry.name === name) return p;
            if (entry.isDirectory()) {
                const found = this.findFileRecursive(p, name, depth - 1);
                if (found) return found;
            }
        }
        return null;
    }

    // ── Process execution ──

    private childEnv(): NodeJS.ProcessEnv {
        const env = { ...process.env };
        // lark-cli refuses `config init` inside agent workspaces flagged by these vars
        delete env.OPENCLAW_HOME;
        delete env.HERMES_HOME;
        return env;
    }

    /**
     * Run a lark-cli command and capture output.
     * Used by the connection flow and by FeishuBot for all API traffic.
     */
    async run(args: string[], opts: { timeoutMs?: number; cwd?: string; stdin?: string } = {}): Promise<RunResult> {
        const cli = this.findCli();
        if (!cli) throw new Error('lark-cli not installed');
        const timeoutMs = opts.timeoutMs ?? 60_000;

        return new Promise<RunResult>(resolve => {
            const child = spawn(cli, args, {
                cwd: opts.cwd,
                env: this.childEnv(),
                stdio: ['pipe', 'pipe', 'pipe'],
            });
            let stdout = '';
            let stderr = '';
            let settled = false;
            const timer = setTimeout(() => {
                if (settled) return;
                settled = true;
                try {
                    child.kill('SIGKILL');
                } catch {
                    /* ignore */
                }
                resolve({ code: -1, stdout, stderr: stderr + '\n[timeout]' });
            }, timeoutMs);

            child.stdout?.on('data', d => (stdout += d.toString()));
            child.stderr?.on('data', d => (stderr += d.toString()));
            if (opts.stdin !== undefined) {
                child.stdin?.write(opts.stdin);
            }
            child.stdin?.end();
            child.on('error', err => {
                if (settled) return;
                settled = true;
                clearTimeout(timer);
                resolve({ code: -1, stdout, stderr: `${stderr}\n${err.message}` });
            });
            child.on('exit', code => {
                if (settled) return;
                settled = true;
                clearTimeout(timer);
                resolve({ code: code ?? -1, stdout, stderr });
            });
        });
    }

    /** Parse the first JSON object found in CLI output (defensive against banners/log lines). */
    parseJson(output: string): any | null {
        const text = stripAnsi(output).trim();
        try {
            return JSON.parse(text);
        } catch {
            /* try line-by-line / first brace */
        }
        const start = text.indexOf('{');
        if (start >= 0) {
            try {
                return JSON.parse(text.slice(start));
            } catch {
                /* give up */
            }
        }
        return null;
    }

    // ── State queries ──

    async isConfigured(): Promise<boolean> {
        if (!this.findCli()) return false;
        const res = await this.run(['config', 'show'], { timeoutMs: 15_000 });
        const parsed = this.parseJson(res.stdout || res.stderr);
        if (parsed && parsed.ok === false) return false;
        if (res.code !== 0) return false;
        this.appInfo = parsed;
        return true;
    }

    async getCliVersion(): Promise<string | null> {
        if (this.cliVersion) return this.cliVersion;
        if (!this.findCli()) return null;
        const res = await this.run(['--version'], { timeoutMs: 10_000 });
        const m = stripAnsi(res.stdout).match(/(\d+\.\d+\.\d+)/);
        this.cliVersion = m ? m[1] : null;
        return this.cliVersion;
    }

    async getState(): Promise<ConnectState> {
        // When idle, reflect on-disk reality (e.g. connected in a previous session)
        if (this.phase === 'idle' || this.phase === 'connected') {
            const configured = await this.isConfigured().catch(() => false);
            if (configured) this.phase = 'connected';
            else if (this.phase === 'connected') this.phase = 'idle';
        }
        return {
            phase: this.phase,
            brand: this.brand,
            verificationUrl: this.verificationUrl,
            qrDataUrl: this.qrDataUrl,
            error: this.lastError,
            configured: this.phase === 'connected',
            appInfo: this.appInfo,
            cliVersion: await this.getCliVersion().catch(() => null),
            cliPath: this.findCli(),
        };
    }

    // ── Connect flow (one QR scan) ──

    async startConnect(brand: FeishuBrand): Promise<ConnectState> {
        if (this.phase === 'installing' || this.phase === 'pending_scan' || this.phase === 'finalizing') {
            return this.getState();
        }
        this.brand = brand;
        this.lastError = null;
        this.verificationUrl = null;
        this.qrDataUrl = null;

        try {
            this.phase = 'installing';
            await this.ensureInstalled();
        } catch (err) {
            this.phase = 'error';
            this.lastError = err instanceof Error ? err.message : String(err);
            return this.getState();
        }

        if (await this.isConfigured()) {
            this.phase = 'connected';
            this.onConnected?.();
            return this.getState();
        }

        this.launchConfigInit(brand);
        return this.getState();
    }

    private launchConfigInit(brand: FeishuBrand): void {
        const cli = this.findCli();
        if (!cli) {
            this.phase = 'error';
            this.lastError = 'lark-cli not installed';
            return;
        }

        this.phase = 'pending_scan';
        let buffer = '';
        const child = spawn(cli, ['config', 'init', '--new', '--brand', brand], {
            env: this.childEnv(),
            stdio: ['pipe', 'pipe', 'pipe'],
        });
        this.initProcess = child;
        child.stdin?.end();

        // Device-flow codes expire after a few minutes; cap the whole attempt at 10 min.
        const hardTimeout = setTimeout(
            () => {
                try {
                    child.kill('SIGKILL');
                } catch {
                    /* ignore */
                }
            },
            10 * 60 * 1000
        );

        const onData = (d: Buffer) => {
            buffer += d.toString();
            if (!this.verificationUrl) {
                const m = stripAnsi(buffer).match(QR_URL_RE);
                if (m) {
                    this.verificationUrl = m[0];
                    debugLog('[LarkCli] Verification URL:', this.verificationUrl);
                    this.generateQr(this.verificationUrl).catch(err => debugLog('[LarkCli] QR generation failed:', err?.message));
                }
            }
        };
        child.stdout?.on('data', onData);
        child.stderr?.on('data', onData);

        child.on('error', err => {
            clearTimeout(hardTimeout);
            this.initProcess = null;
            this.phase = 'error';
            this.lastError = err.message;
        });

        child.on('exit', code => {
            clearTimeout(hardTimeout);
            this.initProcess = null;
            if (this.phase !== 'pending_scan') return; // cancelled
            this.finalizeConnect(code ?? -1, buffer).catch(err => {
                this.phase = 'error';
                this.lastError = err instanceof Error ? err.message : String(err);
            });
        });

        debugLog('[LarkCli] config init --new started, brand =', brand);
    }

    private async finalizeConnect(exitCode: number, output: string): Promise<void> {
        this.phase = 'finalizing';
        this.verificationUrl = null;
        this.qrDataUrl = null;

        if (exitCode !== 0) {
            this.phase = 'error';
            const tail = stripAnsi(output).trim().split('\n').slice(-3).join(' ').slice(0, 300);
            this.lastError = tail || `lark-cli config init exited with code ${exitCode}`;
            debugLog('[LarkCli] config init failed:', this.lastError);
            return;
        }

        if (await this.isConfigured()) {
            this.phase = 'connected';
            this.lastError = null;
            debugLog('[LarkCli] Connected. App info:', this.appInfo);
            this.onConnected?.();
        } else {
            this.phase = 'error';
            this.lastError = '连接验证失败：lark-cli 配置未生效';
        }
    }

    private async generateQr(url: string): Promise<void> {
        const { default: QRCode } = await import('qrcode');
        this.qrDataUrl = await QRCode.toDataURL(url, { width: 320, margin: 2 });
    }

    cancelConnect(): void {
        if (this.initProcess) {
            try {
                this.initProcess.kill('SIGKILL');
            } catch {
                /* ignore */
            }
            this.initProcess = null;
        }
        if (this.phase === 'pending_scan' || this.phase === 'installing' || this.phase === 'error') {
            this.phase = 'idle';
            this.verificationUrl = null;
            this.qrDataUrl = null;
            this.lastError = null;
        }
    }

    /** Remove app config + tokens (full disconnect). */
    async disconnect(): Promise<void> {
        this.cancelConnect();
        if (!this.findCli()) {
            this.phase = 'idle';
            return;
        }
        // Stop the CLI's event bus daemon if it is running
        await this.run(['event', 'stop'], { timeoutMs: 15_000 }).catch(() => undefined);
        await this.run(['auth', 'logout'], { timeoutMs: 20_000, stdin: 'y\n' }).catch(() => undefined);
        await this.run(['config', 'remove'], { timeoutMs: 20_000, stdin: 'y\n' }).catch(() => undefined);
        this.appInfo = null;
        this.phase = 'idle';
        debugLog('[LarkCli] Disconnected (config removed)');
    }
}

export const larkCliManager = new LarkCliManager();
