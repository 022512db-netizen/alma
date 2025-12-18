// Skill type definitions matching backend

export interface Skill {
    id: string;
    name: string;
    description: string;
    license?: string;
    allowedTools?: string[];
    metadata?: Record<string, unknown>;
    content: string;
    fullContent: string;
    path: string;
    source: 'personal' | 'project';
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
