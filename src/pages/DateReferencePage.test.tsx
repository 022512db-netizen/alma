// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { SWRConfig } from 'swr';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { DateReferencePage } from './DateReferencePage';

const api = vi.hoisted(() => ({ resolve: vi.fn(), dateCalendar: vi.fn(), indexTime: vi.fn() }));
const sync = vi.hoisted(() => ({ listeners: new Set<(message: { type: string }) => void>() }));
vi.mock('@/services/chatApiClient', () => ({
    chatApiClient: {
        addThreadListener: (listener: (message: { type: string }) => void) => {
            sync.listeners.add(listener);
            return () => sync.listeners.delete(listener);
        },
    },
}));
vi.mock('@/services/referencesApiClient', () => ({ referencesApiClient: api }));
vi.mock('@/hooks', () => ({ useI18n: () => ({ t: (key: string) => key, getCurrentLanguage: () => 'zh-CN' }) }));
let element: HTMLDivElement;
let root: Root;
beforeEach(() => {
    Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
    vi.clearAllMocks();
    api.resolve.mockResolvedValue({
        payload: { threads: [{ id: 'source', title: 'TIME-CROSS-02', lastMessageAt: '2026-09-13T04:00:00Z' }], scheduledTasks: [], workRecords: { facts: [] } },
    });
    element = document.createElement('div');
    document.body.append(element);
    root = createRoot(element);
});
afterEach(async () => {
    await act(() => root.unmount());
    element.remove();
});
const render = async () => {
    await act(async () => {
        root.render(
            <SWRConfig value={{ provider: () => new Map(), dedupingInterval: 0 }}>
                <MemoryRouter initialEntries={['/date/2026-09-07..2026-09-14~Asia%2FShanghai']}>
                    <Routes>
                        <Route path="/date/:rangeId" element={<DateReferencePage />} />
                    </Routes>
                </MemoryRouter>
            </SWRConfig>
        );
    });
};
const button = (text: string) => [...element.querySelectorAll('button')].find(button => button.textContent?.includes(text))!;
describe('functional date reference actions', () => {
    it('refreshes persisted schedules and reconnects without model calls or token-stream refreshes', async () => {
        await render();
        expect(sync.listeners.size).toBe(1);
        const emit = (type: string) => sync.listeners.forEach(listener => listener({ type }));
        const initialCalls = api.resolve.mock.calls.length;
        emit('message_delta');
        emit('message_streaming');
        expect(api.resolve).toHaveBeenCalledTimes(initialCalls);
        api.resolve.mockResolvedValue({ payload: { threads: [], scheduledTasks: [], workRecords: { facts: [] } } });
        await act(async () => {
            emit('cron_state_changed');
            emit('cron_state_changed');
            await new Promise(resolve => setTimeout(resolve, 150));
        });
        expect(api.resolve).toHaveBeenCalledTimes(initialCalls + 1);
        expect(element.textContent).not.toContain('TIME-CROSS-02');
        await act(async () => {
            emit('sync_connected');
            await new Promise(resolve => setTimeout(resolve, 150));
        });
        expect(api.resolve).toHaveBeenCalledTimes(initialCalls + 2);
        expect(api.dateCalendar).not.toHaveBeenCalled();
        expect(api.indexTime).not.toHaveBeenCalled();
        await act(async () => {
            emit('cron_state_changed');
            root.unmount();
            await new Promise(resolve => setTimeout(resolve, 150));
        });
        expect(sync.listeners.size).toBe(0);
        expect(api.resolve).toHaveBeenCalledTimes(initialCalls + 2);
    });
    it('shows actual run status, original timestamps and failure receipts without running anything', async () => {
        api.resolve.mockResolvedValue({
            payload: {
                threads: [],
                scheduledTasks: [],
                runHistory: {
                    runs: [
                        {
                            id: 'actual-run',
                            jobId: 'job',
                            name: 'Actual reminder',
                            threadId: 'source',
                            startedAt: '2026-09-07T01:00:00Z',
                            completedAt: '2026-09-07T01:00:04Z',
                            status: 'failed',
                            resultPreview: null,
                            error: 'Job removed while running',
                            previewTruncated: false,
                        },
                    ],
                    hasMore: true,
                    errors: ['Malformed older receipt; incomplete coverage.'],
                },
            },
        });
        await render();
        const receipt = element.querySelector('[data-run-id="actual-run"]')!;
        expect(receipt.textContent).toContain('dateReference.runStates.failed');
        expect(receipt.textContent).toContain('Job removed while running');
        expect(receipt.querySelector('a')?.getAttribute('href')).toBe('/chat/source');
        expect([...receipt.querySelectorAll('time')].map(time => time.getAttribute('datetime'))).toEqual(['2026-09-07T01:00:00Z', '2026-09-07T01:00:04Z']);
        expect(element.textContent).toContain('dateReference.runCoverage');
        expect(element.textContent).toContain('Malformed older receipt');
        expect(api.dateCalendar).not.toHaveBeenCalled();
        expect(api.indexTime).not.toHaveBeenCalled();
    });
    it('never reads calendars or calls an indexing model just because a card opens', async () => {
        await render();
        expect(element.textContent).toContain('TIME-CROSS-02');
        expect(api.dateCalendar).not.toHaveBeenCalled();
        expect(api.indexTime).not.toHaveBeenCalled();
        api.dateCalendar.mockResolvedValue({
            status: 'ok',
            events: [{ title: '隔离日历验收', startDate: '2026-09-08T01:00:00Z', endDate: '2026-09-08T02:00:00Z', isAllDay: false }],
        });
        await act(async () => button('readCalendar').click());
        expect(api.dateCalendar).toHaveBeenCalledWith('2026-09-07..2026-09-14~Asia/Shanghai');
        expect(element.textContent).toContain('隔离日历验收');
    });
    it('follows long-text chunks AND message pages, then refreshes actual records', async () => {
        await render();
        api.indexTime
            .mockResolvedValueOnce({ nextOffset: 0, nextChunkOffset: 12000 })
            .mockResolvedValueOnce({ nextOffset: 1, nextChunkOffset: null })
            .mockResolvedValueOnce({ nextOffset: null, nextChunkOffset: null });
        await act(async () => button('indexOriginal').click());
        expect(api.indexTime.mock.calls).toEqual([
            ['source', 0, 0],
            ['source', 0, 12000],
            ['source', 1, 0],
        ]);
        expect(api.resolve.mock.calls.length).toBeGreaterThan(1);
    });
    it('shows extraction failure and never converts it into an empty/complete-work claim', async () => {
        await render();
        api.indexTime.mockRejectedValue(new Error('Original quotation mismatch'));
        await act(async () => button('indexOriginal').click());
        expect(element.querySelector('[role="alert"]')?.textContent).toContain('Original quotation mismatch');
        expect(button('indexOriginal').disabled).toBe(false);
    });
    it('shows failed calendar coverage instead of an empty schedule and retries only on request', async () => {
        await render();
        api.dateCalendar.mockRejectedValueOnce(new Error('ACCESS_TIMEOUT'));
        await act(async () => button('readCalendar').click());
        expect(element.querySelector('[role="alert"]')?.textContent).toContain('ACCESS_TIMEOUT');
        expect(element.textContent).not.toContain('dateReference.noCalendarEvents');
        expect(api.dateCalendar).toHaveBeenCalledTimes(1);
        api.dateCalendar.mockResolvedValue({ status: 'ok', events: [] });
        await act(async () => button('retry').click());
        expect(api.dateCalendar).toHaveBeenCalledTimes(2);
        expect(element.textContent).toContain('dateReference.noCalendarEvents');
    });
    it('links work records to their original message and displays the frozen reference timezone', async () => {
        api.resolve.mockResolvedValue({
            payload: {
                threads: [{ id: 'source', title: 'TIME-CROSS-02', lastMessageAt: '2026-09-13T04:00:00Z' }],
                scheduledTasks: [],
                workRecords: {
                    facts: [{ title: 'A', quote: '原文', state: 'completed', completedDate: '2026-09-09', messageId: 'original/id', threadId: 'source' }],
                },
            },
        });
        await render();
        expect(element.querySelector('time')?.textContent).toBe(new Date('2026-09-13T04:00:00Z').toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai' }));
        expect([...element.querySelectorAll('a')].find(link => link.textContent?.includes('原文'))?.getAttribute('href')).toBe(
            '/chat/source#msg-original%2Fid'
        );
    });
});
