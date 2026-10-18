// Serializes read-modify-write tool calls that target the same file.
//
// The model routinely emits several Edit calls for one file in a single
// parallel batch. Each call reads the file, awaits, then writes the whole
// content back — without a queue they interleave and the last writer wins,
// silently dropping every other edit while all calls report success.

const tails = new Map<string, Promise<unknown>>();

export async function withFileLock<T>(resolvedPath: string, fn: () => Promise<T>): Promise<T> {
    const previous = tails.get(resolvedPath) ?? Promise.resolve();
    const run = previous.then(fn, fn);
    const tail = run.catch(() => undefined);
    tails.set(resolvedPath, tail);
    try {
        return await run;
    } finally {
        if (tails.get(resolvedPath) === tail) tails.delete(resolvedPath);
    }
}
