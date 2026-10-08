import { describe, expect, it } from 'vitest';
import { exceedsAttachmentLimit } from './attachment-size';

const MB = 1024 * 1024;

describe('exceedsAttachmentLimit', () => {
    it('lets a large path-backed PDF through, since only the path is sent', () => {
        expect(exceedsAttachmentLimit({ size: 30 * MB, type: 'application/pdf' }, 'C:\\Users\\u\\big.pdf', 10)).toBe(false);
    });

    it('still caps a path-less file that has to be uploaded', () => {
        expect(exceedsAttachmentLimit({ size: 30 * MB, type: 'application/pdf' }, undefined, 10)).toBe(true);
    });

    it('still caps a large image even with a path, because it is compressed and uploaded', () => {
        expect(exceedsAttachmentLimit({ size: 30 * MB, type: 'image/png' }, '/u/shot.png', 10)).toBe(true);
    });

    it('accepts files under the cap', () => {
        expect(exceedsAttachmentLimit({ size: 2 * MB, type: 'application/pdf' }, undefined, 10)).toBe(false);
    });
});
