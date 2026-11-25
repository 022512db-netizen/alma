/**
 * The words of a phone notification for an agent that needs the user.
 *
 * The title names the tab the way the phone's list does, then what the
 * agent is on (its terminal title); the body says what happened. A
 * terminal title that only names the agent ("Claude Code", "π - folder")
 * is no task and is left out. That title is the session's first ask, so
 * when the latest turn has been named (turn-title.ts) that name is the whole
 * title, and the tab moves to the body.
 */

export interface AlertSnapshot {
    workspaces?: { workspace_id: string; label?: string | null }[];
    tabs?: { tab_id: string; label?: string | null; number?: number }[];
}

export interface AlertFacts {
    tab_id: string;
    workspace_id: string;
    agent: string;
    /** The pane's terminal title. */
    title: string;
}

/** `what` is what happened: "Finished", a question, "Needs your input". */
export function alertText(change: AlertFacts, snap: AlertSnapshot | null, what: string, turnTitle?: string | null): { title: string; body: string } {
    const agent = change.agent ? change.agent.charAt(0).toUpperCase() + change.agent.slice(1) : 'Agent';
    const tab = snap?.tabs?.find(t => t.tab_id === change.tab_id);
    const tabName = tab ? tab.label || `Tab ${tab.number ?? ''}`.trim() : '';
    const workspace = snap?.workspaces?.find(w => w.workspace_id === change.workspace_id)?.label || '';
    if (turnTitle) return { title: turnTitle, body: [what, tabName, workspace].filter(Boolean).join(' · ') };
    const task = taskOf(change.agent, change.title);
    const title = [tabName || workspace || agent, task].filter(Boolean).join(' · ');
    // The space only when the tab didn't stand in for it.
    const body = [what, tabName ? workspace : ''].filter(Boolean).join(' · ');
    return { title, body };
}

function taskOf(agent: string, title: string): string {
    const t = title.trim();
    if (!t) return '';
    if (agent === 'claude' && t === 'Claude Code') return '';
    if ((agent === 'pi' || agent === 'omp') && (t === 'π' || t.startsWith('π - '))) return '';
    if (agent === 'codex' && t.toLowerCase() === 'codex') return '';
    return t;
}
