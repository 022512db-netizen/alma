// Skill type definitions matching backend

export type SkillSource = 'personal' | 'project' | 'claude-code' | 'codex' | 'agents' | 'marketplace' | 'bundled';

export interface Skill {
    id: string;
    name: string;
    description: string;
    license?: string;
    allowedTools?: string[];
    alwaysInject?: boolean;
    metadata?: Record<string, unknown>;
    content: string;
    fullContent: string;
    path: string;
    source: SkillSource;
    enabled: boolean;
    sortOrder: number;
    updatedAt: string;
}

export interface UpdateSkillInput {
    enabled?: boolean;
    sortOrder?: number;
}

export interface SkillsResponse {
    skills: Skill[];
}

export interface SkillsPathResponse {
    personalPath: string;
}
