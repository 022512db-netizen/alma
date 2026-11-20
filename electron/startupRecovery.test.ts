import { describe, expect, it, vi } from 'vitest';
import { keepGeneratingAcrossShutdown, resumeSubagentsVisibly, shouldResumeAfterRestart, startRecoveryTurn } from './startupRecovery';

const now = Date.UTC(2026, 9, 27, 12);
const min = 60 * 1000;
const doneTool = { type: 'tool-Bash', state: 'output-available', input: { command: 'ls' }, output: 'ok' };
const cutTool = { type: 'tool-Bash', state: 'output-error', errorText: 'Interrupted (app restarted)' };

describe('shouldResumeAfterRestart', () => {
    it('resumes a turn killed between steps, after every tool call had finished', () => {
        const lastMessage = { role: 'assistant', parts: [{ type: 'text', text: 'Running tests' }, doneTool] };
        expect(shouldResumeAfterRestart({ wasGenerating: true, updatedAtMs: now - 5 * min, nowMs: now, lastMessage })).toBe(true);
    });

    it('resumes a turn killed while text was streaming, or before the first response arrived', () => {
        expect(
            shouldResumeAfterRestart({
                wasGenerating: true,
                updatedAtMs: now - min,
                nowMs: now,
                lastMessage: { role: 'assistant', parts: [{ type: 'text', text: 'Let me' }] },
            })
        ).toBe(true);
        expect(
            shouldResumeAfterRestart({
                wasGenerating: true,
                updatedAtMs: now - min,
                nowMs: now,
                lastMessage: { role: 'user', parts: [{ type: 'text', text: 'fix it' }] },
            })
        ).toBe(true);
    });

    it('still resumes an interrupted tool call on a thread no longer flagged generating', () => {
        const lastMessage = { role: 'assistant', parts: [cutTool] };
        expect(shouldResumeAfterRestart({ wasGenerating: false, updatedAtMs: now - 10 * min, nowMs: now, lastMessage })).toBe(true);
        expect(shouldResumeAfterRestart({ wasGenerating: false, updatedAtMs: now - 40 * min, nowMs: now, lastMessage })).toBe(false);
    });

    it('leaves finished turns and long-dead generations alone', () => {
        const finished = { role: 'assistant', parts: [doneTool, { type: 'text', text: 'Done.' }] };
        expect(shouldResumeAfterRestart({ wasGenerating: false, updatedAtMs: now - min, nowMs: now, lastMessage: finished })).toBe(false);
        expect(shouldResumeAfterRestart({ wasGenerating: true, updatedAtMs: now - 3 * 60 * min, nowMs: now, lastMessage: finished })).toBe(false);
        expect(shouldResumeAfterRestart({ wasGenerating: true, updatedAtMs: now - min, nowMs: now, lastMessage: null })).toBe(false);
    });
});

describe('a quit mid-turn (update relaunch)', () => {
    // The database as startup recovery sees it, and the server's running turns.
    function harness() {
        const rows = new Map<string, { isGenerating: boolean; updatedAtMs: number }>();
        const active = new Set<string>();
        const setGenerating = (id: string, v: boolean) => rows.set(id, { isGenerating: v, updatedAtMs: now - min });
        const send = (id: string) => {
            active.add(id);
            setGenerating(id, true);
        };
        // An aborted turn's finalize (finalizeTurn / finalizeTurnError): isGenerating:false.
        const finalize = (id: string) => {
            active.delete(id);
            setGenerating(id, false);
        };
        const lastMessage = { role: 'assistant', parts: [{ type: 'text', text: 'Running tests' }, doneTool] };
        const resumes = (id: string) => {
            const r = rows.get(id)!;
            return shouldResumeAfterRestart({ wasGenerating: r.isGenerating, updatedAtMs: r.updatedAtMs, nowMs: now, lastMessage });
        };
        return { active, send, finalize, setGenerating, resumes };
    }

    it('leaves a turn the shutdown aborted resumable on the next start', () => {
        const h = harness();
        h.send('t1');
        // stop(): take the running turns, abort them, their finalizers clear the flag…
        const interrupted = [...h.active];
        for (const id of interrupted) h.finalize(id);
        expect(h.resumes('t1')).toBe(false); // what every update did before the fix
        // …and the flag is set back before the database closes.
        expect(keepGeneratingAcrossShutdown(interrupted, id => h.setGenerating(id, true))).toBe(1);
        expect(h.resumes('t1')).toBe(true);
    });

    it('does not resume a turn the user stopped before quitting', () => {
        const h = harness();
        h.send('t1');
        h.send('t2');
        h.finalize('t2'); // Stop button: stopGeneration clears it and drops it from activeGenerations
        const interrupted = [...h.active];
        for (const id of interrupted) h.finalize(id);
        keepGeneratingAcrossShutdown(interrupted, id => h.setGenerating(id, true));
        expect(h.resumes('t1')).toBe(true);
        expect(h.resumes('t2')).toBe(false);
    });

    it('keeps going when one write fails (the database is closing)', () => {
        const set = vi.fn((id: string) => {
            if (id === 'bad') throw new Error('database connection is not open');
        });
        const err = vi.spyOn(console, 'error').mockImplementation(() => {});
        expect(keepGeneratingAcrossShutdown(['bad', 'ok', 'ok'], set)).toBe(1);
        expect(set).toHaveBeenCalledWith('ok');
        err.mockRestore();
    });
});

