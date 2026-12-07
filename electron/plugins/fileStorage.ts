import * as fs from 'fs';
import * as path from 'path';

export interface FileStorage {
    get<T>(key: string, defaultValue?: T): Promise<T | undefined>;
    set(key: string, value: unknown): Promise<void>;
    delete(key: string): Promise<void>;
    keys(): Promise<string[]>;
    clear(): Promise<void>;
    /** Writes pending changes now (tests, shutdown). */
    flush(): Promise<void>;
}

// A plugin's storage.json is written from the in-memory copy at most once per
// SAVE_DELAY_MS, off the main thread, however often the plugin sets a key.
// It used to be rewritten whole, synchronously and pretty-printed, on every
// set(): Tool Monitor saves after each tool call, and with its stats grown to
// 6 MB that was seconds of blocked event loop a minute and about 1.5 MB/s of
// disk writes on a long agent session (Discord: 顺子).
const SAVE_DELAY_MS = 5000;

const pendingFlushes = new Set<() => void>();
let exitHookInstalled = false;
const installExitHook = () => {
    if (exitHookInstalled) return;
    exitHookInstalled = true;
    process.once('exit', () => {
        for (const flushSync of pendingFlushes) flushSync();
    });
};

export function createFileStorage(basePath: string, saveDelayMs = SAVE_DELAY_MS): FileStorage {
    const dataFile = path.join(basePath, 'storage.json');
    let cache: Record<string, unknown> = {};

    if (fs.existsSync(dataFile)) {
        try {
            cache = JSON.parse(fs.readFileSync(dataFile, 'utf-8'));
        } catch {
            cache = {};
        }
    }

    let dirty = false;
    let timer: ReturnType<typeof setTimeout> | null = null;
    let writing: Promise<void> | null = null;

    const flushSync = () => {
        pendingFlushes.delete(flushSync);
        if (!dirty) return;
        dirty = false;
        try {
            fs.mkdirSync(basePath, { recursive: true });
            fs.writeFileSync(dataFile, JSON.stringify(cache));
        } catch (err) {
            console.error(`[Plugins] Failed to save ${dataFile}:`, err);
        }
    };

    const writeOut = async (): Promise<void> => {
        if (timer) {
            clearTimeout(timer);
            timer = null;
        }
        while (writing) await writing;
        if (!dirty) return;
        dirty = false;
        pendingFlushes.delete(flushSync);
        const body = JSON.stringify(cache);
        const tmp = `${dataFile}.tmp`;
        writing = (async () => {
            try {
                await fs.promises.mkdir(basePath, { recursive: true });
                await fs.promises.writeFile(tmp, body);
                await fs.promises.rename(tmp, dataFile);
            } catch (err) {
                console.error(`[Plugins] Failed to save ${dataFile}:`, err);
            } finally {
                writing = null;
            }
        })();
        await writing;
    };

    const save = () => {
        dirty = true;
        installExitHook();
        pendingFlushes.add(flushSync);
        if (timer) return;
        timer = setTimeout(() => void writeOut(), saveDelayMs);
        timer.unref?.();
    };

    return {
        async get<T>(key: string, defaultValue?: T): Promise<T | undefined> {
            const value = cache[key];
            return (value !== undefined ? value : defaultValue) as T;
        },
        async set(key: string, value: unknown): Promise<void> {
            cache[key] = value;
            save();
        },
        async delete(key: string): Promise<void> {
            delete cache[key];
            save();
        },
        async keys(): Promise<string[]> {
            return Object.keys(cache);
        },
        async clear(): Promise<void> {
            cache = {};
            save();
        },
        flush: writeOut,
    };
}
