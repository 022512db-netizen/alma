import jpegJs from 'jpeg-js';
import { describe, expect, it, vi } from 'vitest';

vi.mock('./headless/electron-shim', async () => ({ app: {}, desktopCapturer: {}, nativeImage: (await import('./headless/native-image')).nativeImage, powerMonitor: {}, screen: {} }));

/** A w×h JPEG of one grey level. */
const jpeg = (width: number, height: number, level: number) => Buffer.from(jpegJs.encode({ data: Buffer.alloc(width * height * 4, level), width, height }, 90).data);

const { LINUX_LOCKED_MESSAGE, LOCK_WAKE_MS, cachedCheck, compositorSessionLocked, detectLinuxDesktop, hyprMonitorsLocked, isBlackFrame, jpegSize, linuxSessionLocked, matchOutputs, parseHyprActiveWindow, parseHyprMonitors, parseNiriFocusedWindow, parseNiriOutputs, parseSwayFocused, parseSwayOutputs, waylandGrimArgs, wlrootsCompositor, withLockCheck, wtypeKey, xdotoolKey } =
    await import('./screen-linux');

describe('the lock screen (KDE, GNOME)', () => {
    it("takes logind's LockedHint, and the lock events where logind can't say", async () => {
        const noComp = async () => false;
        expect(await linuxSessionLocked(async () => 'yes\n', () => false, noComp)).toBe(true);
        expect(await linuxSessionLocked(async () => 'no\n', () => true, noComp)).toBe(false);
        expect(await linuxSessionLocked(() => Promise.reject(new Error('no logind')), () => true, noComp)).toBe(true);
        expect(await linuxSessionLocked(async () => '', () => false, noComp)).toBe(false);
        expect(await linuxSessionLocked(async () => 'no\n', () => false, async () => true)).toBe(true);
    });

    it('detects Hyprland solitaryBlockedBy LOCK and Omarchy quickshell lock when LockedHint is no (Discord: Alex)', async () => {
        expect(hyprMonitorsLocked('[{"name":"eDP-1","solitaryBlockedBy":"LOCK"}]')).toBe(true);
        expect(hyprMonitorsLocked('[{"name":"eDP-1","solitaryBlockedBy":["CANDIDATE","LOCK"]}]')).toBe(true);
        expect(hyprMonitorsLocked('[{"name":"eDP-1","disabled":true,"solitaryBlockedBy":"LOCK"}]')).toBe(false);
        expect(hyprMonitorsLocked('[{"name":"eDP-1","solitaryBlockedBy":"OVERLAY"}]')).toBe(false);
        expect(
            await compositorSessionLocked(
                { HYPRLAND_INSTANCE_SIGNATURE: 'sig' },
                async (t, a) => (t === 'hyprctl' && a.join(' ') === '-j monitors' ? '[{"name":"eDP-1","solitaryBlockedBy":"LOCK"}]' : null),
                () => false
            )
        ).toBe(true);
        expect(
            await compositorSessionLocked(
                { OMARCHY_PATH: '/usr/share/omarchy' },
                async t => (t === 'omarchy-shell' ? 'true\n' : null),
                () => false
            )
        ).toBe(true);
        expect(
            await compositorSessionLocked(
                { OMARCHY_PATH: '/usr/share/omarchy' },
                async t => (t === 'omarchy-shell' ? 'false\n' : ''),
                () => false
            )
        ).toBe(false);
        expect(
            await compositorSessionLocked(
                { OMARCHY_PATH: '/usr/share/omarchy' },
                async t => (t === 'omarchy-hyprland-session-locked' ? '' : null),
                () => false
            )
        ).toBe(true);
    });

    it('asks at most once a second', async () => {
        let t = 0;
        const check = vi.fn(async () => true);
        const cached = cachedCheck(check, 1_000, () => t);
        await cached();
        t = 500;
        await cached();
        expect(check).toHaveBeenCalledTimes(1);
        t = 1_000;
        await cached();
        expect(check).toHaveBeenCalledTimes(2);
    });

    it('a locked session fails its shots with code locked when no new picture comes, and the picture is back once unlocked', async () => {
        let locked = false;
        const desktop = { data: 'x', width: 1, height: 1 };
        const portal = { shot: vi.fn(async () => desktop), input: vi.fn(), close: vi.fn(), wake: vi.fn() };
        const s = withLockCheck(portal, async () => locked);
        expect(await s.shot({ maxWidth: 100, quality: 0.5 })).toBe(desktop);
        locked = true;
        // Only the desktop from before the lock: never shown behind it.
        await expect(s.shot({ maxWidth: 100, quality: 0.5 })).rejects.toMatchObject({ code: 'locked', message: LINUX_LOCKED_MESSAGE });
        expect(portal.wake).toHaveBeenCalledTimes(1);
        locked = false;
        expect(await s.shot({ maxWidth: 100, quality: 0.5 })).toBe(desktop);
        expect(s.input).toBe(portal.input);
    });

    it('wakes a locked display and shows its lock screen when the screencast carries it, but not a black one (Discord: tangcuyu)', async () => {
        let t = 0;
        const lockScreen = { data: jpeg(64, 36, 90).toString('base64'), width: 64, height: 36 };
        const dark = { data: jpeg(64, 36, 0).toString('base64'), width: 64, height: 36 };
        let next = dark;
        const portal = { shot: vi.fn(async () => next), input: vi.fn(), close: vi.fn(), wake: vi.fn() };
        const s = withLockCheck(portal, async () => true, () => t);
        await expect(s.shot({ maxWidth: 100, quality: 0.5 })).rejects.toMatchObject({ code: 'locked' });
        expect(portal.wake).toHaveBeenCalledTimes(1);
        next = lockScreen;
        t += 1_000;
        expect(await s.shot({ maxWidth: 100, quality: 0.5 })).toBe(lockScreen);
        // Nudged again only after a while, so the display stays on while watched.
        expect(portal.wake).toHaveBeenCalledTimes(1);
        t += LOCK_WAKE_MS;
        await s.shot({ maxWidth: 100, quality: 0.5 });
        expect(portal.wake).toHaveBeenCalledTimes(2);
    });

    it('tells a black picture from a dark one', () => {
        expect(isBlackFrame({ data: jpeg(32, 32, 0).toString('base64'), width: 32, height: 32 })).toBe(true);
        expect(isBlackFrame({ data: jpeg(32, 32, 60).toString('base64'), width: 32, height: 32 })).toBe(false);
        expect(isBlackFrame({ data: 'not a jpeg', width: 1, height: 1 })).toBe(false);
    });
});

