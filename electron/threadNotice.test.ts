import { describe, expect, it } from 'vitest';
import { parseThreadNotice, THREAD_NOTICE_MAX_LENGTH, ThreadNoticeError } from './threadNotice';

describe('parseThreadNotice', () => {
    it('returns the trimmed text', () => {
        expect(parseThreadNotice({ text: '  SSH 隧道断线，正在重连\n' })).toBe('SSH 隧道断线，正在重连');
    });

    it('rejects a missing, blank or oversized text with a 400', () => {
        for (const body of [undefined, null, 'text', {}, { text: '   ' }, { text: 42 }, { text: 'x'.repeat(THREAD_NOTICE_MAX_LENGTH + 1) }]) {
            let error: unknown;
            try {
                parseThreadNotice(body);
            } catch (e) {
                error = e;
            }
            expect(error).toBeInstanceOf(ThreadNoticeError);
            expect((error as ThreadNoticeError).status).toBe(400);
        }
    });
});
