import { afterEach, describe, expect, it, vi } from 'vitest';
import {
    __resetResponsivenessDiagnosticsForTest,
    beginDiagnosticOperation,
    classifyApiOperation,
    EventLoopLagDetector,
    getResponsivenessDiagnosticSnapshot,
    getResponsivenessDiagnosticTags,
    shouldReportMissingHeartbeat,
    shouldReportRendererLag,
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

    it('promotes the longest active and latest recent operation into searchable tags', () => {
        expect(
            getResponsivenessDiagnosticTags({
                active: [
                    { area: 'api', operation: 'POST /api/attachments/file', status: 'active', startedAt: 'x', durationMs: 120 },
                    { area: 'tool', operation: 'BrowserScreenshot', status: 'active', startedAt: 'x', durationMs: 900 },
                ],
                recent: [{ area: 'api', operation: 'POST /api/iab/cdp', status: 'timeout', startedAt: 'x', durationMs: 20_000 }],
            })
        ).toEqual({
            active_operation: 'BrowserScreenshot',
            active_area: 'tool',
            recent_operation: 'POST /api/iab/cdp',
            recent_status: 'timeout',
        });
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

    it('reports renderer lag only for the foreground live main renderer', () => {
        const base = {
            senderId: 42,
            mainWebContentsId: 42,
            lagMs: 2_500,
            visible: true,
            focused: true,
            mainAlsoStalled: false,
            nowMs: 70_000,
            lastReportedAt: 0,
        };
        expect(shouldReportRendererLag(base)).toBe(true);
        expect(shouldReportRendererLag({ ...base, mainWebContentsId: null })).toBe(false);
        expect(shouldReportRendererLag({ ...base, senderId: 7 })).toBe(false);
        expect(shouldReportRendererLag({ ...base, focused: false })).toBe(false);
        expect(shouldReportRendererLag({ ...base, visible: false })).toBe(false);
        expect(shouldReportRendererLag({ ...base, mainAlsoStalled: true })).toBe(false);
    });

    it('does not classify a background or main-loop-delayed heartbeat as a renderer freeze', () => {
        const base = {
            mainLoopDriftMs: 0,
            visible: true,
            focused: true,
            minimized: false,
            silenceMs: 8_000,
            alreadyReported: false,
        };
        expect(shouldReportMissingHeartbeat(base)).toBe(true);
        expect(shouldReportMissingHeartbeat({ ...base, focused: false })).toBe(false);
        expect(shouldReportMissingHeartbeat({ ...base, visible: false })).toBe(false);
        expect(shouldReportMissingHeartbeat({ ...base, minimized: true })).toBe(false);
        expect(shouldReportMissingHeartbeat({ ...base, mainLoopDriftMs: 2_500 })).toBe(false);
    });

    it('bounds active operations so the monitor cannot become a leak', () => {
        for (let index = 0; index < 50; index += 1) beginDiagnosticOperation('api', `GET /api/test-${index}`);
        const snapshot = getResponsivenessDiagnosticSnapshot();
        expect(snapshot.active).toHaveLength(40);
        expect(snapshot.active[0].operation).toBe('GET /api/test-10');
    });
});
