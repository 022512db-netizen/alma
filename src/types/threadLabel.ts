// Preset colors for labels
export const LABEL_COLORS = [
    '#ef4444', // red
    '#f97316', // orange
    '#eab308', // yellow
    '#22c55e', // green
    '#14b8a6', // teal
    '#3b82f6', // blue
    '#8b5cf6', // purple
    '#ec4899', // pink
    '#6b7280', // gray
] as const;

export type LabelColor = (typeof LABEL_COLORS)[number];

export interface ThreadLabel {
    id: string;
    name: string;
    color: string;
    sortOrder: number;
    createdAt: string;
    updatedAt: string;
}

export interface CreateThreadLabelInput {
    name: string;
    color: string;
}

export interface UpdateThreadLabelInput {
    name?: string;
    color?: string;
    sortOrder?: number;
}
