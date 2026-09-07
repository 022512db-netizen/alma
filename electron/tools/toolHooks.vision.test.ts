import { describe, expect, it } from 'vitest';
import { visionToolBlockReason } from './toolHooks';

describe('vision tool capability gate', () => {
    it('blocks every screenshot tool for explicitly text-only models', () => {
        expect(visionToolBlockReason('BrowserScreenshot', {}, false)).toContain('does not support image input');
        expect(visionToolBlockReason('ChromeRelayScreenshot', {}, false)).toContain('Do not retry screenshots');
        expect(visionToolBlockReason('Screenshot', {}, false)).toContain('DOM/text');
    });

    it('blocks image Read and unknown visual capability but permits text Read', () => {
        expect(visionToolBlockReason('Read', { file_path: '/tmp/shot.PNG' }, false)).toContain('Do not read or retry');
        expect(visionToolBlockReason('Read', { file_path: '/tmp/page.txt' }, false)).toBeNull();
        expect(visionToolBlockReason('BrowserScreenshot', {}, undefined)).toContain('is not confirmed to support image input');
        expect(visionToolBlockReason('BrowserScreenshot', {}, true)).toBeNull();
    });
});
