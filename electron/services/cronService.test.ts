import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
    files: new Map<string, string>(),
    send: vi.fn(),
    nextThread: 0,
    busy: false,
    getMessage: vi.fn((id: string) => ({
        threadId: id.replace(/^reply:/, ''),
        message: { role: 'assistant', parts: [{ type: 'text', text: 'Reminder delivered' }] },
    })),
}));
vi.mock('electron', () => ({ app: { isPackaged: false } }));
vi.mock('fs', () => ({
    mkdirSync: vi.fn(),
    existsSync: (p: string) => mocks.files.has(p),
    readFileSync: (p: string) => mocks.files.get(p),
    writeFileSync: (p: string, text: string) => mocks.files.set(p, text),
}));
vi.mock('../database-sqlite', () => ({
    databaseService: {
        getThreadById: vi.fn((id: string) => ({ id, model: 'test:model', isGenerating: mocks.busy })),
        getSettings: () => ({ settingsData: '{"chat":{"defaultModel":"test:model"}}' }),
        getOrCreateDefaultWorkspace: () => ({ id: 'workspace' }),
        createThread: () => ({ id: `isolated-${++mocks.nextThread}` }),
        updateThread: vi.fn(),
        getMessageById: mocks.getMessage,
        getSqlite: () => ({
            prepare: () => ({ all: () => [{ message: JSON.stringify({ role: 'assistant', parts: [{ type: 'text', text: 'Reminder delivered' }] }) }] }),
        }),
    },
}));
import { CronService, type CronJobPayload } from './cronService';
import { readLiveIntervalPhase } from './liveIntervalPhases';

