/**
 * Main-process client for one long-lived MLX speech worker (mlx_tts_worker.py).
 *
 * The worker loads its model once (seconds to a minute), says `ready`, then
 * answers one JSON line per sentence. This client starts it on first use,
 * times out a load or a sentence that hangs, rejects everything in flight if
 * the process dies, and stops it after a quiet spell to give the memory back.
 */

import * as readline from 'readline';
import { spawn as nodeSpawn, type ChildProcessWithoutNullStreams } from 'child_process';

export interface WorkerLaunch {
    command: string;
    args: string[];
    env: NodeJS.ProcessEnv;
}

export interface SynthResult {
    sampleRate: number;
    samples: Float32Array;
}

export interface MlxWorkerOptions {
    /** Built lazily so a missing install is reported per call, not at import. */
    launch: () => WorkerLaunch;
    spawn?: typeof nodeSpawn;
    loadTimeoutMs?: number;
    synthTimeoutMs?: number;
    idleMs?: number;
    log?: (msg: string) => void;
}

interface Pending {
    resolve: (r: SynthResult) => void;
    reject: (e: Error) => void;
    timer: NodeJS.Timeout;
}

export class MlxWorkerClient {
    private child: ChildProcessWithoutNullStreams | null = null;
    private ready: Promise<void> | null = null;
    private nextId = 1;
    private pending = new Map<number, Pending>();
    private idleTimer: NodeJS.Timeout | null = null;
    private readonly opts: Required<Omit<MlxWorkerOptions, 'log'>> & { log: (msg: string) => void };

    constructor(opts: MlxWorkerOptions) {
        this.opts = {
            spawn: nodeSpawn,
            loadTimeoutMs: 180_000,
            synthTimeoutMs: 60_000,
            idleMs: 10 * 60_000,
            log: msg => console.warn(msg),
            ...opts,
        };
    }

    get running(): boolean {
        return this.child !== null;
    }

    /** Start the worker if needed and wait until its model is loaded. */
    start(): Promise<void> {
        if (this.ready) return this.ready;
        let launch: WorkerLaunch;
        try {
            launch = this.opts.launch();
        } catch (e) {
            return Promise.reject(e instanceof Error ? e : new Error(String(e)));
        }
        const child = this.opts.spawn(launch.command, launch.args, { stdio: ['pipe', 'pipe', 'pipe'], env: launch.env });
        this.child = child;

        const ready = new Promise<void>((resolve, reject) => {
            let settled = false;
            const settle = (err?: Error) => {
                if (settled) return;
                settled = true;
                clearTimeout(loadTimer);
                if (err) reject(err);
                else resolve();
            };
            const loadTimer = setTimeout(() => {
                settle(new Error('speech model took too long to load'));
                this.stop();
            }, this.opts.loadTimeoutMs);

            const rl = readline.createInterface({ input: child.stdout });
            rl.on('line', line => {
                const msg = parseLine(line);
                if (!msg) return;
                if (msg.event === 'ready') settle();
                else if (msg.event === 'fatal') settle(new Error(String(msg.error || 'speech worker failed to load')));
                else this.onReply(msg);
            });
            let stderrTail = '';
            child.stderr.on('data', d => {
                stderrTail = (stderrTail + String(d)).slice(-2000);
            });
            child.on('error', e => settle(e));
            child.on('exit', code => {
                rl.close();
                if (this.child === child) {
                    this.child = null;
                    this.ready = null;
                }
                const err = new Error(`speech worker exited (code ${code})`);
                settle(err);
                for (const p of this.pending.values()) {
                    clearTimeout(p.timer);
                    p.reject(err);
                }
                this.pending.clear();
                if (code !== 0 && code !== null) this.opts.log(`[tts-mlx] worker exited ${code}: ${stderrTail.trim().split('\n').slice(-3).join(' | ')}`);
            });
        });
        this.ready = ready;
        // A worker started only to warm up still goes away when nothing reads.
        ready.then(
            () => this.touch(),
            () => {}
        );
        // A failed load leaves nothing cached: the next call starts afresh.
        ready.catch(() => {
            if (this.ready === ready) this.ready = null;
        });
        return ready;
    }

    async synth(text: string): Promise<SynthResult> {
        await this.start();
        const child = this.child;
        if (!child) throw new Error('speech worker is not running');
        this.touch();
        return new Promise<SynthResult>((resolve, reject) => {
            const id = this.nextId++;
            const timer = setTimeout(() => {
                this.pending.delete(id);
                reject(new Error('speech synthesis timed out'));
                // A worker stuck on one sentence is stuck for the next too.
                this.stop();
            }, this.opts.synthTimeoutMs);
            this.pending.set(id, { resolve, reject, timer });
            child.stdin.write(JSON.stringify({ id, text }) + '\n');
        });
    }

    stop(): void {
        if (this.idleTimer) clearTimeout(this.idleTimer);
        this.idleTimer = null;
        const child = this.child;
        this.child = null;
        this.ready = null;
        if (child) {
            try {
                child.stdin.end();
            } catch {
                // ignore
            }
            child.kill();
        }
    }

    private touch(): void {
        if (this.idleTimer) clearTimeout(this.idleTimer);
        this.idleTimer = setTimeout(() => {
            if (this.pending.size === 0) this.stop();
            else this.touch();
        }, this.opts.idleMs);
        this.idleTimer.unref?.();
    }

    private onReply(msg: Record<string, unknown>): void {
        const id = Number(msg.id);
        const p = this.pending.get(id);
        if (!p) return;
        this.pending.delete(id);
        clearTimeout(p.timer);
        this.touch();
        if (msg.ok === true && typeof msg.pcm === 'string' && typeof msg.sampleRate === 'number') {
            const buf = Buffer.from(msg.pcm, 'base64');
            // Copy into a fresh, 0-offset ArrayBuffer so the Float32Array is V8-owned.
            const ab = buf.buffer.slice(buf.byteOffset, buf.byteOffset + buf.byteLength);
            p.resolve({ sampleRate: msg.sampleRate, samples: new Float32Array(ab) });
        } else {
            p.reject(new Error(String(msg.error || 'speech worker error')));
        }
    }
}

function parseLine(line: string): Record<string, unknown> | null {
    line = line.trim();
    if (!line) return null;
    try {
        const v = JSON.parse(line);
        return v && typeof v === 'object' ? (v as Record<string, unknown>) : null;
    } catch {
        return null;
    }
}
