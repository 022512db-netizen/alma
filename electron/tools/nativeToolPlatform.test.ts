import { describe, expect, it } from 'vitest';
import { nativeKindOnPlatform, nativeToolsOff } from './nativeTool';

// Windows: the Go turn runs only the tools whose win32 behaviour it matches
// (server-go/internal/turns/native_path_windows.go) and the path-free web
// tools; the rest go to Node.
describe('native tools per platform', () => {
    it('runs the path-bound tools, the shells and the browsers in Go on Windows, the rest in Node', () => {
        for (const kind of [
            'Read',
            'Write',
            'Edit',
            'EditHashline',
            'Grep',
            'Glob',
            'Bash',
            'BashOutput',
            'KillShell',
            'AttemptCompletion',
            'AskUserQuestion',
            'PresentationListIcons',
            'WebFetch',
            'WebSearch',
            'ToolSearch',
            'run_script',
            'Skill',
            'SlashCommand',
            'Task',
            'TaskOutput',
            'PresentationValidate',
            'BrowserOpen',
            'BrowserScreenshot',
            'ChromeRelayClick',
            'ChromeRelayScreenshot',
        ]) {
            expect(nativeKindOnPlatform(kind, 'win32')).toBe(true);
        }
        for (const kind of ['EditFile', 'NotATool']) {
            expect(nativeKindOnPlatform(kind, 'win32')).toBe(false);
            expect(nativeKindOnPlatform(kind, 'darwin')).toBe(true);
            expect(nativeKindOnPlatform(kind, 'linux')).toBe(true);
        }
    });

    it('has a Windows-only kill switch', () => {
        expect(nativeToolsOff('win32', {})).toBe(false);
        expect(nativeToolsOff('win32', { ALMA_NODE_WIN_NATIVE_TOOLS: '1' })).toBe(true);
        expect(nativeToolsOff('darwin', { ALMA_NODE_WIN_NATIVE_TOOLS: '1' })).toBe(false);
        expect(nativeToolsOff('linux', { ALMA_GO_NATIVE_TOOLS: '0' })).toBe(true);
        expect(nativeToolsOff('win32', { ALMA_GO_NATIVE_TOOLS: '0' })).toBe(true);
    });
});
