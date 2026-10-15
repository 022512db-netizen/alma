import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import { afterEach, describe, expect, it } from 'vitest';
import { desktopEntryLaunches, rewriteDesktopIcon, syncLinuxDesktopIcon } from './linuxDesktopIcon';

const ENTRY = [
    '[Desktop Entry]',
    'Name=Alma',
    'Exec=/home/u/Apps/Alma.AppImage %U',
    'Icon=/home/u/.local/share/icons/alma.png',
    'Type=Application',
    '',
    '[Desktop Action New]',
    'Icon=other',
    '',
].join('\n');

describe('desktopEntryLaunches', () => {
    it('matches the AppImage path in Exec, plain or quoted', () => {
        expect(desktopEntryLaunches(ENTRY, ['/home/u/Apps/Alma.AppImage'])).toBe(true);
        expect(
            desktopEntryLaunches(ENTRY.replace('Exec=/home/u/Apps/Alma.AppImage', 'Exec="/home/u/Apps/Alma.AppImage"'), ['/home/u/Apps/Alma.AppImage'])
        ).toBe(true);
    });

    it('does not match another file sharing the prefix', () => {
        expect(desktopEntryLaunches(ENTRY.replace('Alma.AppImage %U', 'Alma.AppImage.bak %U'), ['/home/u/Apps/Alma.AppImage'])).toBe(false);
        expect(desktopEntryLaunches(ENTRY, ['/opt/Alma.AppImage'])).toBe(false);
    });
});

describe('rewriteDesktopIcon', () => {
    it('sets the icon, remembers the original, and restores it', () => {
        const custom = rewriteDesktopIcon(ENTRY, '/data/app-icon/alma-alt1.png')!;
        expect(custom).toContain('Icon=/data/app-icon/alma-alt1.png\n');
        expect(custom).toContain('X-Alma-Original-Icon=/home/u/.local/share/icons/alma.png\n');
        // Other groups keep their own Icon.
        expect(custom).toContain('[Desktop Action New]\nIcon=other');
        expect(rewriteDesktopIcon(custom, '/data/app-icon/alma-alt1.png')).toBeNull();

        expect(rewriteDesktopIcon(custom, null)).toBe(ENTRY);
    });

    it('keeps the first original when switching between custom icons', () => {
        const once = rewriteDesktopIcon(ENTRY, '/data/a.png')!;
        const twice = rewriteDesktopIcon(once, '/data/b.png')!;
        expect(twice).toContain('Icon=/data/b.png');
        expect(twice.match(/X-Alma-Original-Icon=/g)).toHaveLength(1);
        expect(rewriteDesktopIcon(twice, null)).toBe(ENTRY);
    });

    it('handles an entry without an Icon key', () => {
        const bare = ENTRY.replace('Icon=/home/u/.local/share/icons/alma.png\n', '');
        const custom = rewriteDesktopIcon(bare, '/data/a.png')!;
        expect(custom).toContain('Type=Application\nX-Alma-Original-Icon=\nIcon=/data/a.png\n\n[Desktop Action New]');
        expect(rewriteDesktopIcon(custom, null)).toBe(bare);
    });

    it('leaves an entry Alma never changed alone when resetting to default', () => {
        expect(rewriteDesktopIcon(ENTRY, null)).toBeNull();
    });
});

describe('syncLinuxDesktopIcon', () => {
    const dirs: string[] = [];
    afterEach(() => {
        for (const dir of dirs.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
    });

    it('rewrites only entries that launch this AppImage and copies the icon out of the mount', async () => {
        const root = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-desktop-icon-'));
        dirs.push(root);
        const applicationsDir = path.join(root, 'applications');
        fs.mkdirSync(applicationsDir);
        fs.writeFileSync(path.join(applicationsDir, 'alma.desktop'), ENTRY);
        const other = ENTRY.replace('/home/u/Apps/Alma.AppImage', '/usr/bin/other');
        fs.writeFileSync(path.join(applicationsDir, 'other.desktop'), other);
        const mountIcon = path.join(root, 'alma-alt1.png');
        fs.writeFileSync(mountIcon, 'png');

        const options = { appImagePath: '/home/u/Apps/Alma.AppImage', userDataDir: path.join(root, 'data'), applicationsDir };
        expect(await syncLinuxDesktopIcon({ ...options, iconPath: mountIcon })).toBe(1);
        const copied = path.join(root, 'data', 'app-icon', 'alma-alt1.png');
        expect(fs.readFileSync(copied, 'utf8')).toBe('png');
        expect(fs.readFileSync(path.join(applicationsDir, 'alma.desktop'), 'utf8')).toContain(`Icon=${copied}\n`);
        expect(fs.readFileSync(path.join(applicationsDir, 'other.desktop'), 'utf8')).toBe(other);

        expect(await syncLinuxDesktopIcon({ ...options, iconPath: null })).toBe(1);
        expect(fs.readFileSync(path.join(applicationsDir, 'alma.desktop'), 'utf8')).toBe(ENTRY);
    });

    it('does nothing when the applications dir is missing', async () => {
        expect(
            await syncLinuxDesktopIcon({
                appImagePath: '/a.AppImage',
                iconPath: null,
                userDataDir: '/nonexistent',
                applicationsDir: '/nonexistent/applications',
            })
        ).toBe(0);
    });
});