describe('xdotoolKey', () => {
    it('speaks the helper combos as X keysyms', () => {
        expect(xdotoolKey('Enter')).toBe('Return');
        expect(xdotoolKey('delete')).toBe('BackSpace');
        expect(xdotoolKey('cmd+shift+left')).toBe('ctrl+shift+Left');
        expect(xdotoolKey('opt+f4')).toBe('alt+F4');
        expect(xdotoolKey('ctrl+/')).toBe('ctrl+slash');
    });

    it('turns Mac shortcuts into what they do on Linux', () => {
        expect(xdotoolKey('cmd+v')).toBe('ctrl+v');
        expect(xdotoolKey('cmd+tab')).toBe('alt+Tab');
        expect(xdotoolKey('cmd+space')).toBe('super+space');
    });

    it('refuses what it cannot name', () => {
        expect(xdotoolKey('hyper+x')).toBeNull();
        expect(xdotoolKey('cmd+é')).toBeNull();
    });
});

describe('wtypeKey', () => {
    it('holds the modifiers around the key', () => {
        expect(wtypeKey('return')).toEqual(['-k', 'Return']);
        expect(wtypeKey('cmd+shift+left')).toEqual(['-M', 'ctrl', '-M', 'shift', '-k', 'Left', '-m', 'ctrl', '-m', 'shift']);
        expect(wtypeKey('cmd+space')).toEqual(['-M', 'logo', '-k', 'space', '-m', 'logo']);
    });
});

describe('jpegSize', () => {
    it('reads the frame header past other segments', () => {
        const app0 = [0xff, 0xe0, 0x00, 0x04, 0x00, 0x00];
        const sof = [0xff, 0xc0, 0x00, 0x11, 0x08, 0x02, 0xd0, 0x05, 0x00, 0x03];
        expect(jpegSize(Buffer.from([0xff, 0xd8, ...app0, ...sof, 0, 0, 0]))).toEqual({ width: 1280, height: 720 });
        expect(jpegSize(Buffer.from([0xff, 0xd8, 0x00]))).toBeNull();
    });
});

describe('portal keysyms', async () => {
    const { charKeysym, keysym } = await import('./screen-portal');

    it('names keys by their X keysym numbers', () => {
        expect(keysym('Return')).toBe(0xff0d);
        expect(keysym('F5')).toBe(0xffc2);
        expect(keysym('a')).toBe(0x61);
        expect(keysym('ctrl')).toBe(0xffe3);
        expect(keysym('nope')).toBeNull();
    });

    it('types characters as Latin-1 or Unicode keysyms', () => {
        expect(charKeysym('A')).toBe(0x41);
        expect(charKeysym('é')).toBe(0xe9);
        expect(charKeysym('中')).toBe(0x01004e2d);
        expect(charKeysym('\n')).toBe(0xff0d);
    });
});

