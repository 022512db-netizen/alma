import { describe, expect, it, vi } from 'vitest';
import { adoptLinuxSession, findLinuxSession, noSessionMessage, parseLoginctlSessions, sessionEnvFrom, type SessionProbe } from './screen-linux-session';

/** A fake machine: loginctl's answers, the files that exist (path -> owner uid), and this user's process environments. */
function machine(m: {
    sessions?: string;
    show?: Record<string, string>;
    files?: Record<string, number>;
    environs?: Record<string, string>[];
    uid?: number;
    noLoginctl?: boolean;
}): SessionProbe & { calls: string[][] } {
    const files = m.files ?? {};
    const calls: string[][] = [];
    return {
        calls,
        uid: m.uid ?? 1000,
        home: '/home/alice',
        run: async (cmd, args) => {
            calls.push([cmd, ...args]);
            if (cmd !== 'loginctl' || m.noLoginctl) return null;
            if (args[0] === 'list-sessions') return m.sessions ?? '';
            if (args[0] === 'show-session') return m.show?.[args[1]] ?? null;
            return null;
        },
        exists: p => p in files || Object.keys(files).some(f => f.startsWith(p + '/')),
        readdir: p => [...new Set(Object.keys(files).filter(f => f.startsWith(p + '/')).map(f => f.slice(p.length + 1).split('/')[0]))],
        ownerUid: p => files[p] ?? null,
        environs: () => m.environs ?? [],
    };
}

const show = (p: Record<string, string>) => Object.entries(p).map(([k, v]) => `${k}=${v}`).join('\n') + '\n';

// Ubuntu 24.04 (systemd 255): SESSION UID USER SEAT TTY STATE IDLE SINCE.
const GDM_SESSIONS = '     2 1000 alice seat0 tty2 active no -\n    c1  120 gdm   seat0 tty1 active no -\n';

