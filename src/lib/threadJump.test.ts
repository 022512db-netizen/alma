import { describe, expect, it } from 'vitest';
import { currentThreadIdOf, threadJumpOriginOf, threadJumpState } from './threadJump';

describe('currentThreadIdOf', () => {
    it('reads the thread id from a chat route, with or without a query', () => {
        expect(currentThreadIdOf('/chat/abc')).toBe('abc');
        expect(currentThreadIdOf('/chat/abc?message=m1')).toBe('abc');
        expect(currentThreadIdOf('/chat/a%20b')).toBe('a b');
    });
    it('is null anywhere else', () => {
        expect(currentThreadIdOf('/')).toBeNull();
        expect(currentThreadIdOf('/chat')).toBeNull();
        expect(currentThreadIdOf('/date')).toBeNull();
    });
});

describe('threadJumpState', () => {
    it('records the origin when a thread link leads to a different thread', () => {
        expect(threadJumpState('/chat/from', '/chat/to')).toEqual({ threadJumpFrom: { threadId: 'from' } });
        expect(threadJumpState('/chat/from?message=x', '/chat/to?message=y')).toEqual({ threadJumpFrom: { threadId: 'from' } });
    });
    it('records nothing for a jump within the same thread', () => {
        expect(threadJumpState('/chat/same', '/chat/same?message=m1')).toBeUndefined();
    });
    it('records nothing when leaving a non-thread page or going to one', () => {
        expect(threadJumpState('/', '/chat/to')).toBeUndefined();
        expect(threadJumpState('/chat/from', '/date')).toBeUndefined();
    });
});

describe('threadJumpOriginOf', () => {
    it('accepts only a well-formed origin', () => {
        expect(threadJumpOriginOf({ threadJumpFrom: { threadId: 'x' } })).toEqual({ threadId: 'x' });
        expect(threadJumpOriginOf({ threadJumpFrom: { threadId: '' } })).toBeNull();
        expect(threadJumpOriginOf({ threadJumpFrom: 'x' })).toBeNull();
        expect(threadJumpOriginOf(null)).toBeNull();
        expect(threadJumpOriginOf({ idx: 3 })).toBeNull();
    });
});
