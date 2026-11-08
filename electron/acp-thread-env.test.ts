import { afterAll, describe, expect, it } from 'vitest';
import { existsSync, mkdtempSync, readFileSync, rmSync, statSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { ACP_TURN_FILE_ENV, acpThreadEnv, acpTurnFilePath, removeAcpTurnFile, turnStateFor, writeAcpTurnState } from './acp-thread-env';

const dir = mkdtempSync(path.join(os.tmpdir(), 'alma-acp-turn-test-'));
afterAll(() => rmSync(dir, { recursive: true, force: true }));

describe('acpThreadEnv', () => {
    it("puts the thread, the turn file and Alma's API into the agent's spawn env", () => {
        expect(acpThreadEnv('t-1', '/x/turn.json', '23005')).toEqual({
            ALMA_THREAD_ID: 't-1',
            [ACP_TURN_FILE_ENV]: '/x/turn.json',
            ALMA_API_URL: 'http://localhost:23005',
        });
    });

    it('leaves ALMA_API_URL out when the port is unknown', () => {
        expect(acpThreadEnv('t-1', '/x/turn.json', undefined)).not.toHaveProperty('ALMA_API_URL');
    });
});

describe('acpTurnFilePath', () => {
    it('one file per session key, a safe name whatever the ids hold', () => {
        const a = acpTurnFilePath('thread/../../etc:codex', dir);
        const b = acpTurnFilePath('other:codex', dir);
        expect(path.dirname(a)).toBe(dir);
        expect(path.basename(a)).toMatch(/^[0-9a-f]{32}\.json$/);
        expect(a).not.toBe(b);
        expect(acpTurnFilePath('thread/../../etc:codex', dir)).toBe(a);
    });
});

describe('the turn file', () => {
    it('is written whole, private, and rewritten per turn', () => {
        const file = acpTurnFilePath('t-1:codex', path.join(dir, 'nested'));
        expect(writeAcpTurnState(file, { threadId: 't-1', messageId: 'm-1' })).toBe(true);
        expect(JSON.parse(readFileSync(file, 'utf8'))).toEqual({ threadId: 't-1', messageId: 'm-1' });
        if (process.platform !== 'win32') expect(statSync(file).mode & 0o777).toBe(0o600);
        writeAcpTurnState(file, { threadId: 't-1' });
        expect(JSON.parse(readFileSync(file, 'utf8'))).toEqual({ threadId: 't-1' });
        removeAcpTurnFile(file);
        expect(existsSync(file)).toBe(false);
        expect(() => removeAcpTurnFile(file)).not.toThrow();
        expect(() => removeAcpTurnFile(undefined)).not.toThrow();
    });

    it('a write that cannot happen is false, not a throw', () => {
        expect(writeAcpTurnState('/dev/null/no/turn.json', { threadId: 't' })).toBe(false);
    });
});

describe('turnStateFor', () => {
    it("takes the message id of this thread's turn", () => {
        expect(turnStateFor('t-1', { threadId: 't-1', messageId: 'm-1' })).toEqual({ threadId: 't-1', messageId: 'm-1' });
    });

    it("never another thread's", () => {
        expect(turnStateFor('t-1', { threadId: 't-2', messageId: 'm-2' })).toEqual({ threadId: 't-1' });
    });

    it('no context, no message id', () => {
        expect(turnStateFor('t-1', undefined)).toEqual({ threadId: 't-1' });
        expect(turnStateFor('t-1', { threadId: 't-1' })).toEqual({ threadId: 't-1' });
    });
});
