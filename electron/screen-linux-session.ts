/**
 * The graphical session the phone's remote screen shows on Linux, when the
 * server was started outside it: a systemd service, an ssh login, a tmux
 * started before the desktop, the alma-server deploy. Its own environment
 * then has no DISPLAY or WAYLAND_DISPLAY although the user's GNOME/Xorg
 * session is right there (X: @shenggxhz).
 *
 * Where it is found, first to last:
 *   1. the native app, which runs in the session and reports its own
 *      environment when it registers with the server;
 *   2. logind: this user's x11 / wayland sessions, active and local first;
 *   3. the sockets: $XDG_RUNTIME_DIR/wayland-N, or /tmp/.X11-unix/XN owned
 *      by this user (startx from a tty, a session logind does not know).
 * What a session's processes carry (XAUTHORITY, the compositor's sockets)
 * is taken from one of this user's processes on that display; failing that,
 * the usual places (GDM's Xauthority, ~/.Xauthority, the user bus).
 */

import { execFile } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

/** The variables that make up a graphical session's environment. */
export const SESSION_ENV_KEYS = [
    'DISPLAY',
    'WAYLAND_DISPLAY',
    'XAUTHORITY',
    'XDG_RUNTIME_DIR',
    'DBUS_SESSION_BUS_ADDRESS',
    'XDG_SESSION_TYPE',
    'XDG_CURRENT_DESKTOP',
    'HYPRLAND_INSTANCE_SIGNATURE',
    'SWAYSOCK',
    'NIRI_SOCKET',
] as const;

/** What the resolver may look at, injected so tests can fake a machine. */
export interface SessionProbe {
    uid: number;
    home: string;
    /** A command's stdout, or null when it failed or is missing. */
    run(cmd: string, args: string[]): Promise<string | null>;
    exists(p: string): boolean;
    /** Entry names, [] when unreadable. */
    readdir(p: string): string[];
    /** The owner of a file, null when it can't be read. */
    ownerUid(p: string): number | null;
    /** The environments of this user's processes (only SESSION_ENV_KEYS and XDG_SESSION_ID). */
    environs(): Record<string, string>[];
}

export interface FoundSession {
    /** The variables to add: only ones the given environment lacks. */
    env: Record<string, string>;
    source: 'native' | 'logind' | 'sockets';
    /** logind's session id, where it came from logind. */
    session?: string;
}

type Env = Record<string, string | undefined>;

/** A session environment reported from outside (the native app), keeping only the known keys with sane values. */
export function sessionEnvFrom(raw: unknown): Record<string, string> | null {
    if (!raw || typeof raw !== 'object') return null;
    const out: Record<string, string> = {};
    for (const k of SESSION_ENV_KEYS) {
        const v = (raw as Record<string, unknown>)[k];
        if (typeof v === 'string' && v && v.length < 4096 && !v.includes('\0')) out[k] = v;
    }
    return out.DISPLAY || out.WAYLAND_DISPLAY ? out : null;
}

/** `loginctl show-session` output (Key=Value lines). */
export function parseLoginctlProps(text: string): Record<string, string> {
    const out: Record<string, string> = {};
    for (const line of text.split('\n')) {
        const i = line.indexOf('=');
        if (i > 0) out[line.slice(0, i).trim()] = line.slice(i + 1).trim();
    }
    return out;
}

/** The session ids `loginctl list-sessions --no-legend` lists for uid (columns: SESSION UID USER …). */
export function parseLoginctlSessions(text: string, uid: number): string[] {
    const ids: string[] = [];
    for (const line of text.split('\n')) {
        const cols = line.trim().split(/\s+/);
        if (cols.length >= 2 && cols[0] && Number(cols[1]) === uid) ids.push(cols[0]);
    }
    return ids;
}

const runtimeDir = (env: Env, probe: SessionProbe): string | null => {
    if (env.XDG_RUNTIME_DIR && probe.exists(env.XDG_RUNTIME_DIR)) return env.XDG_RUNTIME_DIR;
    const dir = `/run/user/${probe.uid}`;
    return probe.exists(dir) ? dir : null;
};

/** The compositor's socket in the runtime dir, wayland-0 before wayland-1. */
function waylandSocket(runtime: string | null, probe: SessionProbe): string | null {
    if (!runtime) return null;
    const names = probe
        .readdir(runtime)
        .filter(n => /^wayland-\d+$/.test(n))
        .sort((a, b) => Number(a.slice(8)) - Number(b.slice(8)));
    return names.find(n => probe.exists(path.join(runtime, n))) ?? null;
}

/** X displays whose socket this user owns (an X server started as them: GDM's rootless Xorg, xrdp, VNC, startx). */
function ownedXDisplays(probe: SessionProbe): string[] {
    return probe
        .readdir('/tmp/.X11-unix')
        .filter(n => /^X\d+$/.test(n))
        .sort((a, b) => Number(a.slice(1)) - Number(b.slice(1)))
        .filter(n => probe.ownerUid(`/tmp/.X11-unix/${n}`) === probe.uid)
        .map(n => `:${n.slice(1)}`);
}

