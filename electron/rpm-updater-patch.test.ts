import { describe, expect, it } from 'vitest';
import { planRpmInstall } from './rpm-updater-patch';

/**
 * Regression for the Fedora report: electron-updater probes `which zypper`
 * first and throws when it is absent, so its own dnf/yum fallback is
 * unreachable and every non-openSUSE RPM distro fails to self-update with
 * "Command which zypper exited with code 1".
 */
const only =
    (...available: string[]) =>
    (name: string) =>
        available.includes(name) ? `/usr/bin/${name}` : null;

describe('planRpmInstall', () => {
    it('uses dnf on Fedora — a missing zypper is not an error', () => {
        const plan = planRpmInstall(only('dnf', 'rpm'));
        expect(plan?.path).toBe('/usr/bin/dnf');
        expect(plan?.args('/tmp/alma.rpm')).toEqual(['-y', 'install', '/tmp/alma.rpm']);
    });

    it('falls back to yum when dnf is absent', () => {
        expect(planRpmInstall(only('yum', 'rpm'))?.path).toBe('/usr/bin/yum');
    });

    it('still uses zypper on openSUSE, with its own flags', () => {
        const plan = planRpmInstall(only('zypper', 'rpm'));
        expect(plan?.path).toBe('/usr/bin/zypper');
        expect(plan?.args('/tmp/alma.rpm')).toContain('--allow-unsigned-rpm');
    });

    it('prefers dnf over zypper when both exist', () => {
        expect(planRpmInstall(only('dnf', 'zypper'))?.path).toBe('/usr/bin/dnf');
    });

    it('falls back to rpm itself as a last resort', () => {
        const plan = planRpmInstall(only('rpm'));
        expect(plan?.path).toBe('/usr/bin/rpm');
        expect(plan?.args('/tmp/alma.rpm')).toEqual(['-Uvh', '--force', '--nodeps', '/tmp/alma.rpm']);
    });

    it('returns null when nothing can install an rpm, so the caller can say so', () => {
        expect(planRpmInstall(only())).toBeNull();
    });
});
