/**
 * GitHub-related types for the frontend
 */

export interface GitHubStatus {
    isInstalled: boolean;
    isAuthenticated: boolean;
    username?: string;
    error?: string;
}

export interface PRInfo {
    number: number;
    url: string;
    title: string;
    body: string;
    state: 'OPEN' | 'MERGED' | 'CLOSED';
    isDraft: boolean;
    mergeable: 'MERGEABLE' | 'CONFLICTING' | 'UNKNOWN';
    headRefName: string;
    baseRefName: string;
    additions: number;
    deletions: number;
    changedFiles: number;
    reviewDecision?: 'APPROVED' | 'CHANGES_REQUESTED' | 'REVIEW_REQUIRED' | null;
    checksStatus?: 'PENDING' | 'SUCCESS' | 'FAILURE' | null;
}

export interface CreatePRInput {
    title: string;
    body?: string;
    baseBranch?: string;
    draft?: boolean;
}

export interface MergePRInput {
    method?: 'merge' | 'squash' | 'rebase';
}

export interface ConflictedFile {
    path: string;
    oursContent: string;
    theirsContent: string;
    baseContent?: string;
    conflictMarkers: string;
}

export interface ConflictResolutionResult {
    filePath: string;
    resolvedContent: string;
    explanation: string;
    confidence: 'high' | 'medium' | 'low';
}

export interface RebaseStatus {
    inProgress: boolean;
    hasConflicts?: boolean;
    progress?: {
        current: number;
        total: number;
    };
}

export interface RebaseResult {
    success: boolean;
    hasConflicts: boolean;
}

export type WorktreeCleanupAction = 'keep' | 'delete' | 'archive';