describe('portal raw frames', async () => {
    const { toBgra } = await import('./screen-portal');

    it('packs rows past the stride and makes every pixel opaque', () => {
        // 1x2 BGRx with 8-byte rows.
        const data = Buffer.from([1, 2, 3, 0, 9, 9, 9, 9, 4, 5, 6, 0, 9, 9, 9, 9]);
        expect([...toBgra(data, { format: 'BGRx', width: 1, height: 2, stride: 8 })!]).toEqual([1, 2, 3, 255, 4, 5, 6, 255]);
    });

    it('swaps red and blue for RGB orders', () => {
        const data = Buffer.from([10, 20, 30, 40]);
        expect([...toBgra(data, { format: 'RGBA', width: 1, height: 1, stride: 4 })!]).toEqual([30, 20, 10, 255]);
    });

    it('refuses what it cannot read', () => {
        expect(toBgra(Buffer.alloc(4), { format: 'NV12', width: 1, height: 1, stride: 4 })).toBeNull();
        expect(toBgra(Buffer.alloc(4), { format: 'BGRx', width: 2, height: 1, stride: 8 })).toBeNull();
    });
});

describe('a portal stream spanning monitors (KDE Full Workspace)', async () => {
    const { cropRaw, streamMonitors } = await import('./screen-portal');
    const left = { id: 0, label: 'DELL U2720Q', bounds: { x: 0, y: 0, width: 1920, height: 1080 }, scaleFactor: 1, primary: false };
    const right = { id: 1, label: 'LG', bounds: { x: 1920, y: 0, width: 1280, height: 1024 }, scaleFactor: 1, primary: true };

    it('offers each monitor of a workspace stream with no position, as its part of the picture', () => {
        const ms = streamMonitors({ x: null, y: null, width: 3200, height: 1080 }, [left, right]);
        expect(ms.map(m => [m.id, m.name, m.primary])).toEqual([
            [0, 'DELL U2720Q', false],
            [1, 'LG', true],
        ]);
        expect(ms[0].crop).toEqual({ x: 0, y: 0, width: 0.6, height: 1 });
        expect(ms[1].crop.x).toBeCloseTo(0.6);
        expect(ms[1].crop.width).toBeCloseTo(0.4);
        expect(ms[1].crop.height).toBeCloseTo(1024 / 1080);
    });

    it('offers nothing for a stream of one monitor', () => {
        expect(streamMonitors({ x: 1920, y: 0, width: 1280, height: 1024 }, [left, right])).toEqual([]);
        // No position and one monitor's size: not the workspace.
        expect(streamMonitors({ x: null, y: null, width: 1920, height: 1080 }, [left, right])).toEqual([]);
        expect(streamMonitors({ x: null, y: null, width: 3200, height: 1080 }, [left])).toEqual([]);
    });

    it('takes a layout that does not start at 0,0', () => {
        const a = { ...left, bounds: { x: -1920, y: 0, width: 1920, height: 1080 } };
        const b = { ...right, bounds: { x: 0, y: 0, width: 1920, height: 1080 } };
        const ms = streamMonitors({ width: 3840, height: 1080 }, [a, b]);
        expect(ms.map(m => m.crop.x)).toEqual([0, 0.5]);
    });

    it('cuts one monitor out of a raw frame', () => {
        // 4x1 BGRx, stride 20: cut the right half.
        const data = Buffer.from([1, 1, 1, 0, 2, 2, 2, 0, 3, 3, 3, 0, 4, 4, 4, 0, 9, 9, 9, 9]);
        const c = cropRaw(data, { format: 'BGRx', width: 4, height: 1, stride: 20 }, { x: 0.5, y: 0, width: 0.5, height: 1 })!;
        expect(c.frame).toEqual({ format: 'BGRx', width: 2, height: 1, stride: 8 });
        expect([...c.data]).toEqual([3, 3, 3, 0, 4, 4, 4, 0]);
        expect(cropRaw(Buffer.alloc(4), { format: 'BGRx', width: 2, height: 1, stride: 8 }, { x: 0, y: 0, width: 1, height: 1 })).toBeNull();
    });
});

describe('portal helper output', () => {
    it('splits lines and frame bytes however the chunks fall', async () => {
        const { helperReader } = await import('./screen-portal');
        const pixels = Buffer.from([1, 2, 3, 10, 5, 6, 7, 8]);
        const stream = Buffer.concat([Buffer.from('{"type":"status","state":"ready"}\n{"type":"frame","size":8}\n'), pixels, Buffer.from('{"type":"same"}\n')]);
        for (const step of [1, 3, 7, stream.length]) {
            const got: Array<[unknown, number[] | undefined]> = [];
            const read = helperReader((msg, data) => got.push([msg.type, data && [...data]]));
            for (let i = 0; i < stream.length; i += step) read(stream.subarray(i, i + step));
            expect(got).toEqual([
                ['status', undefined],
                ['frame', [...pixels]],
                ['same', undefined],
            ]);
        }
    });
});

describe('portal helper warnings', async () => {
    const { lastWarning } = await import('./screen-portal');

    it('keeps the message of the newest GStreamer warning', () => {
        const log = [
            '0:00:00.1 4242 0x55d0 WARN basesrc gstbasesrc.c:3132:gst_base_src_loop:<src> pausing',
            '0:00:01.2 4242 0x55d0 WARN pipewiresrc gstpipewiresrc.c:681:on_state_changed:<pipewiresrc0> error: no more input formats',
            '',
        ].join('\n');
        expect(lastWarning(log)).toBe('error: no more input formats');
    });

    it('passes other complaints through', () => {
        expect(lastWarning('Traceback\nValueError: bad fd\n')).toBe('ValueError: bad fd');
        expect(lastWarning('')).toBe('');
    });
});

