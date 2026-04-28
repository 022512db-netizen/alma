import { memo } from 'react';
import {
    File,
    FileCode,
    FileJson,
    FileText,
    FileImage,
    FileVideo,
    FileAudio,
    FileArchive,
    FileSpreadsheet,
    FileType,
    Settings,
    Lock,
    Database,
    Terminal,
    Cog,
    Braces,
    Hash,
    Code,
    Globe,
    Palette,
    Package,
    GitBranch,
    FileKey,
    ScrollText,
} from 'lucide-react';
import { cn } from '@/lib/utils';

interface FileTypeIconProps {
    filename: string;
    className?: string;
}

type IconComponent = React.ComponentType<{ className?: string }>;

const getIcon = (filename: string): IconComponent => {
    const ext = filename.split('.').pop()?.toLowerCase() || '';
    const name = filename.toLowerCase();

    // Special files by name
    if (name === 'package.json' || name === 'package-lock.json') return Package;
    if (name === 'tsconfig.json' || name === 'jsconfig.json') return Settings;
    if (name === '.gitignore' || name === '.gitattributes') return GitBranch;
    if (name === '.env' || name.startsWith('.env.')) return Lock;
    if (name === 'dockerfile' || name.startsWith('dockerfile.')) return Terminal;
    if (name === 'license' || name === 'license.md' || name === 'license.txt') return ScrollText;
    if (name === 'readme.md' || name === 'readme') return FileText;

    // By extension
    switch (ext) {
        // JavaScript/TypeScript
        case 'js':
        case 'mjs':
        case 'cjs':
        case 'ts':
            return Braces;
        case 'jsx':
        case 'tsx':
            return Code;

        // Web
        case 'html':
        case 'htm':
            return Globe;
        case 'css':
        case 'scss':
        case 'sass':
        case 'less':
            return Palette;

        // Data formats
        case 'json':
            return FileJson;
        case 'yaml':
        case 'yml':
        case 'xml':
        case 'toml':
            return FileCode;

        // Markdown/Text
        case 'md':
        case 'mdx':
        case 'txt':
        case 'rtf':
            return FileText;

        // Programming languages
        case 'py':
        case 'rb':
        case 'go':
        case 'rs':
        case 'java':
        case 'kt':
        case 'kts':
        case 'swift':
        case 'c':
        case 'h':
        case 'cpp':
        case 'cc':
        case 'cxx':
        case 'hpp':
        case 'cs':
        case 'php':
        case 'lua':
        case 'r':
        case 'pl':
        case 'pm':
            return FileCode;

        // Shell/Scripts
        case 'sh':
        case 'bash':
        case 'zsh':
        case 'fish':
        case 'ps1':
        case 'psm1':
        case 'bat':
        case 'cmd':
            return Terminal;

        // Config
        case 'ini':
        case 'cfg':
        case 'conf':
            return Cog;
        case 'env':
            return Lock;

        // Database
        case 'sql':
        case 'db':
        case 'sqlite':
        case 'sqlite3':
            return Database;

        // Images
        case 'png':
        case 'jpg':
        case 'jpeg':
        case 'gif':
        case 'bmp':
        case 'webp':
        case 'ico':
        case 'tiff':
        case 'tif':
        case 'svg':
            return FileImage;

        // Video
        case 'mp4':
        case 'webm':
        case 'avi':
        case 'mov':
        case 'mkv':
        case 'flv':
            return FileVideo;

        // Audio
        case 'mp3':
        case 'wav':
        case 'ogg':
        case 'flac':
        case 'aac':
        case 'm4a':
            return FileAudio;

        // Archives
        case 'zip':
        case 'rar':
        case '7z':
        case 'tar':
        case 'gz':
        case 'bz2':
        case 'xz':
            return FileArchive;

        // Documents
        case 'pdf':
        case 'doc':
        case 'docx':
            return FileText;
        case 'xls':
        case 'xlsx':
        case 'csv':
            return FileSpreadsheet;
        case 'ppt':
        case 'pptx':
            return FileType;

        // Fonts
        case 'ttf':
        case 'otf':
        case 'woff':
        case 'woff2':
        case 'eot':
            return FileType;

        // Keys/Certs
        case 'pem':
        case 'crt':
        case 'key':
        case 'cer':
        case 'p12':
        case 'pfx':
            return FileKey;

        // Lock files
        case 'lock':
            return Lock;

        // Log files
        case 'log':
            return Hash;

        default:
            return File;
    }
};

export const FileTypeIcon = memo(function FileTypeIcon({ filename, className }: FileTypeIconProps) {
    const Icon = getIcon(filename);
    return <Icon className={cn('size-4 shrink-0 text-muted-foreground', className)} />;
});
