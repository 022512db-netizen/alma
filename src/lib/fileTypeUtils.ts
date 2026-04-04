// File type categories for preview routing
export type FilePreviewType = 'text' | 'image' | 'pdf' | 'docx' | 'excel' | 'pptx' | 'zip' | 'video' | 'audio' | 'unsupported';

export interface FileTypeInfo {
    type: FilePreviewType;
    mimeType: string;
    extension: string;
}

const IMAGE_EXTENSIONS = new Set(['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg', 'ico', 'bmp', 'avif']);

const VIDEO_EXTENSIONS = new Set(['mp4', 'webm', 'mov', 'avi', 'mkv', 'm4v', 'ogv']);

const AUDIO_EXTENSIONS = new Set(['mp3', 'wav', 'ogg', 'flac', 'aac', 'm4a', 'wma', 'aiff', 'opus']);

const TEXT_EXTENSIONS = new Set([
    'ts',
    'tsx',
    'js',
    'jsx',
    'json',
    'html',
    'css',
    'scss',
    'less',
    'md',
    'mdx',
    'py',
    'rb',
    'go',
    'rs',
    'java',
    'kt',
    'swift',
    'c',
    'cpp',
    'h',
    'hpp',
    'cs',
    'php',
    'sql',
    'sh',
    'bash',
    'zsh',
    'yaml',
    'yml',
    'toml',
    'xml',
    'vue',
    'svelte',
    'txt',
    'log',
    'env',
    'gitignore',
    'dockerfile',
    'makefile',
    'ini',
    'conf',
    'cfg',
]);

const IMAGE_MIME_TYPES: Record<string, string> = {
    png: 'image/png',
    jpg: 'image/jpeg',
    jpeg: 'image/jpeg',
    gif: 'image/gif',
    webp: 'image/webp',
    svg: 'image/svg+xml',
    ico: 'image/x-icon',
    bmp: 'image/bmp',
    avif: 'image/avif',
};

const VIDEO_MIME_TYPES: Record<string, string> = {
    mp4: 'video/mp4',
    webm: 'video/webm',
    mov: 'video/quicktime',
    avi: 'video/x-msvideo',
    mkv: 'video/x-matroska',
    m4v: 'video/x-m4v',
    ogv: 'video/ogg',
};

const AUDIO_MIME_TYPES: Record<string, string> = {
    mp3: 'audio/mpeg',
    wav: 'audio/wav',
    ogg: 'audio/ogg',
    flac: 'audio/flac',
    aac: 'audio/aac',
    m4a: 'audio/mp4',
    wma: 'audio/x-ms-wma',
    aiff: 'audio/aiff',
    opus: 'audio/opus',
};

export function getFileTypeInfo(filePath: string): FileTypeInfo {
    const ext = filePath.split('.').pop()?.toLowerCase() || '';

    if (IMAGE_EXTENSIONS.has(ext)) {
        return {
            type: 'image',
            mimeType: IMAGE_MIME_TYPES[ext] || 'application/octet-stream',
            extension: ext,
        };
    }

    if (ext === 'pdf') {
        return {
            type: 'pdf',
            mimeType: 'application/pdf',
            extension: ext,
        };
    }

    if (ext === 'docx') {
        return {
            type: 'docx',
            mimeType: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
            extension: ext,
        };
    }

    if (ext === 'pptx') {
        return {
            type: 'pptx',
            mimeType: 'application/vnd.openxmlformats-officedocument.presentationml.presentation',
            extension: ext,
        };
    }

    if (ext === 'doc' || ext === 'ppt') {
        return {
            type: 'unsupported',
            mimeType: ext === 'doc' ? 'application/msword' : 'application/vnd.ms-powerpoint',
            extension: ext,
        };
    }

    if (ext === 'zip' || ext === 'jar' || ext === 'war' || ext === 'ear') {
        return {
            type: 'zip',
            mimeType: 'application/zip',
            extension: ext,
        };
    }

    if (ext === 'xlsx' || ext === 'xls') {
        return {
            type: 'excel',
            mimeType: ext === 'xlsx' ? 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' : 'application/vnd.ms-excel',
            extension: ext,
        };
    }

    if (VIDEO_EXTENSIONS.has(ext)) {
        return {
            type: 'video',
            mimeType: VIDEO_MIME_TYPES[ext] || 'video/mp4',
            extension: ext,
        };
    }

    if (AUDIO_EXTENSIONS.has(ext)) {
        return {
            type: 'audio',
            mimeType: AUDIO_MIME_TYPES[ext] || 'audio/mpeg',
            extension: ext,
        };
    }

    if (TEXT_EXTENSIONS.has(ext) || !ext) {
        return {
            type: 'text',
            mimeType: 'text/plain',
            extension: ext,
        };
    }

    // Default to text for unknown extensions (better to try than show unsupported)
    return {
        type: 'text',
        mimeType: 'text/plain',
        extension: ext,
    };
}

export function isBinaryFileType(type: FilePreviewType): boolean {
    return type !== 'text';
}