describe('finding the graphical session for a server started outside it', () => {
    it('GNOME on Xorg under GDM: the Display logind names and the cookie its shell uses', async () => {
        const probe = machine({
            sessions: GDM_SESSIONS,
            show: {
                '2': show({ Id: '2', Name: 'alice', Type: 'x11', Display: ':0', Remote: 'no', Active: 'yes', Class: 'user', State: 'active' }),
                c1: show({ Id: 'c1', Name: 'gdm', Type: 'wayland', Display: '', Remote: 'no', Active: 'no', Class: 'greeter', State: 'online' }),
            },
            files: { '/run/user/1000/bus': 1000, '/run/user/1000/gdm/Xauthority': 1000, '/tmp/.X11-unix/X0': 1000, '/tmp/.X11-unix/X1024': 120 },
            environs: [
                { DISPLAY: ':0', XAUTHORITY: '/run/user/1000/gdm/Xauthority', XDG_CURRENT_DESKTOP: 'ubuntu:GNOME', XDG_SESSION_ID: '2', XDG_SESSION_TYPE: 'x11' },
            ],
        });
        const found = await findLinuxSession({ HOME: '/home/alice', PATH: '/usr/bin' }, probe);
        expect(found).toEqual({
            source: 'logind',
            session: '2',
            env: {
                DISPLAY: ':0',
                XAUTHORITY: '/run/user/1000/gdm/Xauthority',
                XDG_CURRENT_DESKTOP: 'ubuntu:GNOME',
                XDG_SESSION_TYPE: 'x11',
                XDG_RUNTIME_DIR: '/run/user/1000',
                DBUS_SESSION_BUS_ADDRESS: 'unix:path=/run/user/1000/bus',
            },
        });
        // Only this user's sessions are looked at, not the greeter's.
        expect(probe.calls.filter(c => c[1] === 'show-session').map(c => c[2])).toEqual(['2']);
    });

    it("GNOME on Xorg with no process to copy from: GDM's Xauthority", async () => {
        const probe = machine({
            sessions: GDM_SESSIONS,
            show: { '2': show({ Type: 'x11', Display: ':1', Remote: 'no', Active: 'yes', Class: 'user', State: 'active' }) },
            files: { '/run/user/1000/bus': 1000, '/run/user/1000/gdm/Xauthority': 1000, '/home/alice/.Xauthority': 1000 },
        });
        const found = await findLinuxSession({ XDG_RUNTIME_DIR: '/run/user/1000', DBUS_SESSION_BUS_ADDRESS: 'unix:path=/run/user/1000/bus' }, probe);
        // What the server already has (a systemd user service's runtime dir and bus) is left as it is.
        expect(found?.env).toEqual({ DISPLAY: ':1', XAUTHORITY: '/run/user/1000/gdm/Xauthority', XDG_SESSION_TYPE: 'x11' });
    });

    it('GNOME on Wayland: the compositor socket and the user bus for the portal', async () => {
        const probe = machine({
            sessions: GDM_SESSIONS,
            show: { '2': show({ Type: 'wayland', Display: '', Remote: 'no', Active: 'yes', Class: 'user', State: 'active' }) },
            files: { '/run/user/1000/bus': 1000, '/run/user/1000/wayland-0': 1000, '/run/user/1000/wayland-0.lock': 1000, '/tmp/.X11-unix/X0': 1000 },
            environs: [{ WAYLAND_DISPLAY: 'wayland-0', DISPLAY: ':0', XDG_CURRENT_DESKTOP: 'ubuntu:GNOME', XAUTHORITY: '/run/user/1000/.mutter-Xwaylandauth.ABC123' }],
        });
        expect(await findLinuxSession({}, probe)).toEqual({
            source: 'logind',
            session: '2',
            env: {
                WAYLAND_DISPLAY: 'wayland-0',
                DISPLAY: ':0',
                XAUTHORITY: '/run/user/1000/.mutter-Xwaylandauth.ABC123',
                XDG_CURRENT_DESKTOP: 'ubuntu:GNOME',
                XDG_RUNTIME_DIR: '/run/user/1000',
                DBUS_SESSION_BUS_ADDRESS: 'unix:path=/run/user/1000/bus',
                XDG_SESSION_TYPE: 'wayland',
            },
        });
    });

    it('xrdp: a remote X session on :10 with the cookie in ~/.Xauthority', async () => {
        const probe = machine({
            sessions: '  5 1000 alice - pts/0 active no -\n 12 1000 alice - - active no -\n',
            show: {
                '5': show({ Type: 'tty', Display: '', Remote: 'yes', Active: 'yes', Class: 'user', State: 'active' }),
                '12': show({ Type: 'x11', Display: ':10', Remote: 'yes', Active: 'yes', Class: 'user', State: 'active' }),
            },
            files: { '/run/user/1000/bus': 1000, '/run/user/1000/gdm/Xauthority': 1000, '/home/alice/.Xauthority': 1000, '/tmp/.X11-unix/X10': 1000 },
        });
        const found = await findLinuxSession({}, probe);
        expect(found?.session).toBe('12');
        expect(found?.env.DISPLAY).toBe(':10');
        expect(found?.env.XAUTHORITY).toBe('/home/alice/.Xauthority');
    });

    it('the session in front wins: active before inactive, local before remote', async () => {
        const probe = machine({
            sessions: '3 1000 alice seat0 tty2\n9 1000 alice - -\n4 1000 alice seat0 tty3\n',
            show: {
                '3': show({ Type: 'x11', Display: ':1', Remote: 'no', Active: 'no', Class: 'user', State: 'online' }),
                '9': show({ Type: 'x11', Display: ':10', Remote: 'yes', Active: 'yes', Class: 'user', State: 'active' }),
                '4': show({ Type: 'x11', Display: ':2', Remote: 'no', Active: 'yes', Class: 'user', State: 'active' }),
            },
        });
        expect((await findLinuxSession({}, probe))?.env.DISPLAY).toBe(':2');
    });

    it('startx from a tty: no graphical session in logind, an X socket of our own', async () => {
        const probe = machine({
            sessions: '1 1000 alice seat0 tty1\n',
            show: { '1': show({ Type: 'tty', Display: '', Remote: 'no', Active: 'yes', Class: 'user', State: 'active' }) },
            files: { '/tmp/.X11-unix/X0': 0, '/tmp/.X11-unix/X1': 1000, '/home/alice/.Xauthority': 1000 },
        });
        expect(await findLinuxSession({}, probe)).toEqual({
            source: 'sockets',
            env: { DISPLAY: ':1', XAUTHORITY: '/home/alice/.Xauthority', XDG_SESSION_TYPE: 'x11' },
        });
    });

    it('none: an ssh login only, no compositor, no X server of ours', async () => {
        const probe = machine({
            sessions: '7 1000 alice - pts/0 active no -\n',
            show: { '7': show({ Type: 'tty', Display: '', Remote: 'yes', Active: 'yes', Class: 'user', State: 'active' }) },
            files: { '/run/user/1000/bus': 1000, '/tmp/.X11-unix/X0': 120 },
        });
        expect(await findLinuxSession({}, probe)).toBeNull();
        expect(await findLinuxSession({}, machine({ noLoginctl: true }))).toBeNull();
    });

    it("prefers what the native app reports: it runs in the session", async () => {
        const probe = machine({ sessions: GDM_SESSIONS });
        const native = sessionEnvFrom({ DISPLAY: ':1', XAUTHORITY: '/run/user/1000/gdm/Xauthority', XDG_RUNTIME_DIR: '/run/user/1000', HOME: '/root', PATH: 'x' });
        expect(native).toEqual({ DISPLAY: ':1', XAUTHORITY: '/run/user/1000/gdm/Xauthority', XDG_RUNTIME_DIR: '/run/user/1000' });
        expect(await findLinuxSession({ XDG_RUNTIME_DIR: '/run/user/1000' }, probe, native)).toEqual({
            source: 'native',
            env: { DISPLAY: ':1', XAUTHORITY: '/run/user/1000/gdm/Xauthority' },
        });
        expect(probe.calls).toEqual([]);
        expect(sessionEnvFrom({ XAUTHORITY: '/x' })).toBeNull();
        expect(sessionEnvFrom('DISPLAY=:0')).toBeNull();
    });

    it('lists only this user’s sessions', () => {
        expect(parseLoginctlSessions(GDM_SESSIONS, 1000)).toEqual(['2']);
        expect(parseLoginctlSessions('', 1000)).toEqual([]);
    });
});

