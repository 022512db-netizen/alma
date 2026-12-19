// The Task call's handoff packet is told to the agent that runs it (Discord:
// jujuxia, #786). It was saved for the crew timeline only: a goal, a
// constraint or an acceptance check given there never reached the model, so
// the agent worked without them. server-go/internal/turns/task_handoff.go
// writes the same text.

export interface TaskHandoffLike {
    goal?: unknown;
    context?: unknown;
    constraints?: unknown;
    deliverable?: unknown;
    acceptanceCriteria?: unknown;
    artifactRefs?: unknown;
    writeBack?: unknown;
}

const line = (v: unknown): string => (typeof v === 'string' ? v.trim() : '');

const list = (v: unknown): string[] => {
    let a = v;
    if (typeof a === 'string') {
        const s = a.trim();
        if (s.startsWith('[')) {
            try {
                a = JSON.parse(s);
            } catch {
                a = [s];
            }
        } else {
            a = s ? [s] : [];
        }
    }
    if (!Array.isArray(a)) return [];
    return a.map(line).filter(Boolean);
};

/** The handoff as the agent reads it, or '' when it says nothing. */
export function taskHandoffText(handoff: TaskHandoffLike | null | undefined): string {
    if (!handoff || typeof handoff !== 'object') return '';
    const out: string[] = [];
    const one = (label: string, v: unknown) => {
        const s = line(v);
        if (s) out.push(`${label}: ${s}`);
    };
    const many = (label: string, v: unknown) => {
        const a = list(v);
        if (a.length) out.push(`${label}:\n${a.map(s => `- ${s}`).join('\n')}`);
    };
    one('Goal', handoff.goal);
    many('Context', handoff.context);
    many('Constraints', handoff.constraints);
    one('Deliverable', handoff.deliverable);
    many('Acceptance criteria', handoff.acceptanceCriteria);
    many('Artifacts to inspect', handoff.artifactRefs);
    one('Write back as', handoff.writeBack);
    if (!out.length) return '';
    return `<handoff>\n${out.join('\n')}\n</handoff>`;
}

/** prompt with the handoff after it, as the agent runs it. */
export function taskPromptWithHandoff(prompt: string, handoff: TaskHandoffLike | null | undefined): string {
    const h = taskHandoffText(handoff);
    if (!h) return prompt;
    return prompt.trim() ? `${prompt}\n\n${h}` : h;
}
