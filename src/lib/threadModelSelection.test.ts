import { describe, expect, it } from 'vitest';
import { shouldSyncThreadModelSelection } from './threadModelSelection';

describe('shouldSyncThreadModelSelection', () => {
    const base = {
        activeThreadId: 'thread-1',
        selectionThreadId: 'thread-1',
        currentSelection: 'provider:new-model',
        incomingModel: 'provider:old-model',
        isAuthoritativeSnapshot: false,
        hasUserOverride: true,
    };

    it('keeps model B selected while continuing the same thread after it previously used model A', () => {
        expect(shouldSyncThreadModelSelection(base)).toBe(false);
    });

    it('does not return to model A when the same-thread send triggers an in-flight refresh', () => {
        expect(shouldSyncThreadModelSelection({ ...base, isAuthoritativeSnapshot: true })).toBe(false);
    });

    it('accepts an authoritative thread model when there is no user override', () => {
        expect(shouldSyncThreadModelSelection({ ...base, isAuthoritativeSnapshot: true, hasUserOverride: false })).toBe(true);
    });

    it('hydrates the model when entering another thread', () => {
        expect(
            shouldSyncThreadModelSelection({
                ...base,
                activeThreadId: 'thread-2',
                incomingModel: 'provider:thread-2-model',
                hasUserOverride: false,
            })
        ).toBe(true);
    });

    it('hydrates an empty selection and ignores an empty incoming model', () => {
        expect(shouldSyncThreadModelSelection({ ...base, currentSelection: undefined, hasUserOverride: false })).toBe(true);
        expect(shouldSyncThreadModelSelection({ ...base, incomingModel: undefined })).toBe(false);
    });
});
