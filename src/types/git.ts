// Git types for frontend

export type GitFileStatus = 'modified' | 'added' | 'deleted' | 'renamed' | 'copied' | 'untracked' | 'ignored' | 'conflicted';

export interface GitFileChange {
    path: string;
    status: GitFileStatus;
    staged: boolean;
    originalPath?: string; // For renames
}

export interface GitStatus {
    isGitRepo: boolean;
    branch: string | null;
    upstream: string | null;
    ahead: number;
    behind: number;
    staged: GitFileChange[];
    unstaged: GitFileChange[];
    conflicted: GitFileChange[];
}

export interface GitCommit {
    hash: string;
    shortHash: string;
    message: string;
    author: string;
    authorEmail: string;
    date: string;
    parentHashes: string[];
}

export interface GitCommitDetail {
    hash: string;
    shortHash: string;
    message: string;
    body: string; // Full commit body (multi-line message)
    author: string;
    authorEmail: string;
    date: string;
    parentHashes: string[];
    diff: string;
    stats: {
        filesChanged: number;
        additions: number;
        deletions: number;
    };
}

export interface GitBranch {
    name: string;
    current: boolean;
    remote: boolean;
    upstream?: string;
}

export interface GitStash {
    index: number;
    message: string;
    date: string;
}

export interface GitRemote {
    name: string;
    fetchUrl: string;
    pushUrl: string;
}

// UI helper types
export interface GitStatusWithUI extends GitStatus {
    hasChanges: boolean;
    totalChanges: number;
}

export function enhanceGitStatus(status: GitStatus): GitStatusWithUI {
    const totalChanges = status.staged.length + status.unstaged.length + status.conflicted.length;
    return {
        ...status,
        hasChanges: totalChanges > 0,
        totalChanges,
    };
}

// Status display helpers
export const statusLabels: Record<GitFileStatus, string> = {
    modified: 'Modified',
    added: 'Added',
    deleted: 'Deleted',
    renamed: 'Renamed',
    copied: 'Copied',
    untracked: 'Untracked',
    ignored: 'Ignored',
    conflicted: 'Conflicted',
};

export const statusColors: Record<GitFileStatus, string> = {
    modified: 'text-yellow-500',
    added: 'text-green-500',
    deleted: 'text-red-500',
    renamed: 'text-blue-500',
    copied: 'text-blue-500',
    untracked: 'text-gray-400',
    ignored: 'text-gray-500',
    conflicted: 'text-orange-500',
};

export const statusIcons: Record<GitFileStatus, string> = {
    modified: 'M',
    added: 'A',
    deleted: 'D',
    renamed: 'R',
    copied: 'C',
    untracked: '?',
    ignored: '!',
    conflicted: 'U',
};
