export type AgentMissionStatus = 'running' | 'blocked' | 'completed' | 'failed';

export type AgentRunStatus = 'queued' | 'running' | 'completed' | 'failed' | 'cancelled';

export type AgentHandoffStatus = 'created' | 'accepted' | 'completed' | 'failed' | 'cancelled';

export type AgentHandoffWriteBack = 'summary' | 'artifact' | 'decision' | 'patch';

// --- Harness types ---

export type SprintStatus = 'pending' | 'active' | 'passed' | 'failed' | 'skipped';

export type ContractStatus = 'draft' | 'agreed' | 'superseded';

export type HarnessRole = 'planner' | 'generator' | 'evaluator';

export type HarnessPhase = 'planning' | 'contracting' | 'generating' | 'evaluating' | 'completed' | 'failed';

export interface SprintCriterion {
    id: string;
    description: string;
    threshold: number;
    weight: number;
    /**
     * Provenance: 'user' = stated by the user in the brief (verbatim, immutable,
     * authoritative for pass/fail); 'planner' = added by the planner agent.
     * Absent on records written before this field existed.
     */
    source?: 'user' | 'planner';
}

export interface NegotiationTurn {
    role: 'generator' | 'evaluator';
    message: string;
    proposedCriteria?: SprintCriterion[];
    timestamp: string;
}

export interface SprintGrade {
    criterionId: string;
    passed: boolean;
    score: number;
    feedback: string;
}

export interface MissionSprintRecord {
    id: string;
    missionId: string;
    sprintNumber: number;
    title: string;
    description: string;
    agentId?: string | null;
    status: SprintStatus;
    createdAt: string;
    updatedAt: string;
}

export interface SprintContractRecord {
    id: string;
    sprintId: string;
    version: number;
    criteria: SprintCriterion[];
    negotiationLog: NegotiationTurn[] | null;
    status: ContractStatus;
    createdAt: string;
    updatedAt: string;
}

export interface SprintEvaluationRecord {
    id: string;
    sprintId: string;
    contractId: string;
    attemptNumber: number;
    generatorRunId: string | null;
    evaluatorRunId: string | null;
    grades: SprintGrade[];
    overallPassed: boolean;
    feedbackSummary: string | null;
    createdAt: string;
    updatedAt: string;
}

export interface HarnessProgressEvent {
    phase: HarnessPhase;
    sprintNumber?: number;
    attemptNumber?: number;
    detail: string;
}

export interface AgentHandoffPacket {
    goal: string;
    context: string[];
    constraints: string[];
    deliverable: string;
    acceptanceCriteria: string[];
    artifactRefs: string[];
    writeBack: AgentHandoffWriteBack;
}

export interface AgentMissionTimelineSummary {
    totalRuns: number;
    completedRuns: number;
    failedRuns: number;
    activeRuns: number;
}

export interface AgentMissionRecord {
    id: string;
    threadId: string;
    rootMessageId: string;
    title: string;
    objective: string;
    status: AgentMissionStatus;
    sharedSummary?: string | null;
    harnessMode?: string | null;
    specArtifactPath?: string | null;
    maxIterations?: number | null;
    currentPhase?: HarnessPhase | null;
    currentSprintId?: string | null;
    createdAt: string;
    updatedAt: string;
}

export interface AgentRunRecord {
    id: string;
    missionId: string;
    taskId: string;
    agentId: string;
    agentName: string;
    parentRunId?: string | null;
    spawnedByHandoffId?: string | null;
    executionMode: string;
    model?: string | null;
    status: AgentRunStatus;
    inputSummary: string;
    outputSummary?: string | null;
    harnessRole?: HarnessRole | null;
    sprintId?: string | null;
    attemptNumber?: number | null;
    createdAt: string;
    updatedAt: string;
}

export interface AgentHandoffRecord {
    id: string;
    missionId: string;
    fromRunId?: string | null;
    toAgentId: string;
    toAgentName: string;
    toRunId?: string | null;
    status: AgentHandoffStatus;
    packet: AgentHandoffPacket;
    resultSummary?: string | null;
    createdAt: string;
    updatedAt: string;
}

