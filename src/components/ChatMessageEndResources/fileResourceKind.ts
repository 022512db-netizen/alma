// Resolve a file path / mime to an internal "kind" key (mirrors Codex's W()).
// The kind key is then used to pick an icon from FILE_TYPE_ICONS and a
// localized subtitle ("Document · DOCX", etc.). Keep this table in sync with
// fileTypeIcons.tsx.

export type FileResourceKind =
    | 'artifactDocument'
    | 'spreadsheet'
    | 'presentation'
    | 'pdf'
    | 'document'
    | 'code'
    | 'image'
    | 'folder'
    | 'notebook'
    | 'json'
    | 'html'
    | 'css'
    | 'typescript'
    | 'react'
    | 'javascript'
    | 'python'
    | 'yaml'
    | 'toml'
    | 'java'
    | 'rust'
    | 'php'
    | 'cplusplus'
    | 'shell'
    | 'terminal'
    | 'skill'
    | 'build'
    | 'hashes'
    | 'file';

interface KindForExtensions {
    key: FileResourceKind;
    extensions: string[];
}

// Order matters for ambiguous extensions (first match wins).
const EXTENSION_TABLE: KindForExtensions[] = [
    { key: 'typescript', extensions: ['ts'] },
    { key: 'react', extensions: ['tsx', 'jsx'] },
    { key: 'javascript', extensions: ['js', 'mjs', 'cjs'] },
    { key: 'python', extensions: ['py'] },
    { key: 'java', extensions: ['java'] },
    { key: 'rust', extensions: ['rs'] },
    { key: 'php', extensions: ['php'] },
    { key: 'css', extensions: ['css', 'scss', 'less', 'sass'] },
    { key: 'cplusplus', extensions: ['cpp', 'cxx', 'cc', 'c', 'hpp', 'hh', 'h'] },
    { key: 'code', extensions: ['rb', 'go', 'kt', 'swift', 'm', 'mm', 'cs', 'sql'] },
    { key: 'json', extensions: ['json', 'jsonc'] },
    { key: 'document', extensions: ['md', 'mdx', 'markdown', 'mkd', 'mdown', 'txt', 'rtf'] },
    { key: 'html', extensions: ['html', 'htm'] },
    { key: 'yaml', extensions: ['yaml', 'yml'] },
    { key: 'toml', extensions: ['toml'] },
    { key: 'document', extensions: ['xml'] },
    { key: 'spreadsheet', extensions: ['csv', 'tsv', 'xls', 'xlsm', 'xlsx'] },
    { key: 'artifactDocument', extensions: ['doc', 'docx'] },
    { key: 'notebook', extensions: ['ipynb'] },
    { key: 'presentation', extensions: ['ppt', 'pptx'] },
    { key: 'shell', extensions: ['sh', 'bash', 'zsh', 'fish', 'ps1'] },
    { key: 'terminal', extensions: ['dockerfile'] },
    { key: 'document', extensions: ['env', 'dotenv', 'gitignore', 'lock'] },
    { key: 'image', extensions: ['png', 'jpg', 'jpeg', 'gif', 'webp', 'bmp', 'svg', 'ico', 'avif', 'tiff', 'tif'] },
    { key: 'build', extensions: ['build', 'bazel', 'bzl', 'ninja', 'gradle', 'mk', 'makefile'] },
    { key: 'hashes', extensions: ['sha', 'sha1', 'sha256', 'md5', 'checksum', 'sum'] },
    { key: 'pdf', extensions: ['pdf'] },
    { key: 'folder', extensions: ['zip', 'gz', 'tgz', 'tar', '7z', 'rar', 'bz2', 'xz'] },
];

const SPECIAL_BASENAMES: Record<string, FileResourceKind> = {
    'skill.md': 'skill',
    dockerfile: 'terminal',
    makefile: 'build',
    'package.json': 'json',
    'package-lock.json': 'json',
    'tsconfig.json': 'json',
    'jsconfig.json': 'json',
    '.gitignore': 'document',
    '.gitattributes': 'document',
    '.env': 'document',
};

const MIME_PREFIXES: Array<{ prefix: string; key: FileResourceKind }> = [
    { prefix: 'image/', key: 'image' },
    { prefix: 'text/html', key: 'html' },
    { prefix: 'text/css', key: 'css' },
    { prefix: 'text/', key: 'document' },
    { prefix: 'application/json', key: 'json' },
    { prefix: 'application/pdf', key: 'pdf' },
    { prefix: 'application/zip', key: 'folder' },
    { prefix: 'application/gzip', key: 'folder' },
    { prefix: 'application/x-tar', key: 'folder' },
];

function basename(path: string): string {
    // Trim trailing slash, then take the last segment. Handles both / and \.
    const trimmed = path.replace(/[/\\]+$/, '');
    const idx = Math.max(trimmed.lastIndexOf('/'), trimmed.lastIndexOf('\\'));
    return idx === -1 ? trimmed : trimmed.slice(idx + 1);
}

function extensionOf(path: string): string | null {
    const name = basename(path).toLowerCase();
    const dot = name.lastIndexOf('.');
    if (dot <= 0 || dot === name.length - 1) return null;
    return name.slice(dot + 1);
}

/** Mirror of Codex's W(path, mime). */
export function getFileResourceKind(pathOrName: string | undefined, mime?: string): FileResourceKind {
    if (!pathOrName && !mime) return 'file';

    if (pathOrName) {
        const name = basename(pathOrName).toLowerCase();
        const special = SPECIAL_BASENAMES[name];
        if (special) return special;

        const ext = extensionOf(pathOrName);
        if (ext) {
            for (const row of EXTENSION_TABLE) {
                if (row.extensions.includes(ext)) return row.key;
            }
        }
    }

    if (mime) {
        for (const row of MIME_PREFIXES) {
            if (mime.startsWith(row.prefix)) return row.key;
        }
    }

    return 'file';
}

/** Just the basename, for display. */
export function fileBasename(path: string): string {
    return basename(path);
}

/** Uppercased extension for the subtitle, e.g. "DOCX" or null. */
export function fileExtensionLabel(path: string): string | null {
    const ext = extensionOf(path);
    return ext ? ext.toUpperCase() : null;
}
