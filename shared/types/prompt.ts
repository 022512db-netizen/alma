export interface Prompt {
    id: string;
    name: string;
    content: string;
    sortOrder: number;
    createdAt: string;
    updatedAt: string;
}

export interface CreatePromptInput {
    name: string;
    content: string;
}

export interface UpdatePromptInput {
    name?: string;
    content?: string;
    sortOrder?: number;
}
