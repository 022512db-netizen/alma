import { describe, expect, it } from 'vitest';
import { captureInteractiveTurnSettings, inheritTurnSettings } from './turnSettingsInheritance';

const interactive = { toolKeys: ['Bash', 'Read', 'Edit'], enabledMCPServerIds: ['github'], reasoningEffort: 'xhigh' as const, fastMode: false };

describe('captureInteractiveTurnSettings', () => {
    it('remembers what a renderer-submitted turn carried', () => {
        expect(captureInteractiveTurnSettings({ ...interactive, source: 'app' })).toEqual(interactive);
    });

    it('ignores turns without a tool selection, no-tools turns and automated turns', () => {
        expect(captureInteractiveTurnSettings({ reasoningEffort: 'high' })).toBeNull();
        expect(captureInteractiveTurnSettings({ ...interactive, noTools: true })).toBeNull();
        expect(captureInteractiveTurnSettings({ ...interactive, source: 'background-resume' })).toBeNull();
        expect(captureInteractiveTurnSettings(undefined)).toBeNull();
    });
});

describe('inheritTurnSettings', () => {
    it('gives a background-resume turn the same tools and effort as the turn before it', () => {
        const out = inheritTurnSettings({ source: 'background-resume', userMessageMetadata: { automated: true } }, interactive);
        expect(out).toMatchObject({ ...interactive, source: 'background-resume', userMessageMetadata: { automated: true } });
    });

    it('covers steering follow-ups, loop, goal, restart-recovery and personal follow-up turns too', () => {
        for (const source of ['steering-followup', 'loop', 'goal', 'recovery', 'personal-followup']) {
            expect(inheritTurnSettings({ source }, interactive)?.toolKeys).toEqual(interactive.toolKeys);
        }
    });

    it('keeps whatever the automated caller set itself', () => {
        const out = inheritTurnSettings({ source: 'loop', toolKeys: ['WebSearch'], reasoningEffort: 'low' as const }, interactive);
        expect(out?.toolKeys).toEqual(['WebSearch']);
        expect(out?.reasoningEffort).toBe('low');
        expect(out?.enabledMCPServerIds).toEqual(['github']);
    });

    it('leaves interactive, channel and no-tools turns alone', () => {
        const app = { source: 'app', toolKeys: ['Read'] };
        expect(inheritTurnSettings(app, interactive)).toBe(app);
        const discord = { source: 'discord' };
        expect(inheritTurnSettings(discord, interactive)).toBe(discord);
        const noTools = { source: 'background-resume', noTools: true };
        expect(inheritTurnSettings(noTools, interactive)).toBe(noTools);
    });

    it('is a no-op when nothing was remembered', () => {
        const opts = { source: 'background-resume' };
        expect(inheritTurnSettings(opts, null)).toBe(opts);
    });
});
