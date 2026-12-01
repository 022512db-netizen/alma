// pi's reply while it streams.
//
// pi writes a reply into its session file only once the whole message is
// done (thinking, text and tool calls together), so Alma's chat, which reads
// that file, showed nothing for as long as pi was answering and then the
// whole reply at once, while the terminal showed it word by word. The pi
// extension below hands Alma the message being written: on each update it
// (at most every EVERY_MS) puts the partial message in
// `~/.cache/alma/pi-live/<session id>.json`, and takes the file away when
// the message ends. The chat stream (index.ts) shows it with the ids the
// finished message gets (transcript.ts, piMessageId), so the finished one
// takes its place.

import fs from 'fs';
import os from 'os';
import path from 'path';

export const PI_LIVE_EXTENSION_NAME = 'alma-live.ts';
export const PI_LIVE_MARKER = '// alma-managed-extension: Alma keeps this file up to date. Copy it under another name to keep your changes.';

/** Where the extension leaves the message being written, one file per session. */
export function piLiveDir(home = os.homedir()): string {
    return path.join(home, '.cache', 'alma', 'pi-live');
}

export const PI_LIVE_EXTENSION = `${PI_LIVE_MARKER}
//
// Alma shows a herdr pane's pi conversation as a chat, read from pi's
// session file. pi writes a reply there only once it is done; this hands
// Alma the reply while pi writes it, so the chat follows along.
// @ts-nocheck

import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const DIR = path.join(os.homedir(), ".cache", "alma", "pi-live");
const EVERY_MS = 120;

export default function (pi) {
  // A herdr pane: HERDR_ENV in herdr's command line, HC_TERMINAL_ID in
  // herdr-core (Herdr.app), which sets no HERDR_ENV.
  if (process.env.HERDR_ENV !== "1" && !process.env.HC_TERMINAL_ID) return;
  let tui = false;
  let file = "";
  let pending = null;
  let timer;
  let last = 0;

  const fileOf = (ctx) => {
    const id = ctx?.sessionManager?.getSessionId?.();
    return typeof id === "string" && /^[A-Za-z0-9._-]+$/.test(id) ? path.join(DIR, id + ".json") : "";
  };
  const write = () => {
    timer = undefined;
    const message = pending;
    pending = null;
    if (!message || !file) return;
    last = Date.now();
    try {
      fs.mkdirSync(DIR, { recursive: true });
      const tmp = file + "." + process.pid + ".tmp";
      fs.writeFileSync(tmp, JSON.stringify({ v: 1, at: last, message }));
      fs.renameSync(tmp, file);
    } catch {}
  };
  const clear = () => {
    pending = null;
    if (timer) clearTimeout(timer);
    timer = undefined;
    if (file) {
      try {
        fs.unlinkSync(file);
      } catch {}
    }
  };

  pi.on("session_start", (_event, ctx) => {
    // The pane's own pi only: print, JSON and RPC runs have no chat.
    tui = ctx?.mode === "tui";
    clear();
    file = tui ? fileOf(ctx) : "";
  });
  pi.on("message_update", (event, ctx) => {
    if (!tui || event?.message?.role !== "assistant") return;
    const now = fileOf(ctx);
    if (now !== file) {
      clear();
      file = now;
    }
    pending = event.message;
    if (!timer) timer = setTimeout(write, Math.max(0, EVERY_MS - (Date.now() - last)));
  });
  pi.on("message_end", () => clear());
  pi.on("session_shutdown", () => clear());
}
`;

/** pi's extensions folder, when pi is installed here. */
export function piExtensionsDir(home = os.homedir()): string | null {
    const agent = path.join(home, '.pi', 'agent');
    return fs.existsSync(agent) ? path.join(agent, 'extensions') : null;
}

/**
 * Writes the extension into pi's extensions folder (with `on`) or takes
 * Alma's copy away; a copy without the marker is the user's and stays.
 * Returns the file when it was written or removed. pi loads it from its
 * next start (or `/reload`).
 */