// Trimmed from `hyprctl -j monitors` on the Omarchy test VM with a headless
// second output at -1280x-300, scale 1.5, holding focus.
const HYPR = JSON.stringify([
    { id: 0, name: 'Virtual-1', description: '', width: 1600, height: 900, x: 0, y: 0, scale: 1, transform: 0, focused: false, disabled: false },
    { id: 1, name: 'HEADLESS-1', description: '', width: 1920, height: 1080, x: -1280, y: -300, scale: 1.5, transform: 0, focused: true, disabled: false },
]);

describe('parseHyprMonitors', () => {
    it('gives the logical layout, real scale, and which monitor has focus', () => {
        expect(parseHyprMonitors(HYPR)).toEqual([
            { name: 'Virtual-1', description: undefined, x: 0, y: 0, width: 1600, height: 900, scale: 1, focused: false },
            { name: 'HEADLESS-1', description: undefined, x: -1280, y: -300, width: 1280, height: 720, scale: 1.5, focused: true },
        ]);
    });

    it('turns a rotated monitor and skips disabled ones', () => {
        const json = JSON.stringify([
            { name: 'DP-2', description: 'Dell U2720Q', width: 3840, height: 2160, x: 1600, y: 0, scale: 2, transform: 1, focused: false },
            { name: 'DP-3', width: 1920, height: 1080, x: 0, y: 0, scale: 1, transform: 0, disabled: true },
        ]);
        expect(parseHyprMonitors(json)).toEqual([{ name: 'DP-2', description: 'Dell U2720Q', x: 1600, y: 0, width: 1080, height: 1920, scale: 2, focused: false }]);
    });
});

describe('waylandGrimArgs (Omarchy / Hyprland HiDPI sharpness)', () => {
    it('omits -s for native integer-scale -o capture to avoid pixman resampling', () => {
        const res = waylandGrimArgs({
            bounds: { x: 0, y: 0, width: 1920, height: 1080 },
            nativeScale: 2,
            maxWidth: 3840,
            quality: 0.95,
            outputName: 'DP-1',
        });
        expect(res.scale).toBe(2);
        expect(res.args).toEqual(['-t', 'jpeg', '-q', '95', '-o', 'DP-1', '-']);
    });

    it('uses exact fractional compositor scale (e.g. 1.6 on 4K Omarchy) instead of GTK3 integer 1', () => {
        const res = waylandGrimArgs({
            bounds: { x: 1920, y: 0, width: 2400, height: 1350 },
            nativeScale: 1.6,
            maxWidth: 3840,
            quality: 0.95,
            outputName: 'DP-2',
        });
        expect(res.scale).toBe(1.6);
        expect(res.args).toEqual(['-t', 'jpeg', '-q', '95', '-s', '1.6000', '-o', 'DP-2', '-']);
    });

    it('downscales cleanly when maxWidth is smaller than physical pixels', () => {
        const res = waylandGrimArgs({
            bounds: { x: 0, y: 0, width: 2400, height: 1350 },
            nativeScale: 1.6,
            maxWidth: 1920,
            quality: 0.88,
            outputName: 'DP-2',
        });
        expect(res.scale).toBeCloseTo(0.8, 3);
        expect(res.args).toEqual(['-t', 'jpeg', '-q', '88', '-s', '0.800', '-o', 'DP-2', '-']);
    });

    it('falls back to -g region when outputName is absent', () => {
        const res = waylandGrimArgs({
            bounds: { x: 10, y: 20, width: 1280, height: 720 },
            nativeScale: 1.5,
            maxWidth: 1920,
            quality: 0.9,
        });
        expect(res.scale).toBe(1.5);
        expect(res.args).toEqual(['-t', 'jpeg', '-q', '90', '-s', '1.500', '-g', '10,20 1280x720', '-']);
    });
});

describe('parseSwayOutputs', () => {
    it('reads the logical rect and focus', () => {
        const json = JSON.stringify([
            { name: 'eDP-1', make: 'BOE', model: '0x0BCA', active: true, focused: false, rect: { x: 0, y: 0, width: 1280, height: 800 } },
            { name: 'HDMI-A-1', make: 'Unknown', model: 'Unknown', active: true, focused: true, rect: { x: 1280, y: 0, width: 1920, height: 1080 } },
            { name: 'DP-1', active: false, rect: { x: 0, y: 0, width: 0, height: 0 } },
        ]);
        expect(parseSwayOutputs(json).map(o => [o.name, o.description, o.x, o.width, o.focused])).toEqual([
            ['eDP-1', 'BOE 0x0BCA', 0, 1280, false],
            ['HDMI-A-1', undefined, 1280, 1920, true],
        ]);
    });
});