const sameDisplay = (a: string | undefined, b: string) => !!a && a.replace(/\.\d+$/, '') === b.replace(/\.\d+$/, '');

/** Fills in what a session on `display` (x11) or `wayland` needs beside the display itself. */
function complete(
    env: Env,
    probe: SessionProbe,
    runtime: string | null,
    kind: 'x11' | 'wayland',
    shown: string,
    opts: { session?: string; remote?: boolean }
): Record<string, string> {
    const out: Record<string, string> = kind === 'x11' ? { DISPLAY: shown } : { WAYLAND_DISPLAY: shown };
    // One of this user's processes on that display carries the rest as the session set it.
    const matches = probe.environs().filter(e => (kind === 'x11' ? sameDisplay(e.DISPLAY, shown) : e.WAYLAND_DISPLAY === shown));
    const from = matches.find(e => opts.session && e.XDG_SESSION_ID === opts.session) ?? matches[0];
    if (from) {
        for (const k of SESSION_ENV_KEYS) {
            if (k === 'WAYLAND_DISPLAY' || (k === 'DISPLAY' && kind === 'x11')) continue;
            if (from[k] && !out[k]) out[k] = from[k];
        }
    }
    if (runtime && !out.XDG_RUNTIME_DIR) out.XDG_RUNTIME_DIR = runtime;
    if (kind === 'x11' && !out.XAUTHORITY) {
        const gdm = runtime ? [path.join(runtime, 'gdm', 'Xauthority')] : [];
        const home = [path.join(probe.home, '.Xauthority')];
        // SDDM's and mutter's cookies have random names in the runtime dir.
        const named = runtime ? probe.readdir(runtime).filter(n => /^(xauth_|\.mutter-Xwaylandauth\.)/.test(n)).map(n => path.join(runtime, n)) : [];
        // xrdp and VNC write ~/.Xauthority; a local GDM session has its own.
        const order = opts.remote ? [...home, ...gdm, ...named] : [...gdm, ...named, ...home];
        const found = order.find(p => probe.exists(p));
        if (found) out.XAUTHORITY = found;
    }
    if (!out.DBUS_SESSION_BUS_ADDRESS && runtime && probe.exists(path.join(runtime, 'bus'))) {
        out.DBUS_SESSION_BUS_ADDRESS = `unix:path=${path.join(runtime, 'bus')}`;
    }
    if (!out.XDG_SESSION_TYPE) out.XDG_SESSION_TYPE = kind;
    const add: Record<string, string> = {};
    for (const [k, v] of Object.entries(out)) if (!env[k]) add[k] = v;
    return add;
}

/**
 * The graphical session to use when `env` has no display, or null when this
 * user has none. Pure but for what `probe` answers.
 */
export async function findLinuxSession(env: Env, probe: SessionProbe, native?: Record<string, string> | null): Promise<FoundSession | null> {
    if (native && (native.DISPLAY || native.WAYLAND_DISPLAY)) {
        const add: Record<string, string> = {};
        for (const [k, v] of Object.entries(native)) if (!env[k]) add[k] = v;
        return { env: add, source: 'native' };
    }
    const runtime = runtimeDir(env, probe);

    const list = await probe.run('loginctl', ['list-sessions', '--no-legend']);
    const ids = list ? parseLoginctlSessions(list, probe.uid) : [];
    const sessions: Record<string, string>[] = [];
    for (const id of ids) {
        const text = await probe.run('loginctl', ['show-session', id, '-p', 'Id', '-p', 'Type', '-p', 'Display', '-p', 'Remote', '-p', 'Active', '-p', 'Class', '-p', 'State', '-p', 'Name']);
        if (!text) continue;
        const p = parseLoginctlProps(text);
        if (!p.Id) p.Id = id;
        // Not the login screen, a background or a session on its way out.
        if (p.Class && !p.Class.startsWith('user')) continue;
        if (p.State === 'closing') continue;
        if (p.Type !== 'x11' && p.Type !== 'wayland' && !p.Display) continue;
        sessions.push(p);
    }
    // The one in front first: active before inactive, then at the computer before remote.
    const rank = (p: Record<string, string>) => (p.Active === 'yes' ? 0 : 2) + (p.Remote === 'yes' ? 1 : 0);
    sessions.sort((a, b) => rank(a) - rank(b));
    for (const p of sessions) {
        const opts = { session: p.Id, remote: p.Remote === 'yes' };
        if (p.Type === 'wayland') {
            const wl = waylandSocket(runtime, probe);
            if (wl) return { env: complete(env, probe, runtime, 'wayland', wl, opts), source: 'logind', session: p.Id };
            continue;
        }
        const display = p.Display || ownedXDisplays(probe)[0];
        if (display) return { env: complete(env, probe, runtime, 'x11', display, opts), source: 'logind', session: p.Id };
    }

    // No session logind knows of: a compositor or X server this user runs.
    const wl = waylandSocket(runtime, probe);
    if (wl) return { env: complete(env, probe, runtime, 'wayland', wl, {}), source: 'sockets' };
    const x = ownedXDisplays(probe)[0];
    if (x) return { env: complete(env, probe, runtime, 'x11', x, {}), source: 'sockets' };
    return null;
}