describe('one-shot cron lifecycle', () => {
    let service: CronService;
    beforeEach(() => {
        vi.useFakeTimers();
        vi.setSystemTime(new Date('2026-09-12T16:04:27Z'));
        mocks.files.clear();
        mocks.send.mockClear();
        mocks.nextThread = 0;
        mocks.busy = false;
        service = new CronService(1);
        service['ws'] = { readyState: 1, send: mocks.send, close: vi.fn() } as unknown as NonNullable<(typeof service)['ws']>;
    });
    afterEach(() => {
        service.stop();
        vi.useRealTimers();
    });
    function add(mode: 'main' | 'isolated' = 'main', schedule = '2026-09-12T16:07:27Z') {
        return service.addJob({
            name: 'three-minute reminder',
            scheduleType: 'at',
            schedule,
            executionMode: mode,
            payload: { threadId: 'current-thread', systemEvent: 'Remind me' },
        });
    }
    function complete(jobId: string) {
        const info = service['activeIsolatedGenerations'].get(jobId)!;
        service['handleWsMessage']({
            type: 'generation_completed',
            data: {
                threadId: info.threadId,
                source: 'cron',
                cronRunId: info.runId,
                cronAttemptId: info.attemptId,
                assistantMessageId: `reply:${info.threadId}`,
            },
        });
    }
    it('notifies after persisted mutations and run receipts without letting a UI failure cancel work', async () => {
        service.stop();
        const changed = vi.fn(() => {
            expect([...mocks.files.keys()].some(path => path.endsWith('jobs.json'))).toBe(true);
        });
        service = new CronService(1, changed);
        service['ws'] = { readyState: 1, send: mocks.send, close: vi.fn() } as unknown as NonNullable<(typeof service)['ws']>;
        const job = add();
        expect(changed).toHaveBeenCalledTimes(1);
        service.toggleJob(job.id, false);
        expect(changed).toHaveBeenCalledTimes(2);
        service.updateJob(job.id, { name: 'updated' });
        expect(changed).toHaveBeenCalledTimes(3);
        await service.runJobNow(job.id);
        const startedCalls = changed.mock.calls.length;
        complete(job.id);
        expect(changed.mock.calls.length).toBeGreaterThan(startedCalls);
        expect(service.getJobRuns(job.id)[0].result).toBe('Reminder delivered');
        changed.mockImplementation(() => {
            throw new Error('Disconnected UI');
        });
        expect(() => service.toggleJob(job.id, false)).not.toThrow();
        expect(service.getJob(job.id)?.enabled).toBe(false);
    });
    it('publishes the live interval phase on start and callback, and clears it on pause or stop', async () => {
        const start = Date.now();
        const job = service.addJob({
            name: 'interval phase',
            scheduleType: 'every',
            schedule: '5m',
            executionMode: 'main',
            payload: { threadId: 'current-thread' },
        });
        expect(readLiveIntervalPhase(job.id)?.nextTickAt).toBe(start + 300_000);
        await vi.advanceTimersByTimeAsync(300_000);
        expect(readLiveIntervalPhase(job.id)?.nextTickAt).toBe(start + 600_000);
        complete(job.id);
        service.toggleJob(job.id, false);
        expect(readLiveIntervalPhase(job.id)).toBeNull();
        await vi.advanceTimersByTimeAsync(1000);
        service.toggleJob(job.id, true);
        expect(readLiveIntervalPhase(job.id)?.nextTickAt).toBe(Date.now() + 300_000);
        service.stop();
        expect(readLiveIntervalPhase(job.id)).toBeNull();
    });
    it('rejects invalid interval creation or edits before persisting or destroying the working timer', () => {
        for (const schedule of ['0s', '25d']) {
            expect(() => service.addJob({ name: 'invalid', scheduleType: 'every', schedule })).toThrow();
        }
        expect(service.listJobs()).toHaveLength(0);
        const job = service.addJob({ name: 'valid', scheduleType: 'every', schedule: '5m' });
        const before = readLiveIntervalPhase(job.id);
        expect(() => service.updateJob(job.id, { schedule: '0s', name: 'must not overwrite' })).toThrow();
        expect(service.getJob(job.id)?.name).toBe('valid');
        expect(service.getJob(job.id)?.schedule).toBe('5m');
        expect(readLiveIntervalPhase(job.id)).toEqual(before);
    });
    it.each(['main', 'isolated'] as const)('does not abort %s generation on dispatch; retains its receipt', async mode => {
        const job = add(mode);
        await vi.advanceTimersByTimeAsync(180_000);
        expect(service.getJob(job.id)?.enabled).toBe(false);
        expect(service.getJobRuns(job.id)).toHaveLength(1);
        expect(service.getJobRuns(job.id)[0].completedAt).toBeNull();
        expect(mocks.send.mock.calls.map(([raw]) => JSON.parse(raw).type)).toEqual(['generate_response']);
        complete(job.id);
        complete(job.id);
        await vi.advanceTimersByTimeAsync(3000);
        expect(service.getJobRuns(job.id)).toHaveLength(1);
        expect(service.getJobRuns(job.id)[0]).toMatchObject({ result: 'Reminder delivered', error: null });
        expect(service.getJobRuns(job.id)[0].completedAt).not.toBeNull();
        expect(service['activeIsolatedGenerations'].has(job.id)).toBe(false);
        expect(service.getJob(job.id)?.runCount).toBe(1);
    });
    it.each(['main', 'isolated'] as const)('retries a consumed %s one-shot in the same execution mode and run', async mode => {
        const job = add(mode);
        await vi.advanceTimersByTimeAsync(180_000);
        const first = service['activeIsolatedGenerations'].get(job.id)!;
        const event = {
            type: 'generation_error',
            data: { threadId: first.threadId, error: 'temporary error', source: 'cron', cronRunId: first.runId, cronAttemptId: first.attemptId },
        };
        service['handleWsMessage'](event);
        service['handleWsMessage'](event);
        await vi.advanceTimersByTimeAsync(5000);
        const second = service['activeIsolatedGenerations'].get(job.id)!;
        expect(second.retryCount).toBe(1);
        expect(second.runId).toBe(first.runId);
        expect(mode === 'main' ? second.threadId === first.threadId : second.threadId !== first.threadId).toBe(true);
        expect(service.getJobRuns(job.id)).toHaveLength(1);
        expect(mocks.send).toHaveBeenCalledTimes(2);
        service['handleWsMessage'](event); // late duplicate from the prior attempt
        await vi.advanceTimersByTimeAsync(10_000);
        expect(mocks.send).toHaveBeenCalledTimes(2);
    });
    it('explicit deletion cancels a pending retry, but preserves aborted history', async () => {
        const job = add();
        await vi.advanceTimersByTimeAsync(180_000);
        const info = service['activeIsolatedGenerations'].get(job.id)!;
        service['handleWsMessage']({
            type: 'generation_error',
            data: { threadId: 'current-thread', error: 'temporary', source: 'cron', cronRunId: info.runId, cronAttemptId: info.attemptId },
        });
        service.removeJob(job.id);
        await vi.advanceTimersByTimeAsync(20_000);
        expect(mocks.send.mock.calls.map(([raw]) => JSON.parse(raw).type)).toEqual(['generate_response']);
        expect(service.getJobRuns(job.id)[0].error).toBe('Job removed while running');
        expect(service.getJob(job.id)).toBeNull();
    });
    it('past-due one-shots are consumed before generation and cannot fire again on reload', async () => {
        const job = add('main', '2026-09-12T16:00:00Z');
        await vi.advanceTimersByTimeAsync(0);
        expect(service.getJob(job.id)?.enabled).toBe(false);
        service['loadAndScheduleAll']();
        expect(mocks.send).toHaveBeenCalledTimes(1);
    });
    it('deleting during delivery does not add a spurious successful run', async () => {
        const job = add();
        service.updateJob(job.id, { payload: { ...job.payload, deliverTo: 'test-chat' } });
        let finish!: () => void;
        service['sendToTelegram'] = () =>
            new Promise(resolve => {
                finish = resolve;
            });
        await vi.advanceTimersByTimeAsync(180_000);
        complete(job.id);
        service.removeJob(job.id);
        finish();
        await vi.advanceTimersByTimeAsync(3000);
        expect(service.getJobRuns(job.id)).toHaveLength(1);
        expect(service.getJobRuns(job.id)[0].error).toBe('Job removed while running');
    });
    it.each([undefined, 'telegram', 'discord'] as const)('routes only by explicit platform, not numeric target: %s', async deliveryPlatform => {
        const job = add('isolated');
        service.updateJob(job.id, { payload: { deliverTo: '123456789012345678', deliveryPlatform } });
        const telegram = vi.fn(async () => {});
        const discord = vi.fn(async () => {});
        service.setSendToTelegram(telegram);
        service.setSendToDiscord(discord);
        await vi.advanceTimersByTimeAsync(180_000);
        const text = 'r'.repeat(5000) + '😀尾部';
        const info = service['activeIsolatedGenerations'].get(job.id)!;
        mocks.getMessage.mockReturnValueOnce({ threadId: info.threadId, message: { role: 'assistant', parts: [{ type: 'text', text }] } });
        complete(job.id);
        await vi.advanceTimersByTimeAsync(0);
        const selected = deliveryPlatform === 'discord' ? discord : telegram;
        const other = deliveryPlatform === 'discord' ? telegram : discord;
        expect(selected).toHaveBeenCalledExactlyOnceWith('123456789012345678', text);
        expect(other).not.toHaveBeenCalled();
        expect(service.getJobRuns(job.id)[0]).toMatchObject({ result: text, error: '[Delivery Success]' });
        const request = JSON.parse(mocks.send.mock.calls[0][0]);
        expect(request.data.userMessage.parts[0].text).toContain(`${deliveryPlatform ?? 'telegram'} target`);
    });
    it('never falls back to Telegram when the explicitly selected Discord callback is missing', async () => {
        const job = add();
        service.updateJob(job.id, { payload: { deliverTo: '123', deliveryPlatform: 'discord' } });
        const telegram = vi.fn(async () => {});
        service.setSendToTelegram(telegram);
        await vi.advanceTimersByTimeAsync(180_000);
        complete(job.id);
        await vi.advanceTimersByTimeAsync(0);
        expect(telegram).not.toHaveBeenCalled();
        expect(service.getJobRuns(job.id)[0].error).toContain('[Delivery Failed] Discord');
    });
    it('records rejection from the selected adapter as delivery failure', async () => {
        const job = add();
        service.updateJob(job.id, { payload: { deliverTo: '123', deliveryPlatform: 'discord' } });
        service.setSendToDiscord(async () => {
            throw new Error('not acknowledged');
        });
        await vi.advanceTimersByTimeAsync(180_000);
        complete(job.id);
        await vi.advanceTimersByTimeAsync(0);
        expect(service.getJobRuns(job.id)[0].error).toBe('[Delivery Failed] not acknowledged');
    });
    it('rejects invalid platform creation/updates before changing the working job', () => {
        const payload: CronJobPayload = {};
        Reflect.set(payload, 'deliveryPlatform', 'unknown-channel');
        expect(() => service.addJob({ name: 'invalid', scheduleType: 'every', schedule: '5m', payload })).toThrow('deliveryPlatform');
        expect(service.listJobs()).toHaveLength(0);
        const job = add();
        expect(() => service.updateJob(job.id, { name: 'must not persist', payload })).toThrow('deliveryPlatform');
        expect(service.getJob(job.id)?.name).toBe('three-minute reminder');
        expect(service.getJob(job.id)?.payload.deliveryPlatform).toBeUndefined();
    });
    it('a late acknowledgement after stop cannot close a new run for the same job', async () => {
        const job = add();
        service.updateJob(job.id, { payload: { deliverTo: '123' } });
        let acknowledge!: () => void;
        service.setSendToTelegram(
            () =>
                new Promise(resolve => {
                    acknowledge = resolve;
                })
        );
        await vi.advanceTimersByTimeAsync(180_000);
        complete(job.id);
        const firstRun = service.getJobRuns(job.id)[0].id;
        service.stop();
        service['ws'] = { readyState: 1, send: mocks.send, close: vi.fn() } as unknown as NonNullable<(typeof service)['ws']>;
        service['stopped'] = false;
        await service.runJobNow(job.id);
        const secondRun = service.getJobRuns(job.id).find(run => run.id !== firstRun)!;
        acknowledge();
        await vi.advanceTimersByTimeAsync(0);
        expect(secondRun.completedAt).toBeNull();
        expect(service.getJobRuns(job.id).find(run => run.id === firstRun)?.error).toBe('Service stopped before completion was verified');
    });
    it('ignores unrelated turns and never falls back to an older reply for empty output', async () => {
        const job = add();
        await vi.advanceTimersByTimeAsync(180_000);
        service['handleWsMessage']({ type: 'generation_completed', data: { threadId: 'current-thread', source: 'app', assistantMessageId: 'old-reply' } });
        expect(service.getJobRuns(job.id)[0].completedAt).toBeNull();
        mocks.getMessage.mockReturnValueOnce({ threadId: 'current-thread', message: { role: 'assistant', parts: [] } });
        complete(job.id);
        await vi.advanceTimersByTimeAsync(0);
        expect(service.getJobRuns(job.id)[0].error).toBe('Generation completed without a text result');
    });
    it('delivers a reminder whose final answer came through AttemptCompletion', async () => {
        // Discord (SSNQ): runs failed with "without a text result" and nothing reached the channel.
        const job = add('isolated');
        const sent = vi.fn(async () => {});
        service.updateJob(job.id, { payload: { deliverTo: '123' } });
        service.setSendToTelegram(sent);
        await vi.advanceTimersByTimeAsync(180_000);
        const info = service['activeIsolatedGenerations'].get(job.id)!;
        mocks.getMessage.mockReturnValueOnce({
            threadId: info.threadId,
            message: {
                role: 'assistant',
                parts: [{ type: 'tool-AttemptCompletion', state: 'output-available', input: { result: 'Stand up' }, output: { result: 'Stand up' } }],
            },
        });
        complete(job.id);
        await vi.advanceTimersByTimeAsync(0);
        expect(sent).toHaveBeenCalledWith('123', 'Stand up');
        expect(service.getJobRuns(job.id)[0].error).toBe('[Delivery Success]');
    });
    it('a one-shot more than 24.86 days out waits for its due time instead of firing on creation or re-enable', async () => {
        // Node clamps timer delays above 2^31-1 ms to 1 ms; a 33-day reminder used to dispatch immediately.
        const job = add('main', '2026-10-15T16:04:27Z');
        await vi.advanceTimersByTimeAsync(3 * 60_000);
        expect(mocks.send).not.toHaveBeenCalled();
        expect(service.getJob(job.id)?.enabled).toBe(true);
        service.toggleJob(job.id, false);
        service.toggleJob(job.id, true);
        await vi.advanceTimersByTimeAsync(15_000);
        expect(mocks.send).not.toHaveBeenCalled();
        // Hop across the 2^31 ms boundary, still short of the due time.
        await vi.advanceTimersByTimeAsync(30 * 24 * 60 * 60 * 1000);
        expect(mocks.send).not.toHaveBeenCalled();
        await vi.advanceTimersByTimeAsync(3 * 24 * 60 * 60 * 1000);
        expect(mocks.send).toHaveBeenCalledTimes(1);
        expect(service.getJob(job.id)?.enabled).toBe(false);
    });
    it('normalizes a relative one-shot to its original absolute due time', () => {
        const job = add('main', '3m');
        expect(job.schedule).toBe('2026-09-12T16:07:27.000Z');
        vi.setSystemTime(new Date('2026-09-12T16:05:27Z'));
        service['loadAndScheduleAll']();
        expect(service.getJob(job.id)?.schedule).toBe(job.schedule);
    });
    it.each(['无需重复操作，三分钟已到。', '(no output)'])('only the exact no-output sentinel suppresses delivery: %s', async text => {
        const job = add();
        service.updateJob(job.id, { payload: { ...job.payload, deliverTo: 'test-chat' } });
        const deliver = vi.fn(async () => {});
        service['sendToTelegram'] = deliver;
        await vi.advanceTimersByTimeAsync(180_000);
        mocks.getMessage.mockReturnValueOnce({ threadId: 'current-thread', message: { role: 'assistant', parts: [{ type: 'text', text }] } });
        complete(job.id);
        await vi.advanceTimersByTimeAsync(0);
        expect(deliver).toHaveBeenCalledTimes(text === '(no output)' ? 0 : 1);
        expect(service.getJobRuns(job.id)[0].error).toBe(text === '(no output)' ? '[Delivery Skipped] Nothing to report' : '[Delivery Success]');
    });
    it('queues a busy main-thread reminder with an open receipt, without steering or stopping the user turn', async () => {
        mocks.busy = true;
        const job = add();
        await vi.advanceTimersByTimeAsync(180_000);
        expect(mocks.send).not.toHaveBeenCalled();
        expect(service.getJobRuns(job.id)[0].completedAt).toBeNull();
        mocks.busy = false;
        await vi.advanceTimersByTimeAsync(1000);
        expect(mocks.send).toHaveBeenCalledOnce();
        complete(job.id);
        await vi.advanceTimersByTimeAsync(0);
        expect(service.getJobRuns(job.id)[0].result).toBe('Reminder delivered');
    });
    it('deleting a queued reminder never aborts an unrelated user generation', async () => {
        mocks.busy = true;
        const job = add();
        await vi.advanceTimersByTimeAsync(180_000);
        service.removeJob(job.id);
        mocks.busy = false;
        await vi.advanceTimersByTimeAsync(1000);
        expect(mocks.send).not.toHaveBeenCalled();
        expect(service.getJobRuns(job.id)).toHaveLength(1);
        expect(service.getJobRuns(job.id)[0].error).toBe('Job removed while running');
    });
    it('serializes simultaneous reminders in the same thread before the backend busy flag catches up', async () => {
        const first = add();
        const second = add();
        await vi.advanceTimersByTimeAsync(180_000);
        expect(mocks.send).toHaveBeenCalledTimes(1);
        complete(first.id);
        await vi.advanceTimersByTimeAsync(1000);
        expect(mocks.send).toHaveBeenCalledTimes(2);
        complete(second.id);
        await vi.advanceTimersByTimeAsync(0);
        expect(service.getJobRuns(first.id)[0].error).toBeNull();
        expect(service.getJobRuns(second.id)[0].error).toBeNull();
    });
    it('waits for an unavailable socket rather than consuming a reminder without dispatch', async () => {
        Object.defineProperty(service['ws'], 'readyState', { value: 0, configurable: true });
        const job = add();
        await vi.advanceTimersByTimeAsync(180_000);
        expect(mocks.send).not.toHaveBeenCalled();
        expect(service.getJobRuns(job.id)[0].completedAt).toBeNull();
        Object.defineProperty(service['ws'], 'readyState', { value: 1, configurable: true });
        await vi.advanceTimersByTimeAsync(1000);
        expect(mocks.send).toHaveBeenCalledOnce();
        complete(job.id);
        await vi.advanceTimersByTimeAsync(0);
        expect(service.getJobRuns(job.id)[0].result).toBe('Reminder delivered');
    });
    it('marks an interrupted receipt on reload, without re-firing a consumed one-shot', async () => {
        const job = add();
        await vi.advanceTimersByTimeAsync(180_000);
        const restarted = new CronService(1);
        restarted['loadFromFile']();
        expect(restarted.getJob(job.id)?.enabled).toBe(false);
        expect(restarted.getJobRuns(job.id)[0].error).toBe('Backend restarted before completion was verified');
        expect(restarted.getJobRuns(job.id)[0].completedAt).not.toBeNull();
        restarted['loadAndScheduleAll']();
        expect(mocks.send).toHaveBeenCalledOnce();
    });
    it('includes cancellation ownership when an active reminder is explicitly deleted', async () => {
        const job = add();
        await vi.advanceTimersByTimeAsync(180_000);
        const info = service['activeIsolatedGenerations'].get(job.id)!;
        service.removeJob(job.id);
        expect(JSON.parse(mocks.send.mock.calls[1][0]).data).toEqual({
            threadId: info.threadId,
            expectedCronGeneration: { cronRunId: info.runId, cronAttemptId: info.attemptId },
        });
    });
    it('retains a failed receipt when a past-due reminder has no target thread', async () => {
        const job = service.addJob({ name: 'invalid target', scheduleType: 'at', schedule: '2026-09-12T16:00:00Z', executionMode: 'main', payload: {} });
        await vi.advanceTimersByTimeAsync(0);
        expect(service.getJob(job.id)?.enabled).toBe(false);
        expect(service.getJobRuns(job.id)[0].error).toContain('No threadId');
        expect(service.getJobRuns(job.id)[0].completedAt).not.toBeNull();
    });
});