export interface AgentMissionWithTimeline extends AgentMissionRecord {
    runs: AgentRunRecord[];
    handoffs: AgentHandoffRecord[];
    summary: AgentMissionTimelineSummary;
    sprints?: MissionSprintRecord[];
    contracts?: SprintContractRecord[];
    evaluations?: SprintEvaluationRecord[];
}

export interface AgentCrewTimeline {
    missions: AgentMissionWithTimeline[];
}

type PartialHandoffPacket = Partial<AgentHandoffPacket> | null | undefined;

function truncateAgentCrewText(value: string, maxLength: number): string {
    if (value.length <= maxLength) {
        return value;
    }

    const truncated = value.slice(0, Math.max(0, maxLength - 1)).trimEnd();
    const lastBreak = Math.max(truncated.lastIndexOf('\n'), truncated.lastIndexOf(' '));
    const cutIndex = lastBreak >= Math.floor(maxLength * 0.6) ? lastBreak : truncated.length;

    return truncated.slice(0, cutIndex).trimEnd() + '…';
}

export function summarizeAgentCrewText(value: string, maxLength = 220): string {
    const normalized = value.replace(/\s+/g, ' ').trim();
    return truncateAgentCrewText(normalized, maxLength);
}

export function summarizeAgentCrewMarkdown(value: string, maxLength = 220): string {
    const normalized = value
        .replace(/\r\n?/g, '\n')
        .split('\n')
        .map(line => line.replace(/[ \t]+$/g, ''))
        .join('\n')
        .replace(/\n{3,}/g, '\n\n')
        .trim();

    return truncateAgentCrewText(normalized, maxLength);
}

export function normalizeAgentHandoffPacket(input: PartialHandoffPacket, fallbackGoal: string, fallbackPrompt: string): AgentHandoffPacket {
    const goal = typeof input?.goal === 'string' && input.goal.trim() ? input.goal.trim() : fallbackGoal.trim() || 'Complete the delegated task.';
    const context = Array.isArray(input?.context) ? input.context.map(item => (typeof item === 'string' ? item.trim() : '')).filter(Boolean) : [];
    const constraints = Array.isArray(input?.constraints) ? input.constraints.map(item => (typeof item === 'string' ? item.trim() : '')).filter(Boolean) : [];
    const deliverable =
        typeof input?.deliverable === 'string' && input.deliverable.trim()
            ? input.deliverable.trim()
            : 'Return a concise summary of the work completed and the important outcomes.';
    const acceptanceCriteria = Array.isArray(input?.acceptanceCriteria)
        ? input.acceptanceCriteria.map(item => (typeof item === 'string' ? item.trim() : '')).filter(Boolean)
        : [];
    const artifactRefs = Array.isArray(input?.artifactRefs)
        ? input.artifactRefs.map(item => (typeof item === 'string' ? item.trim() : '')).filter(Boolean)
        : [];
    const writeBack: AgentHandoffWriteBack =
        input?.writeBack === 'artifact' || input?.writeBack === 'decision' || input?.writeBack === 'patch' || input?.writeBack === 'summary'
            ? input.writeBack
            : 'summary';

    const nextContext = context.length > 0 ? context : [summarizeAgentCrewText(fallbackPrompt, 320)];

    return {
        goal,
        context: nextContext,
        constraints,
        deliverable,
        acceptanceCriteria,
        artifactRefs,
        writeBack,
    };
}

export function buildAgentMissionSummary(runs: AgentRunRecord[]): AgentMissionTimelineSummary {
    let completedRuns = 0;
    let failedRuns = 0;
    let activeRuns = 0;

    for (const run of runs) {
        if (run.status === 'completed') {
            completedRuns += 1;
        } else if (run.status === 'failed' || run.status === 'cancelled') {
            failedRuns += 1;
        } else if (run.status === 'queued' || run.status === 'running') {
            activeRuns += 1;
        }
    }

    return {
        totalRuns: runs.length,
        completedRuns,
        failedRuns,
        activeRuns,
    };
}