/**
 * The Wayland session an Xwayland DISPLAY belongs to: what to add to `env`
 * (WAYLAND_DISPLAY, and the runtime dir and session bus where missing) so
 * the screen is opened through the compositor rather than Xwayland's root,
 * which is black but for X windows. Null when this user runs no compositor.
 */
export function waylandBesideXwayland(env: Env, probe: SessionProbe = hostSessionProbe()): Record<string, string> | null {
    if (env.WAYLAND_DISPLAY) return null;
    const runtime = runtimeDir(env, probe);
    const wl = waylandSocket(runtime, probe);
    if (!wl) return null;
    return complete(env, probe, runtime, 'wayland', wl, {});
}

/** This machine, as findLinuxSession sees it. */
export function hostSessionProbe(): SessionProbe {
    const uid = process.getuid?.() ?? -1;
    return {
        uid,
        home: os.homedir(),
        run: (cmd, args) =>
            new Promise(resolve => {
                execFile(cmd, args, { timeout: 2_000, maxBuffer: 1024 * 1024 }, (err, stdout) => resolve(err ? null : String(stdout)));
            }),
        exists: p => fs.existsSync(p),
        readdir: p => {
            try {
                return fs.readdirSync(p);
            } catch {
                return [];
            }
        },
        ownerUid: p => {
            try {
                return fs.statSync(p).uid;
            } catch {
                return null;
            }
        },
        environs: () => {
            const keep = new Set<string>([...SESSION_ENV_KEYS, 'XDG_SESSION_ID']);
            const out: Record<string, string>[] = [];
            for (const pid of fs.readdirSync('/proc').filter(n => /^\d+$/.test(n))) {
                try {
                    if (fs.statSync(`/proc/${pid}`).uid !== uid) continue;
                    const e: Record<string, string> = {};
                    for (const kv of fs.readFileSync(`/proc/${pid}/environ`, 'utf8').split('\0')) {
                        const i = kv.indexOf('=');
                        if (i > 0 && keep.has(kv.slice(0, i))) e[kv.slice(0, i)] = kv.slice(i + 1);
                    }
                    if (e.DISPLAY || e.WAYLAND_DISPLAY) out.push(e);
                } catch {}
            }
            return out;
        },
    };
}

let adopted: Record<string, string> = {};

/**
 * Makes this server's environment the session's where it has no display of
 * its own, so everything the screen runs (xdotool, grim, wtype, the portal
 * helper, the Wayland pointer, compositor IPC) reaches it. Only variables it
 * lacked are added; what an earlier call added is found again each time (the
 * user may have logged out and in). Returns what it found, null when the
 * environment has its own display or there is no session.
 */
export async function adoptLinuxSession(
    native: Record<string, string> | null,
    probe: SessionProbe = hostSessionProbe(),
    env: Env = process.env
): Promise<FoundSession | null> {
    // The environment as the server was started, without what was added before.
    const base: Env = { ...env };
    for (const [k, v] of Object.entries(adopted)) if (base[k] === v) delete base[k];
    if (base.WAYLAND_DISPLAY || base.DISPLAY) {
        adopted = {};
        return null;
    }
    const found = await findLinuxSession(base, probe, native).catch(() => null);
    const next = found?.env ?? {};
    for (const [k, v] of Object.entries(adopted)) if (env[k] === v && !(k in next)) delete env[k];
    for (const [k, v] of Object.entries(next)) env[k] = v;
    const changed = JSON.stringify(next) !== JSON.stringify(adopted);
    adopted = { ...next };
    if (found && changed) {
        const shown = ['DISPLAY', 'WAYLAND_DISPLAY', 'XAUTHORITY'].filter(k => next[k]).map(k => `${k}=${next[k]}`);
        console.log(`[screen] no display in the server's environment; using the session from ${found.source}${found.session ? ` (${found.session})` : ''}: ${shown.join(' ')}`);
    }
    return found;
}

/** What the phone is told when this user has no graphical session at all. */
export function noSessionMessage(user = safeUser()): string {
    return `No graphical session for ${user ? `the user ${user}` : 'this user'}. Log in to the desktop on this computer (a virtual desktop such as xrdp or VNC works too) and open the Alma app there`;
}

function safeUser(): string {
    try {
        return os.userInfo().username;
    } catch {
        return '';
    }
}
