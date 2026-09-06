import { afterEach, describe, expect, it } from 'vitest';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { claimPlanOwnership, getSnapshot, getSnapshotForThread, setPlan } from './plan-weave';

const roots: string[] = [];

function tempRoot(): string {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-plan-owner-'));
    roots.push(root);
    return root;
}

function examplePlan() {
    return {
        title: 'Thread-scoped plan',
        goal: 'Stay in one thread',
        tasks: [{ id: 'T1', title: 'Task', blocks: [{ id: 'B1', type: 'implementation', title: 'Build', instructions: 'Build it' }] }],
    };
}

afterEach(() => {
    for (const root of roots.splice(0)) fs.rmSync(root, { recursive: true, force: true });
});

describe('Plan Weave thread ownership', () => {
    it('shows a new plan only in the thread that created it', () => {
        const root = tempRoot();
        setPlan(root, examplePlan(), { ownerThreadId: 'thread-a' });

        expect(getSnapshotForThread(root, 'thread-a').exists).toBe(true);
        expect(getSnapshotForThread(root, 'thread-b')).toMatchObject({ exists: false, progress: { done: 0, total: 0 } });
        expect(getSnapshot(root).ownerThreadId).toBe('thread-a');
    });

    it('ignores a forged owner in authored plan JSON', () => {
        const root = tempRoot();
        setPlan(root, { ...examplePlan(), ownerThreadId: 'thread-b' }, { ownerThreadId: 'thread-a' });
        expect(getSnapshot(root).ownerThreadId).toBe('thread-a');
    });

    it('claims a legacy plan on mutation and rejects sibling ownership', () => {
        const root = tempRoot();
        setPlan(root, examplePlan());
        expect(getSnapshotForThread(root, 'thread-a').exists).toBe(false);

        claimPlanOwnership(root, 'thread-a');
        expect(getSnapshotForThread(root, 'thread-a').exists).toBe(true);
        expect(() => claimPlanOwnership(root, 'thread-b')).toThrow('belongs to another thread');
    });
});
