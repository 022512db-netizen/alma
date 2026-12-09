import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, describe, expect, it } from 'vitest';
import { GoLeadProxy, LeadGoError } from './goProxy';

const dirs: string[] = [];
afterEach(() => {
    for (const d of dirs.splice(0)) fs.rmSync(d, { recursive: true, force: true });
});

function store(leads: Record<string, { active: boolean }>): string {
    const d = fs.mkdtempSync(path.join(os.tmpdir(), 'lead-go-'));
    dirs.push(d);
    const f = path.join(d, 'leads.json');
    fs.writeFileSync(f, JSON.stringify({ leads }));
    return f;
}

describe('GoLeadProxy (G159)', () => {
    it('reads which chats lead from Go’s store, again when it changes', () => {
        const f = store({ 'alma:t1': { active: true }, 'alma:t2': { active: false } });
        const p = new GoLeadProxy(f, async () => ({}));
        expect(p.isLeadThread('t1')).toBe(true);
        expect(p.isLeadThread('t2')).toBe(false);
        fs.writeFileSync(f, JSON.stringify({ leads: { 'alma:t2': { active: true } } }));
        const later = new Date(Date.now() + 5000);
        fs.utimesSync(f, later, later);
        expect(p.isLeadThread('t1')).toBe(false);
        expect(p.isLeadThread('t2')).toBe(true);
        expect(new GoLeadProxy(path.join(path.dirname(f), 'none.json'), async () => ({})).isLeadThread('t1')).toBe(false);
    });

    it('a lead started here is one, and asked after its start', async () => {
        const f = store({});
        const ops: string[] = [];
        let release!: () => void;
        const gate = new Promise<void>(r => (release = r));
        const p = new GoLeadProxy(f, async b => {
            ops.push(String(b.op));
            if (b.op === 'start') {
                await gate;
                return { value: { ref: 'alma:t9' } };
            }
            if (b.op === 'context') return { value: 'You lead.' };
            return { value: true };
        });
        expect(p.startLead({ ref: 'alma:t9', goal: 'ship it', title: 'Ship' })).toEqual({ ref: 'alma:t9', title: 'Ship' });
        expect(p.isLeadThread('t9')).toBe(true);
        const ctx = p.contextFor('t9');
        const told = p.tell('alma:t9', 'hi');
        await new Promise(r => setTimeout(r, 10));
        expect(ops).toEqual(['start']);
        release();
        expect(await ctx).toBe('You lead.');
        expect(await told).toBe(true);
        expect(ops).toEqual(['start', 'context', 'tell']);
        expect(await p.contextFor('other')).toBeNull();
    });

    it('Go’s errors come back with their status', async () => {
        const p = new GoLeadProxy(store({}), async () => ({ error: { status: 404, message: 'Thread not found' } }));
        const err = await p.leadSpawn({ lead: 'alma:x' }).catch(e => e);
        expect(err).toBeInstanceOf(LeadGoError);
        expect(err.status).toBe(404);
        expect(err.message).toBe('Thread not found');
        // A failed start leaves the chat alone.
        p.startLead({ ref: 'alma:y', goal: 'g' });
        await new Promise(r => setTimeout(r, 10));
        expect(p.isLeadThread('y')).toBe(false);
    });

    it('legion’s status is the last answer', async () => {
        const st = { children: [{ ref: 'alma:c', n: 1, title: 'C', state: 'working', lastReply: null }] };
        const p = new GoLeadProxy(store({}), async () => ({ value: st }));
        expect(p.leadStatus('alma:l')).toBeNull();
        await new Promise(r => setTimeout(r, 10));
        expect(p.leadStatus('alma:l')).toEqual(st);
    });
});
