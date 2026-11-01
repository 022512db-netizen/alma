import { describe, it, expect } from 'vitest';
import { findLiveTailIndex, findLiveTurnStartIndex, isSteeringRow } from './liveTail';

type Meta = { steering?: boolean; isCompactionIndicator?: boolean };
const row = (role: 'user' | 'assistant', metadata: Meta = {}) => ({ message: { role }, metadata });

describe('liveTail (a message inserted mid-stream must not end the streaming reply)', () => {
    // Discord (ferock): inserting a message while the model streamed made the
    // inserted row the live tail, the streaming reply above it folded shut,
    // and the view jumped far up the thread.
    it('keeps the streaming reply as the live tail while a steer row trails it', () => {
        const rows = [row('user'), row('assistant'), row('user', { steering: true })];
        expect(findLiveTailIndex(rows, true)).toBe(1);
        // The steer joins the running turn; it does not open a new one.
        expect(findLiveTurnStartIndex(rows, true)).toBe(0);
    });

    it('passes over several pending steers and a compaction indicator', () => {
        const rows = [
            row('user'),
            row('assistant'),
            row('assistant', { isCompactionIndicator: true }),
            row('user', { steering: true }),
            row('user', { steering: true }),
        ];
        expect(findLiveTailIndex(rows, true)).toBe(1);
        expect(findLiveTurnStartIndex(rows, true)).toBe(0);
    });

    it('hands the live tail to the reply the server starts after folding the steer in', () => {
        const rows = [row('user'), row('assistant'), row('user', { steering: true }), row('assistant')];
        expect(findLiveTailIndex(rows, true)).toBe(3);
        expect(findLiveTurnStartIndex(rows, true)).toBe(0);
    });

    it('treats a steer row as ordinary history once the turn is over', () => {
        const rows = [row('user'), row('assistant'), row('user', { steering: true })];
        expect(findLiveTailIndex(rows, false)).toBe(2);
        expect(findLiveTurnStartIndex(rows, false)).toBe(2);
    });

    it('a normal send after a steered turn is the live tail and opens the new turn', () => {
        const rows = [row('user'), row('assistant'), row('user', { steering: true }), row('assistant'), row('user')];
        expect(findLiveTailIndex(rows, true)).toBe(4);
        expect(findLiveTurnStartIndex(rows, true)).toBe(4);
    });

    it('keeps the compaction-indicator rule without steers', () => {
        const rows = [row('user'), row('assistant'), row('assistant', { isCompactionIndicator: true })];
        expect(findLiveTailIndex(rows, true)).toBe(1);
        expect(findLiveTailIndex(rows, false)).toBe(1);
    });

    it('only user rows count as steers', () => {
        expect(isSteeringRow(row('assistant', { steering: true }))).toBe(false);
        expect(isSteeringRow(row('user', { steering: true }))).toBe(true);
        expect(isSteeringRow(row('user'))).toBe(false);
    });

    it('falls back sanely on degenerate lists', () => {
        expect(findLiveTailIndex([], true)).toBe(-1);
        expect(findLiveTurnStartIndex([], true)).toBe(0);
        const onlySteer = [row('user', { steering: true })];
        expect(findLiveTailIndex(onlySteer, true)).toBe(0);
        expect(findLiveTurnStartIndex(onlySteer, true)).toBe(0);
    });
});