export function syncPiLiveExtension(on: boolean, home = os.homedir()): string | null {
    const dir = piExtensionsDir(home);
    if (!dir) return null;
    const file = path.join(dir, PI_LIVE_EXTENSION_NAME);
    try {
        const cur = fs.existsSync(file) ? fs.readFileSync(file, 'utf8') : null;
        if (cur !== null && !cur.includes(PI_LIVE_MARKER)) return null; // the user's own now
        if (!on) {
            if (cur === null) return null;
            fs.rmSync(file);
            return file;
        }
        if (cur === PI_LIVE_EXTENSION) return null;
        fs.mkdirSync(dir, { recursive: true });
        fs.writeFileSync(file, PI_LIVE_EXTENSION);
        return file;
    } catch {
        return null; // a folder we may not write: the chat shows replies once they are done
    }
}

/** The id that ends a pi session file's name (`<time>_<id>.jsonl`). */
export function piSessionIdOf(file: string): string | null {
    const m = /_([A-Za-z0-9._-]+)\.jsonl$/.exec(path.basename(file));
    return m ? m[1] : null;
}

export interface PiLiveMessage {
    /** When the extension wrote it. */
    at: number;
    /** pi's assistant message so far, as `message_update` has it. */
    message: { role?: string; timestamp?: number; content?: unknown };
}

/** Reads the session's message being written; null when there is none. `mtimeMs` is the file's, to skip a read when it hasn't moved. */
export function readPiLive(sessionId: string, home = os.homedir()): (PiLiveMessage & { mtimeMs: number }) | null {
    const file = path.join(piLiveDir(home), `${sessionId}.json`);
    try {
        const st = fs.statSync(file);
        const j = JSON.parse(fs.readFileSync(file, 'utf8')) as Partial<PiLiveMessage>;
        const m = j?.message;
        if (!m || typeof m !== 'object' || m.role !== 'assistant' || !Number.isSafeInteger(m.timestamp)) return null;
        return { at: typeof j.at === 'number' ? j.at : st.mtimeMs, message: m, mtimeMs: st.mtimeMs };
    } catch {
        return null;
    }
}

/** The file's change time, or null when there is no message being written. */
export function piLiveMtime(sessionId: string, home = os.homedir()): number | null {
    try {
        return fs.statSync(path.join(piLiveDir(home), `${sessionId}.json`)).mtimeMs;
    } catch {
        return null;
    }
}

/** The tail of a session file looked at for a finished message. */
const TAIL_BYTES = 1024 * 1024;

function tailHas(file: string, needles: string[]): boolean {
    try {
        const fd = fs.openSync(file, 'r');
        try {
            const size = fs.fstatSync(fd).size;
            const len = Math.min(size, TAIL_BYTES);
            const buf = Buffer.alloc(len);
            fs.readSync(fd, buf, 0, len, size - len);
            return needles.some(needle => buf.includes(needle));
        } finally {
            fs.closeSync(fd);
        }
    } catch {
        return false;
    }
}

/**
 * One chat stream's view of the message pi is writing: `next` gives its
 * items when the extension's file moved, and nothing for a message the
 * session file already has finished (a file left behind by a pi that was
 * killed, or read in the moment between the message's line and the file
 * going), which would put the partial text back over the whole one.
 */
export class PiLiveFollow {
    private seen: number | null = null;
    /** Start times (ms) of the messages finished in the session file. */
    private readonly done = new Set<string>();
    private readonly checked = new Set<string>();

    constructor(
        private readonly file: string,
        private readonly sessionId: string,
        private readonly home = os.homedir()
    ) {}

    /** Takes note of the finished messages among the items the stream sent. */
    finished(items: readonly { id: string }[]): void {
        for (const item of items) {
            const m = /^pi:(\d+)(?::|$)/.exec(item.id);
            if (m) this.done.add(m[1]);
        }
    }

    next<T>(parse: (message: PiLiveMessage['message']) => T[]): T[] | null {
        const mtime = piLiveMtime(this.sessionId, this.home);
        if (mtime === null || mtime === this.seen) return null;
        this.seen = mtime;
        const live = readPiLive(this.sessionId, this.home);
        if (!live) return null;
        const ts = String(live.message.timestamp);
        if (this.done.has(ts)) return null;
        if (!this.checked.has(ts)) {
            this.checked.add(ts);
            if (tailHas(this.file, [`"timestamp":${ts},`, `"timestamp":${ts}}`])) {
                this.done.add(ts);
                return null;
            }
        }
        const items = parse(live.message);
        return items.length > 0 ? items : null;
    }
}
