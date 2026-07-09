import type { FunctionComponent, SVGProps } from 'react';

// Real, recognizable file-type icons from the Material Icon Theme set — the same
// file-icon theme VS Code users know. Pulled in at build time via unplugin-icons,
// so only the icons referenced below ship in the bundle (offline, no runtime icon
// registry). Each icon keeps the set's own flat, professionally-drawn colors.
//
// Rendered on the end-resource cards' `size-8` tile (~18px glyph). The file type
// is carried by a distinct mark; the extension/subtitle still spells out specifics.

import IconWord from '~icons/material-icon-theme/word';
import IconTable from '~icons/material-icon-theme/table';
import IconPowerpoint from '~icons/material-icon-theme/powerpoint';
import IconPdf from '~icons/material-icon-theme/pdf';
import IconDocument from '~icons/material-icon-theme/document';
import IconImage from '~icons/material-icon-theme/image';
import IconFolder from '~icons/material-icon-theme/folder-base';
import IconJupyter from '~icons/material-icon-theme/jupyter';
import IconJson from '~icons/material-icon-theme/json';
import IconHtml from '~icons/material-icon-theme/html';
import IconCss from '~icons/material-icon-theme/css';
import IconTypescript from '~icons/material-icon-theme/typescript';
import IconReact from '~icons/material-icon-theme/react';
import IconJavascript from '~icons/material-icon-theme/javascript';
import IconPython from '~icons/material-icon-theme/python';
import IconYaml from '~icons/material-icon-theme/yaml';
import IconToml from '~icons/material-icon-theme/toml';
import IconJava from '~icons/material-icon-theme/java';
import IconRust from '~icons/material-icon-theme/rust';
import IconPhp from '~icons/material-icon-theme/php';
import IconCpp from '~icons/material-icon-theme/cpp';
import IconConsole from '~icons/material-icon-theme/console';
import IconDocker from '~icons/material-icon-theme/docker';
import IconMakefile from '~icons/material-icon-theme/makefile';
import IconUrl from '~icons/material-icon-theme/url';

type FileTypeIcon = FunctionComponent<SVGProps<SVGSVGElement>>;

/**
 * Map from internal file-kind key (see fileResourceKind.ts) to a Material Icon
 * Theme glyph. Keys not present here fall back to FileIcon.
 */
// eslint-disable-next-line react-refresh/only-export-components
export const FILE_TYPE_ICONS: Record<string, FileTypeIcon> = {
    artifactDocument: IconWord,
    spreadsheet: IconTable,
    presentation: IconPowerpoint,
    pdf: IconPdf,
    document: IconDocument,
    code: IconDocument,
    image: IconImage,
    folder: IconFolder,
    notebook: IconJupyter,
    json: IconJson,
    html: IconHtml,
    css: IconCss,
    typescript: IconTypescript,
    react: IconReact,
    javascript: IconJavascript,
    python: IconPython,
    yaml: IconYaml,
    toml: IconToml,
    java: IconJava,
    rust: IconRust,
    php: IconPhp,
    cplusplus: IconCpp,
    shell: IconConsole,
    terminal: IconDocker,
    skill: IconDocument,
    build: IconMakefile,
    hashes: IconDocument,
    file: IconDocument,
    website: IconUrl,
};

// Historic names kept so existing importers keep working:
// FileIcon = generic fallback, GlobeIcon = website resources.
const FileIcon: FileTypeIcon = IconDocument;
const GlobeIcon: FileTypeIcon = IconUrl;

export { FileIcon, GlobeIcon };