describe('adopting the session into the environment', () => {
    const xorg = (display: string) =>
        machine({
            sessions: '2 1000 alice seat0 tty2\n',
            show: { '2': show({ Type: 'x11', Display: display, Remote: 'no', Active: 'yes', Class: 'user', State: 'active' }) },
            files: { '/run/user/1000/gdm/Xauthority': 1000 },
        });

    it('adds only what is missing, finds it again after a new login, and drops it when the session is gone', async () => {
        const log = vi.spyOn(console, 'log').mockImplementation(() => undefined);
        const env: Record<string, string | undefined> = { XDG_RUNTIME_DIR: '/run/user/1000', PATH: '/usr/bin' };
        await adoptLinuxSession(null, xorg(':0'), env);
        expect(env).toEqual({ XDG_RUNTIME_DIR: '/run/user/1000', PATH: '/usr/bin', DISPLAY: ':0', XAUTHORITY: '/run/user/1000/gdm/Xauthority', XDG_SESSION_TYPE: 'x11' });
        await adoptLinuxSession(null, xorg(':1'), env);
        expect(env.DISPLAY).toBe(':1');
        await adoptLinuxSession(null, machine({ sessions: '' }), env);
        expect(env).toEqual({ XDG_RUNTIME_DIR: '/run/user/1000', PATH: '/usr/bin' });
        log.mockRestore();
    });

    it("leaves a server that has its own display alone", async () => {
        const env: Record<string, string | undefined> = { DISPLAY: ':5' };
        const probe = xorg(':0');
        expect(await adoptLinuxSession(null, probe, env)).toBeNull();
        expect(env).toEqual({ DISPLAY: ':5' });
        expect(probe.calls).toEqual([]);
    });

    it('says what to do when there is no session', () => {
        expect(noSessionMessage('alice')).toBe(
            'No graphical session for the user alice. Log in to the desktop on this computer (a virtual desktop such as xrdp or VNC works too) and open the Alma app there'
        );
    });
});
