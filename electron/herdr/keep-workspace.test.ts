import { describe, expect, it } from 'vitest';
import { keepWorkspaceParams } from './keep-workspace';

const snap = {
    tabs: [
        { tab_id: 't1', workspace_id: 'w1' },
        { tab_id: 't2', workspace_id: 'w1' },
        { tab_id: 't3', workspace_id: 'w2' },
    ],
    panes: [
        { pane_id: 'p1', tab_id: 't1', workspace_id: 'w1' },
        { pane_id: 'p2', tab_id: 't2', workspace_id: 'w1' },
        { pane_id: 'p3', tab_id: 't3', workspace_id: 'w2' },
        { pane_id: 'p4', tab_id: 't3', workspace_id: 'w2' },
    ],
};

describe('keepWorkspaceParams', () => {
    it('leaves a workspace with another tab alone', () => {
        expect(keepWorkspaceParams(snap, 't1', '/code/app')).toBeNull();
    });

    it("opens a terminal in the workspace's folder before its last tab closes", () => {
        expect(keepWorkspaceParams(snap, 't3', '/code/site')).toEqual({ workspace_id: 'w2', focus: false, cwd: '/code/site' });
    });

    it('opens it with no folder when the workspace has none', () => {
        expect(keepWorkspaceParams(snap, 't3', null)).toEqual({ workspace_id: 'w2', focus: false });
    });

    it('finds the workspace from the panes when the tab list lacks it', () => {
        expect(keepWorkspaceParams({ panes: [{ tab_id: 't9', workspace_id: 'w9' }] }, 't9', null)).toEqual({ workspace_id: 'w9', focus: false });
    });

    it('does nothing for an unknown tab or snapshot', () => {
        expect(keepWorkspaceParams(snap, 'nope', null)).toBeNull();
        expect(keepWorkspaceParams(null, 't1', null)).toBeNull();
    });
});
