import { describe, expect, test } from 'vitest';
import { isTaskInterruptedByAppRestart } from './task-tool-utils';

describe('isTaskInterruptedByAppRestart', () => {
    test('returns true for task cards interrupted by app restart', () => {
        expect(isTaskInterruptedByAppRestart('output-error', 'Interrupted (app restarted)', null)).toBe(true);
    });

    test('returns true for persisted task process termination errors', () => {
        expect(isTaskInterruptedByAppRestart('output-available', null, 'Process terminated on app restart')).toBe(true);
    });

    test('returns false for unrelated task errors', () => {
        expect(isTaskInterruptedByAppRestart('output-error', 'Permission denied', null)).toBe(false);
        expect(isTaskInterruptedByAppRestart('output-available', null, 'Generation stopped')).toBe(false);
    });
});
