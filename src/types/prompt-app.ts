import type { ReasoningEffort } from '@/components/ReasoningEffortAction';
import type { ExtendedToolSelectionMode } from '@/constants/tools';

export type PlaceholderType = 'text' | 'textarea' | 'select' | 'image' | 'file' | 'checkbox' | 'number' | 'date';

export interface PlaceholderConfig {
    id: string;
    name: string;
    type: PlaceholderType;
    label: string;
    required: boolean;
    defaultValue?: string | boolean | number;
    placeholder?: string;
    options?: string[];
    accept?: string;
    multiple?: boolean;
    min?: number;
    max?: number;
}

export interface PromptApp {
    id: string;
    name: string;
    description?: string | null;
    icon?: string | null;
    promptTemplate: string;
    placeholders: PlaceholderConfig[];
    model?: string | null;
    tools?: ExtendedToolSelectionMode | null;
    reasoningEffort?: ReasoningEffort | null;
    expectsImageResult?: boolean;
    isIncognito?: boolean;
    enabled: boolean;
    shortcut?: string | null;
    windowWidth?: number | null;
    windowHeight?: number | null;
    fontSize?: number | null;
    sortOrder: number;
    createdAt: string;
    updatedAt: string;
}

export interface PromptAppExecution {
    id: string;
    promptAppId: string;
    threadId?: string | null;
    inputValues: Record<string, unknown>;
    generatedPrompt: string;
    attachmentCount: number;
    createdAt: string;
}

export interface CreatePromptAppInput {
    name: string;
    description?: string;
    icon?: string;
    promptTemplate: string;
    placeholders?: PlaceholderConfig[];
    model?: string;
    tools?: ExtendedToolSelectionMode;
    reasoningEffort?: ReasoningEffort;
    expectsImageResult?: boolean;
    isIncognito?: boolean;
    enabled?: boolean;
    shortcut?: string;
    fontSize?: number;
}

export interface UpdatePromptAppInput {
    name?: string;
    description?: string | null;
    icon?: string | null;
    promptTemplate?: string;
    placeholders?: PlaceholderConfig[];
    model?: string | null;
    tools?: ExtendedToolSelectionMode | null;
    reasoningEffort?: ReasoningEffort | null;
    expectsImageResult?: boolean;
    isIncognito?: boolean;
    enabled?: boolean;
    shortcut?: string | null;
    windowWidth?: number | null;
    windowHeight?: number | null;
    fontSize?: number | null;
    sortOrder?: number;
}

export interface ExecutePromptAppInput {
    inputValues: Record<string, unknown>;
    attachmentCount?: number;
}

export interface ExecutePromptAppResult {
    execution: PromptAppExecution;
    thread: {
        id: string;
        title: string;
    };
    generatedPrompt: string;
}