describe('startRecoveryTurn', () => {
    it('starts the turn in-process with the recovery text, on the thread model or the fallback', async () => {
        const startTurn = vi.fn(async () => {});
        const resolveModel = vi.fn(async (_id: string, preferred?: string) => preferred ?? 'openai:gpt-fallback');
        expect(await startRecoveryTurn({ id: 't1', model: 'anthropic:claude' }, 'continue', { isBusy: () => false, resolveModel, startTurn })).toBe('started');
        expect(startTurn).toHaveBeenCalledWith('t1', 'anthropic:claude', { role: 'user', parts: [{ type: 'text', text: 'continue' }] });
        expect(await startRecoveryTurn({ id: 't2' }, 'continue', { isBusy: () => false, resolveModel, startTurn })).toBe('started');
        expect(startTurn).toHaveBeenLastCalledWith('t2', 'openai:gpt-fallback', expect.anything());
    });

    it('leaves a thread the user already took over, and one with no usable model', async () => {
        const startTurn = vi.fn(async () => {});
        expect(await startRecoveryTurn({ id: 't1' }, 'x', { isBusy: () => true, resolveModel: async () => 'm', startTurn })).toBe('busy');
        expect(await startRecoveryTurn({ id: 't1' }, 'x', { isBusy: () => false, resolveModel: async () => undefined, startTurn })).toBe('no-model');
        expect(startTurn).not.toHaveBeenCalled();
    });

    it('does not let a failing turn escape as an unhandled rejection', async () => {
        const err = vi.spyOn(console, 'error').mockImplementation(() => {});
        const startTurn = vi.fn(() => Promise.reject(new Error('provider down')));
        expect(await startRecoveryTurn({ id: 't1' }, 'x', { isBusy: () => false, resolveModel: async () => 'm', startTurn })).toBe('started');
        await new Promise(r => setTimeout(r, 0));
        expect(err).toHaveBeenCalled();
        err.mockRestore();
    });
});

describe('resumeSubagentsVisibly (Discord: Lifesign — "an agent still running" with no status and no way to stop it)', () => {
    it('shows the thread as working while its interrupted subagents resume, and lets go of it after', async () => {
        const controllers = new Map<string, AbortController>();
        const markWorking = vi.fn();
        let seenWhileRunning: AbortController | undefined;
        const out = await resumeSubagentsVisibly('t1', controllers, {
            hasInterruptedSubagents: () => true,
            markWorking,
            resume: async (id, signal) => {
                seenWhileRunning = controllers.get(id);
                expect(signal.aborted).toBe(false);
                return ['task-a', 'task-b'];
            },
        });
        expect(out).toEqual({ resumed: ['task-a', 'task-b'], stopped: false });
        expect(markWorking).toHaveBeenCalledWith('t1');
        expect(seenWhileRunning).toBeInstanceOf(AbortController);
        expect(controllers.has('t1')).toBe(false);
    });

    it('does nothing for a thread with no interrupted subagents', async () => {
        const controllers = new Map<string, AbortController>();
        const markWorking = vi.fn();
        const resume = vi.fn(async () => []);
        expect(await resumeSubagentsVisibly('t1', controllers, { hasInterruptedSubagents: () => false, markWorking, resume })).toEqual({
            resumed: [],
            stopped: false,
        });
        expect(markWorking).not.toHaveBeenCalled();
        expect(resume).not.toHaveBeenCalled();
    });

    it('reports a Stop: the controller Stop aborts is the one the running agent was given', async () => {
        const controllers = new Map<string, AbortController>();
        const out = await resumeSubagentsVisibly('t1', controllers, {
            hasInterruptedSubagents: () => true,
            markWorking: () => {},
            resume: (id, signal) =>
                new Promise(resolve => {
                    signal.addEventListener('abort', () => resolve([]));
                    // What stopGeneration does for a thread no generation holds.
                    const c = controllers.get(id)!;
                    controllers.delete(id);
                    c.abort();
                }),
        });
        expect(out).toEqual({ resumed: [], stopped: true });
    });

    it('lets go of the controller when the resume throws', async () => {
        const controllers = new Map<string, AbortController>();
        await expect(
            resumeSubagentsVisibly('t1', controllers, {
                hasInterruptedSubagents: () => true,
                markWorking: () => {},
                resume: async () => {
                    throw new Error('boom');
                },
            })
        ).rejects.toThrow('boom');
        expect(controllers.size).toBe(0);
    });
});