describe('matchOutputs', () => {
    // What Electron 38 reported on the same VM.
    const displays = [
        { id: 70, bounds: { x: 0, y: 0, width: 1600, height: 900 } },
        { id: 71, bounds: { x: -1280, y: -300, width: 1280, height: 720 } },
    ];

    it('pairs displays with outputs by position', () => {
        const m = matchOutputs(displays, parseHyprMonitors(HYPR));
        expect(m.get(70)?.name).toBe('Virtual-1');
        expect(m.get(71)?.name).toBe('HEADLESS-1');
    });

    it('falls back to layout order when positions disagree', () => {
        const elsewhere = [
            { id: 1, bounds: { x: 3000, y: 500, width: 1600, height: 900 } },
            { id: 2, bounds: { x: 10, y: 500, width: 1280, height: 720 } },
        ];
        const m = matchOutputs(elsewhere, parseHyprMonitors(HYPR));
        expect(m.get(2)?.name).toBe('HEADLESS-1');
        expect(m.get(1)?.name).toBe('Virtual-1');
    });
});

describe('display power', async () => {
    const { asleepOutputs, createDisplayWaker, DisplayAsleepError } = await import('./screen-linux');
    // The Discord report: two monitors side by side, both asleep.
    const twoAsleep = JSON.stringify([
        { name: 'DP-1', width: 1920, height: 1080, x: 0, y: 0, scale: 1, transform: 0, dpmsStatus: false },
        { name: 'DP-2', width: 3840, height: 2160, x: 1920, y: 0, scale: 1.6, transform: 0, dpmsStatus: false },
    ]);
    const right = { x: 1920, y: 0, width: 2400, height: 1350 };

    it('reads DPMS from Hyprland and Sway', () => {
        expect(parseHyprMonitors(twoAsleep).map(o => o.dpms)).toEqual([false, false]);
        const sway = JSON.stringify([
            { name: 'a', active: true, power: false, rect: { x: 0, y: 0, width: 10, height: 10 } },
            { name: 'b', active: true, dpms: true, rect: { x: 10, y: 0, width: 10, height: 10 } },
            { name: 'c', active: true, rect: { x: 20, y: 0, width: 10, height: 10 } },
        ]);
        expect(parseSwayOutputs(sway).map(o => o.dpms)).toEqual([false, true, undefined]);
    });

    it('names only the asleep outputs the region covers', () => {
        expect(asleepOutputs(parseHyprMonitors(twoAsleep), right).map(o => o.name)).toEqual(['DP-2']);
        expect(asleepOutputs(parseHyprMonitors(twoAsleep), { x: 0, y: 0, width: 4320, height: 1350 }).map(o => o.name)).toEqual(['DP-1', 'DP-2']);
    });

    const fake = (wakes: boolean) => {
        let on = false;
        let t = 0;
        const woke: string[][] = [];
        const deps = {
            outputs: async () => parseHyprMonitors(on ? twoAsleep.replaceAll('false', 'true') : twoAsleep),
            wake: async (names: string[]) => {
                woke.push(names);
                if (wakes) on = true;
            },
            wait: async (ms: number) => {
                t += ms;
            },
            now: () => t,
        };
        return { deps, woke, advance: (ms: number) => (t += ms) };
    };

    it('wakes the monitor before capturing it', async () => {
        const f = fake(true);
        const ensure = createDisplayWaker(f.deps);
        await expect(ensure(right)).resolves.toBe(true);
        expect(f.woke).toEqual([['DP-2']]);
        // Awake now, and not asked again until the interval passes.
        await expect(ensure(right)).resolves.toBe(false);
        f.advance(5_000);
        await expect(ensure(right)).resolves.toBe(false);
        expect(f.woke).toHaveLength(1);
    });

    it('nudges the idle daemon once the monitor is on, so it can lock and sleep again (Discord: kano458)', async () => {
        const f = fake(true);
        const nudge = vi.fn(async () => undefined);
        await expect(createDisplayWaker({ ...f.deps, nudge })(right)).resolves.toBe(true);
        expect(nudge).toHaveBeenCalledTimes(1);
        // A failed nudge doesn't fail the capture.
        const g = fake(true);
        await expect(createDisplayWaker({ ...g.deps, nudge: async () => Promise.reject(new Error('no hyprctl')) })(right)).resolves.toBe(true);
    });

    it('reads hyprctl cursorpos', async () => {
        const { parseCursorPos } = await import('./screen-linux');
        expect(parseCursorPos('1280, 720\n')).toEqual({ x: 1280, y: 720 });
        expect(parseCursorPos('-10.5, 3')).toEqual({ x: -10.5, y: 3 });
        expect(parseCursorPos('error')).toBeNull();
    });

    it('says the display is asleep when it will not wake', async () => {
        const f = fake(false);
        const ensure = createDisplayWaker(f.deps, { tries: 3 });
        const err = await ensure(right).catch(e => e);
        expect(err).toBeInstanceOf(DisplayAsleepError);
        expect(err.name).toBe('DisplayAsleepError');
        expect(err.message).toMatch(/display is asleep \(DP-2/);
        // Throwing re-arms the check: the next frame tries again instead of hanging in grim.
        await expect(ensure(right)).rejects.toBeInstanceOf(DisplayAsleepError);
        expect(f.woke).toHaveLength(2);
    });

    it('leaves awake or unknown monitors alone', async () => {
        const deps = { outputs: async () => null, wake: vi.fn(async () => undefined), wait: async () => undefined, now: () => 0 };
        await expect(createDisplayWaker(deps)(right, true)).resolves.toBe(false);
        expect(deps.wake).not.toHaveBeenCalled();
    });
});

describe('waking Hyprland monitors', async () => {
    const { hyprDpmsOnArgs, wakeHyprOutputs } = await import('./screen-linux');
    // What hyprctl 0.56 answers when the running config is Lua (Omarchy 4).
    const luaHyprctl = () => {
        const calls: string[][] = [];
        const hyprctl = async (args: string[]) => {
            calls.push(args);
            if (args[1].startsWith('hl.dsp.dpms(')) return 'ok';
            const err = new Error(`Command failed: hyprctl ${args.join(' ')}`);
            throw Object.assign(err, {
                stdout: `error: [string "return hl.dispatch(${args.slice(1).join(' ')})"]:1: ')' expected near 'on'`,
            });
        };
        return { calls, hyprctl };
    };

    it('uses the Lua dispatcher when the config is Lua', async () => {
        const h = luaHyprctl();
        await wakeHyprOutputs(['Virtual-1'], h.hyprctl);
        expect(h.calls).toEqual([
            ['dispatch', 'dpms', 'on', 'Virtual-1'],
            ['dispatch', 'hl.dsp.dpms({ action = "on", monitor = "Virtual-1" })'],
        ]);
        // Remembers which form works: the next wake goes straight to it.
        await wakeHyprOutputs(['DP-2'], h.hyprctl);
        expect(h.calls.slice(2)).toEqual([['dispatch', 'hl.dsp.dpms({ action = "on", monitor = "DP-2" })']]);
    });

    it('still uses the classic dispatcher on a hyprlang config', async () => {
        const calls: string[][] = [];
        const hyprctl = async (args: string[]) => {
            calls.push(args);
            return args[1] === 'dpms' ? 'ok\n' : 'Invalid dispatcher';
        };
        await wakeHyprOutputs(['DP-1', 'DP-2'], hyprctl);
        expect(calls.at(-1)).toEqual(['dispatch', 'dpms', 'on', 'DP-2']);
        expect(calls.filter(c => c[1] === 'dpms')).toHaveLength(2);
    });

    it('fails when neither form powers the monitor on', async () => {
        await expect(wakeHyprOutputs(['DP-1'], async () => 'Invalid dispatcher')).rejects.toThrow(/couldn't power DP-1 on/);
    });

    it('never sends the bare Lua form, which toggles', () => {
        expect(hyprDpmsOnArgs('eDP-1')[1][1]).toMatch(/action = "on", monitor = "eDP-1"/);
    });
});

describe('workspaces (Hyprland, Sway)', async () => {
    const { parseHyprWorkspaces, hyprWorkspaceArgs, switchHyprWorkspace, parseSwayWorkspaces, swayWorkspaceArgs } = await import('./screen-linux');

    // Two monitors: DP-1 shows 2 (1 and 2 live there), HDMI-A-1 shows 4.
    const workspaces = JSON.stringify([
        { id: 2, name: '2', monitor: 'DP-1', windows: 2 },
        { id: 1, name: '1', monitor: 'DP-1', windows: 1 },
        { id: 4, name: '4', monitor: 'HDMI-A-1', windows: 1 },
        { id: -98, name: 'special:magic', monitor: 'DP-1', windows: 1 },
        { id: -1337, name: 'chat', monitor: 'DP-1', windows: 0 },
    ]);
    const monitors = JSON.stringify([
        { name: 'DP-1', activeWorkspace: { id: 2, name: '2' } },
        { name: 'HDMI-A-1', activeWorkspace: { id: 4, name: '4' } },
    ]);
    const clients = JSON.stringify([
        { class: 'Alacritty', workspace: { id: 2 }, focusHistoryID: 3, mapped: true },
        { class: 'chromium', workspace: { id: 2 }, focusHistoryID: 0, mapped: true },
        { class: 'chromium', workspace: { id: 2 }, focusHistoryID: 5, mapped: true },
        { class: 'org.gnome.Nautilus', workspace: { id: 1 }, focusHistoryID: 1, mapped: true },
        { class: 'Spotify', workspace: { id: 4 }, focusHistoryID: 2, mapped: true },
        { class: 'obsidian', workspace: { id: -98 }, focusHistoryID: 4, mapped: true },
    ]);

    it('lists the shown monitor’s workspaces by number, each with its apps, the scratchpad left out', () => {
        expect(parseHyprWorkspaces(workspaces, monitors, clients, 'DP-1')).toEqual([
            { id: '1', name: '1', active: false, apps: ['org.gnome.Nautilus'] },
            { id: '2', name: '2', active: true, apps: ['chromium', 'Alacritty'] },
            { id: 'name:chat', name: 'chat', active: false, apps: [] },
        ]);
        expect(parseHyprWorkspaces(workspaces, monitors, clients, 'HDMI-A-1')).toEqual([{ id: '4', name: '4', active: true, apps: ['Spotify'] }]);
    });

    it('switches with the classic dispatcher, or the Lua one on a Lua config (Omarchy 4)', async () => {
        expect(hyprWorkspaceArgs('3')).toEqual([
            ['dispatch', 'workspace', '3'],
            ['dispatch', 'hl.dsp.focus({ workspace = 3 })'],
        ]);
        expect(hyprWorkspaceArgs('name:chat')[1]).toEqual(['dispatch', 'hl.dsp.focus({ workspace = "name:chat" })']);

        const calls: string[][] = [];
        const lua = async (args: string[]) => {
            calls.push(args);
            if (args[1].startsWith('hl.dsp.focus(')) return 'ok';
            throw Object.assign(new Error('Command failed'), { stdout: `error: ')' expected near '3'` });
        };
        await switchHyprWorkspace('3', lua);
        expect(calls).toEqual(hyprWorkspaceArgs('3'));
        // The next switch goes straight to the form that worked.
        await switchHyprWorkspace('1', lua);
        expect(calls.slice(2)).toEqual([['dispatch', 'hl.dsp.focus({ workspace = 1 })']]);
        await expect(switchHyprWorkspace('1', async () => 'error: no such workspace')).rejects.toThrow(/workspace 1/);
    });

    it('reads Sway’s workspaces and the apps in each from the tree', () => {
        const ws = JSON.stringify([
            { num: 2, name: '2:web', visible: true, focused: true, output: 'eDP-1' },
            { num: 1, name: '1', visible: false, focused: false, output: 'eDP-1' },
            { num: 3, name: '3', visible: true, focused: false, output: 'HDMI-A-1' },
            { num: -1, name: '__i3_scratch', visible: false, output: '__i3' },
        ]);
        const tree = JSON.stringify({
            type: 'root',
            nodes: [
                {
                    type: 'output',
                    name: 'eDP-1',
                    nodes: [
                        { type: 'workspace', name: '1', nodes: [{ type: 'con', app_id: 'foot', nodes: [] }], floating_nodes: [] },
                        {
                            type: 'workspace',
                            name: '2:web',
                            nodes: [{ type: 'con', nodes: [{ type: 'con', app_id: 'firefox' }, { type: 'con', app_id: null, window_properties: { class: 'Code' } }] }],
                            floating_nodes: [{ type: 'floating_con', app_id: 'pavucontrol' }],
                        },
                    ],
                },
            ],
        });
        expect(parseSwayWorkspaces(ws, tree, 'eDP-1')).toEqual([
            { id: '1', name: '1', active: false, apps: ['foot'] },
            { id: '2:web', name: '2:web', active: true, apps: ['firefox', 'Code', 'pavucontrol'] },
        ]);
        expect(swayWorkspaceArgs('2:web')).toEqual(['workspace', '"2:web"']);
        expect(swayWorkspaceArgs('a "b"')).toEqual(['workspace', '"a \\"b\\""']);
    });
});

describe('the focused window on wlroots (activity recorder, Discord: Alex)', () => {
    it('knows Hyprland and Sway only in their Wayland session', () => {
        expect(wlrootsCompositor({ WAYLAND_DISPLAY: 'wayland-1', HYPRLAND_INSTANCE_SIGNATURE: 'x' })).toBe('hyprland');
        expect(wlrootsCompositor({ WAYLAND_DISPLAY: 'wayland-1', SWAYSOCK: '/s' })).toBe('sway');
        expect(wlrootsCompositor({ WAYLAND_DISPLAY: 'wayland-0' })).toBeNull();
        expect(wlrootsCompositor({ HYPRLAND_INSTANCE_SIGNATURE: 'x' })).toBeNull();
    });

    it('supports explicit super modifier and detects Omarchy/Linux desktops', () => {
        expect(xdotoolKey('super+space')).toBe('super+space');
        expect(xdotoolKey('super+return')).toBe('super+Return');
        expect(xdotoolKey('super+w')).toBe('super+w');
        expect(xdotoolKey('super+tab')).toBe('super+Tab');
        expect(xdotoolKey('ctrl+shift+c')).toBe('ctrl+shift+c');
        expect(xdotoolKey('ctrl+alt+left')).toBe('ctrl+alt+Left');
        expect(wtypeKey('super+return')).toEqual(['-M', 'logo', '-k', 'Return', '-m', 'logo']);
        expect(wtypeKey('super+w')).toEqual(['-M', 'logo', '-k', 'w', '-m', 'logo']);

        const noDir = () => false;
        expect(detectLinuxDesktop({ OMARCHY_PATH: '/home/a/.local/share/omarchy', HYPRLAND_INSTANCE_SIGNATURE: 'x' }, noDir)).toBe('omarchy');
        expect(detectLinuxDesktop({ HOME: '/home/a', HYPRLAND_INSTANCE_SIGNATURE: 'x' }, p => p === '/home/a/.local/share/omarchy')).toBe('omarchy');
        expect(detectLinuxDesktop({ HYPRLAND_INSTANCE_SIGNATURE: 'x' }, noDir)).toBe('hyprland');
        expect(detectLinuxDesktop({ SWAYSOCK: '/s' }, noDir)).toBe('sway');
        expect(detectLinuxDesktop({ XDG_CURRENT_DESKTOP: 'ubuntu:GNOME' }, noDir)).toBe('gnome');
        expect(detectLinuxDesktop({ XDG_CURRENT_DESKTOP: 'KDE' }, noDir)).toBe('kde');
        expect(detectLinuxDesktop({}, noDir)).toBeNull();
    });

    it('takes any compositor that offers wlr-screencopy, by asking it, not by its name (Discord: lantian_x)', () => {
        const wl = { WAYLAND_DISPLAY: 'wayland-1' };
        expect(wlrootsCompositor({ ...wl, NIRI_SOCKET: '/n' }, true)).toBe('niri');
        expect(wlrootsCompositor(wl, true)).toBe('wlroots');
        // GNOME/KDE: no screencopy, the portal asks.
        expect(wlrootsCompositor({ ...wl, NIRI_SOCKET: '/n' }, false)).toBeNull();
        expect(wlrootsCompositor(wl, null)).toBeNull();
        expect(wlrootsCompositor({}, true)).toBeNull();
    });

    it('reads niri msg --json focused-window and outputs', () => {
        expect(parseNiriFocusedWindow(JSON.stringify({ id: 3, title: 'nvim', app_id: 'kitty', pid: 9, workspace_id: 1, is_focused: true }))).toEqual({
            appName: 'kitty',
            title: 'nvim',
        });
        expect(parseNiriFocusedWindow('null')).toBeNull();
        const outputs = JSON.stringify({
            'eDP-1': { name: 'eDP-1', make: 'BOE', model: '0x0BCA', current_mode: 0, logical: { x: 0, y: 0, width: 1600, height: 1000, scale: 1.6, transform: 'Normal' } },
            'HDMI-A-1': { name: 'HDMI-A-1', make: 'Dell', model: 'U2723QE', current_mode: 1, logical: { x: 1600, y: 0, width: 2560, height: 1440, scale: 1.5, transform: 'Normal' } },
            'DP-2': { name: 'DP-2', make: 'Unknown', model: 'Unknown', current_mode: null, logical: null },
        });
        expect(parseNiriOutputs(outputs, 'HDMI-A-1')).toEqual([
            { name: 'eDP-1', description: 'BOE 0x0BCA', x: 0, y: 0, width: 1600, height: 1000, scale: 1.6, focused: false },
            { name: 'HDMI-A-1', description: 'Dell U2723QE', x: 1600, y: 0, width: 2560, height: 1440, scale: 1.5, focused: true },
        ]);
    });

    it('reads hyprctl -j activewindow', () => {
        const json = JSON.stringify({ address: '0x5', class: 'firefox', initialClass: 'firefox', title: 'Alma — Mozilla Firefox', pid: 42 });
        expect(parseHyprActiveWindow(json)).toEqual({ appName: 'firefox', title: 'Alma — Mozilla Firefox' });
        expect(parseHyprActiveWindow('{}')).toBeNull();
        expect(parseHyprActiveWindow(JSON.stringify({ class: '', initialClass: 'kitty', title: 'nvim' }))).toEqual({ appName: 'kitty', title: 'nvim' });
    });

    it('finds the focused window in the sway tree, tiled or floating', () => {
        const tree = (focused: object) =>
            JSON.stringify({
                type: 'root',
                focused: false,
                nodes: [
                    {
                        type: 'output',
                        nodes: [
                            {
                                type: 'workspace',
                                focused: false,
                                nodes: [{ type: 'con', focused: false, app_id: 'foot', name: 'zsh' }],
                                floating_nodes: [focused],
                            },
                        ],
                    },
                ],
            });
        expect(parseSwayFocused(tree({ type: 'floating_con', focused: true, app_id: 'org.gnome.Nautilus', name: 'Home' }))).toEqual({
            appName: 'org.gnome.Nautilus',
            title: 'Home',
        });
        // XWayland windows have no app_id, only their X class.
        expect(parseSwayFocused(tree({ focused: true, app_id: null, window_properties: { class: 'Steam' }, name: 'Steam' }))).toEqual({
            appName: 'Steam',
            title: 'Steam',
        });
        // An empty workspace has focus: no window.
        expect(parseSwayFocused(JSON.stringify({ focused: false, nodes: [{ type: 'workspace', focused: true, name: '2', nodes: [] }] }))).toBeNull();
    });
});
