import { afterEach, describe, expect, it, vi } from 'vitest';
import {
    __resetResponsivenessDiagnosticsForTest,
    beginDiagnosticOperation,
    classifyApiOperation,
    EventLoopLagDetector,
    getResponsivenessDiagnosticSnapshot,
} from './responsivenessDiagnostics';

afterEach(() => {
    vi.restoreAllMocks();
    __resetResponsivenessDiagnosticsForTest();
});

describe('responsiveness diagnostics', () => {
    it('keeps operation evidence but never request ids, queries, or bodies', () => {
        expect(classifyApiOperation('post', '/api/threads/private-thread-id/messages?token=secret')).toBe('POST /api/threads');
        expect(classifyApiOperation('post', '/api/iab/navigate?url=http://private')).toBe('POST /api/iab/navigate');
        expect(classifyApiOperation('post', '/api/attachments/file')).toBe('POST /api/attachments/file');
    });

    it('captures active and completed tool operations without free-form metadata', () => {
        vi.spyOn(Date, 'now').mockReturnValue(1_700_000_000_000);
        const now = vi.spyOn(performance, 'now').mockReturnValue(100);
        const finish = beginDiagnosticOperation('tool', 'Read<script>', { bytes: 2048, ignored: Number.NaN });
        expect(getResponsivenessDiagnosticSnapshot(350).active).toEqual([
            expect.objectContaining({ operation: 'Read_script_', status: 'active', durationMs: 250, metrics: { bytes: 2048 } }),
        ]);
        now.mockReturnValue(700);
        finish('ok');
        finish('error');
        expect(getResponsivenessDiagnosticSnapshot().recent).toEqual([expect.objectContaining({ operation: 'Read_script_', status: 'ok', durationMs: 600 })]);
    });

    it('reports event-loop lag with a cooldown', () => {
        const detector = new EventLoopLagDetector(1_000, 500, 10_000);
        expect(detector.observe(0)).toBeNull();
        expect(detector.observe(1_200)).toBeNull();
        expect(detector.observe(3_000)).toBe(800);
        expect(detector.observe(5_000)).toBeNull();
        expect(detector.observe(14_000)).toBe(8_000);
        expect(detector.observe(16_000)).toBeNull();
    });

    it('bounds active operations so the monitor cannot become a leak', () => {
        for (let index = 0; index < 50; index += 1) beginDiagnosticOperation('api', `GET /api/test-${index}`);
        const snapshot = getResponsivenessDiagnosticSnapshot();
        expect(snapshot.active).toHaveLength(40);
        expect(snapshot.active[0].operation).toBe('GET /api/test-10');
    });
});
