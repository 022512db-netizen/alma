/**
 * Synchronized output (DEC private mode 2026) for Ink frames.
 *
 * Once the TUI is taller than the terminal, Ink 5 redraws every frame as
 * `clearTerminal + whole tree` in a single write. Without synchronized output
 * the terminal paints the cleared screen before the redraw arrives, so each
 * streamed chunk flashes a blank frame — and over SSH the clear and the
 * redraw often land in separate packets, making it far worse.
 *
 * Bracketing each write with `CSI ? 2026 h` / `CSI ? 2026 l` tells the
 * terminal to hold painting until the whole frame has arrived. Terminals
 * that don't know the mode ignore both sequences.
 *
 * Every write is bracketed on its own (rather than batching several writes
 * behind one begin/end pair) so an exit between writes can never leave the
 * terminal stuck in synchronized mode.
 */

export const BEGIN_SYNCHRONIZED_UPDATE = '\x1b[?2026h';
export const END_SYNCHRONIZED_UPDATE = '\x1b[?2026l';

type Writable = Pick<NodeJS.WriteStream, 'write'>;

/**
 * Return a view of `stream` whose `write()` brackets every non-empty chunk in
 * synchronized-output markers. Everything else (rows, columns, isTTY,
 * on/off('resize'), ...) goes straight to the real stream, so it can be passed
 * to Ink's `render({ stdout })` in place of `process.stdout`.
 */
export function withSynchronizedOutput<T extends Writable>(stream: T): T {
    const write = (chunk: unknown, ...rest: unknown[]): boolean => {
        const target = stream as unknown as { write: (...args: unknown[]) => boolean };
        if (typeof chunk === 'string') {
            if (chunk.length === 0) return target.write(chunk, ...rest);
            return target.write(BEGIN_SYNCHRONIZED_UPDATE + chunk + END_SYNCHRONIZED_UPDATE, ...rest);
        }
        if (chunk instanceof Uint8Array && chunk.length > 0) {
            // A Buffer chunk has no encoding; drop a string encoding argument if present.
            const args = typeof rest[0] === 'string' ? rest.slice(1) : rest;
            return target.write(Buffer.concat([Buffer.from(BEGIN_SYNCHRONIZED_UPDATE), chunk, Buffer.from(END_SYNCHRONIZED_UPDATE)]), ...args);
        }
        return target.write(chunk, ...rest);
    };

    return new Proxy(stream, {
        get(target, prop) {
            if (prop === 'write') return write;
            const value = Reflect.get(target, prop, target);
            // Bind methods to the real stream so EventEmitter/tty internals see `this === stream`.
            return typeof value === 'function' ? value.bind(target) : value;
        },
        set(target, prop, value) {
            return Reflect.set(target, prop, value, target);
        },
    });
}
