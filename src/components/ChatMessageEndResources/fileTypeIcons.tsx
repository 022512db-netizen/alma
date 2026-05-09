import type { SVGProps } from 'react';

// Brand-colored file-type icons modeled after Codex's end-resource cards.
// Hardcoded brand palettes — these icons identify a file format, not theme state.
// Render at 24x24 inside a 40x40 (size-10) tile.

type IconProps = SVGProps<SVGSVGElement>;

// MS Word — blue gradient + W glyph
function WordIcon(props: IconProps) {
    return (
        <svg width={24} height={24} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
            <path
                d="M13 2.594c.267 0 .537.074.812.224.275.15.583.392.925.726l4.95 4.9c.541.541.812 1.091.812 1.65v7.45c0 .725-.179 1.396-.537 2.013a4 4 0 0 1-1.463 1.449 3.9 3.9 0 0 1-2 .538h-9c-.725 0-1.396-.18-2.013-.538a4.03 4.03 0 0 1-1.45-1.45 3.94 3.94 0 0 1-.537-2.012V6.594c0-.725.179-1.392.537-2A4 4 0 0 1 4.488 3.13 3.94 3.94 0 0 1 6.5 2.594H13Z"
                fill="url(#alma-word-body)"
            />
            <path
                d="M14.672 8.594H9.328a1.83 1.83 0 0 0-1.828 1.828v5.343a1.83 1.83 0 0 0 1.828 1.828h5.344a1.83 1.83 0 0 0 1.828-1.828v-5.343a1.83 1.83 0 0 0-1.828-1.828Z"
                fill="url(#alma-word-tab)"
            />
            <path
                d="M15.09 10.522 13.98 15.664h-1.323l-.654-3.086-.685 3.086H9.982L8.918 10.522h1.092l.657 3.394.652-3.394h1.339l.683 3.394.642-3.394h1.107Z"
                fill="white"
            />
            <path
                d="M13 2.594c.267 0 .538.075.813.224.274.15.583.392.924.726l4.95 4.9c.542.541.813 1.091.813 1.65h-4.787c-.834 0-1.496-.242-1.988-.725-.483-.493-.725-1.155-.725-1.989V2.594Z"
                fill="url(#alma-word-fold)"
            />
            <defs>
                <linearGradient id="alma-word-body" x1="4.504" y1="20.594" x2="16.004" y2="7.094" gradientUnits="userSpaceOnUse">
                    <stop stopColor="#1293F1" />
                    <stop offset="1" stopColor="#043CCC" />
                </linearGradient>
                <radialGradient
                    id="alma-word-tab"
                    cx="0"
                    cy="0"
                    r="1"
                    gradientUnits="userSpaceOnUse"
                    gradientTransform="translate(7.504 8.594) rotate(45) scale(12.728)"
                >
                    <stop offset="0.081" stopColor="#367AF2" />
                    <stop offset="0.872" stopColor="#001A8F" />
                </radialGradient>
                <linearGradient id="alma-word-fold" x1="16.504" y1="6.094" x2="13.504" y2="9.594" gradientUnits="userSpaceOnUse">
                    <stop offset="0.067" stopColor="#59B6FB" />
                    <stop offset="0.721" stopColor="#7A7CF4" />
                </linearGradient>
            </defs>
        </svg>
    );
}

// MS Excel — green gradient + X glyph
function ExcelIcon(props: IconProps) {
    return (
        <svg width={24} height={24} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
            <path
                d="M13 2.594c.267 0 .538.074.813.224.275.15.583.392.924.726l4.95 4.9c.542.541.813 1.091.813 1.65v7.45c0 .725-.179 1.396-.537 2.013a4 4 0 0 1-1.463 1.449 3.9 3.9 0 0 1-2 .538h-9c-.725 0-1.396-.18-2.013-.538a4.03 4.03 0 0 1-1.45-1.45 3.94 3.94 0 0 1-.537-2.012V6.594c0-.725.179-1.392.537-2a4 4 0 0 1 1.45-1.463A3.94 3.94 0 0 1 7.5 2.594H13Z"
                fill="url(#alma-excel-body)"
            />
            <path
                d="M14.672 8.594H9.328A1.83 1.83 0 0 0 7.5 10.422v5.343a1.83 1.83 0 0 0 1.828 1.828h5.344a1.83 1.83 0 0 0 1.828-1.828v-5.343a1.83 1.83 0 0 0-1.828-1.828Z"
                fill="url(#alma-excel-tab)"
            />
            <path
                d="M14.365 15.664h-1.388l-.871-1.639a1.6 1.6 0 0 1-.072-.136 4 4 0 0 1-.046-.122h-.014c-.022.057-.042.104-.061.14l-.068.133-.903 1.624H9.633l1.57-2.575-1.463-2.568h1.37l.774 1.463c.031.06.057.112.078.158l.072.154h.014c.034-.069.06-.124.079-.165.022-.04.05-.094.086-.16l.803-1.45h1.305l-1.484 2.529 1.527 2.614Z"
                fill="white"
            />
            <path
                d="M13 2.594c.267 0 .537.075.813.225.274.15.583.39.925.725l4.95 4.9c.541.541.812 1.091.812 1.65h-4.788c-.834 0-1.495-.242-1.987-.725-.483-.493-.725-1.155-.725-1.989V2.594Z"
                fill="url(#alma-excel-fold)"
            />
            <defs>
                <linearGradient id="alma-excel-body" x1="4.5" y1="20.594" x2="16" y2="7.094" gradientUnits="userSpaceOnUse">
                    <stop offset="0.178" stopColor="#4AA647" />
                    <stop offset="1" stopColor="#13551B" />
                </linearGradient>
                <radialGradient
                    id="alma-excel-tab"
                    cx="0"
                    cy="0"
                    r="1"
                    gradientUnits="userSpaceOnUse"
                    gradientTransform="translate(7.5 8.594) rotate(45) scale(12.728 36.233)"
                >
                    <stop stopColor="#20A85E" />
                    <stop offset="0.944" stopColor="#09442A" />
                </radialGradient>
                <linearGradient id="alma-excel-fold" x1="16.5" y1="6.094" x2="13.5" y2="9.594" gradientUnits="userSpaceOnUse">
                    <stop stopColor="#B5E480" />
                    <stop offset="0.851" stopColor="#5FC34C" />
                </linearGradient>
            </defs>
        </svg>
    );
}

// MS PowerPoint — red/pink gradient + P glyph
function PowerPointIcon(props: IconProps) {
    return (
        <svg width={24} height={24} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
            <path
                d="M13 2.594c.267 0 .538.074.813.224.275.15.583.392.924.726l4.95 4.9c.542.541.813 1.091.813 1.65v7.45c0 .725-.179 1.396-.537 2.013a4 4 0 0 1-1.463 1.449 3.9 3.9 0 0 1-2 .538h-9c-.725 0-1.396-.18-2.013-.538a4.03 4.03 0 0 1-1.45-1.45 3.94 3.94 0 0 1-.537-2.012V6.594c0-.725.179-1.392.537-2a4 4 0 0 1 1.45-1.463A3.94 3.94 0 0 1 7.5 2.594H13Z"
                fill="url(#alma-ppt-body)"
            />
            <path
                d="M14.672 8.594H9.328A1.83 1.83 0 0 0 7.5 10.422v5.343a1.83 1.83 0 0 0 1.828 1.828h5.344a1.83 1.83 0 0 0 1.828-1.828v-5.343a1.83 1.83 0 0 0-1.828-1.828Z"
                fill="url(#alma-ppt-tab)"
            />
            <path
                d="M11.566 13.99v1.674h-1.158v-5.143h1.789c.64 0 1.128.14 1.463.42.337.28.505.694.505 1.244 0 .567-.188 1.01-.566 1.327-.376.318-.88.477-1.514.477h-.52Zm0-2.578v1.689h.484c.287 0 .508-.075.663-.226.156-.15.234-.367.234-.65 0-.26-.077-.461-.23-.602-.15-.141-.367-.211-.65-.211h-.5Z"
                fill="white"
            />
            <path
                d="M13 2.594c.267 0 .537.075.813.225.274.15.583.39.925.725l4.95 4.9c.541.541.812 1.091.812 1.65h-4.788c-.834 0-1.495-.242-1.987-.725-.483-.493-.725-1.155-.725-1.989V2.594Z"
                fill="url(#alma-ppt-fold)"
            />
            <defs>
                <linearGradient id="alma-ppt-body" x1="4.504" y1="20.594" x2="16.004" y2="7.094" gradientUnits="userSpaceOnUse">
                    <stop offset="0.024" stopColor="#F35AAA" />
                    <stop offset="0.529" stopColor="#E1473D" />
                    <stop offset="1" stopColor="#B0212C" />
                </linearGradient>
                <radialGradient
                    id="alma-ppt-tab"
                    cx="0"
                    cy="0"
                    r="1"
                    gradientUnits="userSpaceOnUse"
                    gradientTransform="translate(7.503 8.594) rotate(45) scale(12.728)"
                >
                    <stop stopColor="#F8193E" />
                    <stop offset="0.939" stopColor="#920616" />
                </radialGradient>
                <linearGradient id="alma-ppt-fold" x1="16.504" y1="6.094" x2="13.504" y2="9.594" gradientUnits="userSpaceOnUse">
                    <stop stopColor="#FF8F29" />
                    <stop offset="0.851" stopColor="#FE80AD" />
                </linearGradient>
            </defs>
        </svg>
    );
}

// PDF — flat red with PDF letters
function PdfIcon(props: IconProps) {
    return (
        <svg width={24} height={24} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
            <path
                fill="#F75858"
                d="M13 2.594c.267 0 .538.074.813.224.274.15.583.393.924.726l4.95 4.9c.542.541.813 1.091.813 1.65v7.45c0 .725-.179 1.396-.537 2.013a4 4 0 0 1-1.463 1.449 3.87 3.87 0 0 1-2 .538h-9c-.725 0-1.396-.18-2.013-.538a4.03 4.03 0 0 1-1.45-1.45 3.94 3.94 0 0 1-.537-2.012V6.594c0-.725.179-1.392.537-2a4 4 0 0 1 1.45-1.463A3.94 3.94 0 0 1 7.5 2.594H13Z"
            />
            <path
                fill="#FF928C"
                d="M13 2.594c.267 0 .537.075.813.225.274.15.583.391.925.725l4.95 4.9c.541.541.812 1.091.812 1.65h-4.787c-.834 0-1.496-.242-1.988-.725C13.242 8.877 13 8.215 13 7.38V2.594Z"
            />
            <path
                fill="#fff"
                d="M14.314 17.96v-3.687H17v.632h-1.975v.948h1.712v.632h-1.712v1.474h-.711Zm-3.844 0v-3.687h1.263c1.106 0 1.87.632 1.87 1.843 0 1.211-.737 1.843-1.843 1.843h-1.29Zm1.21-.633c.712 0 1.212-.29 1.212-1.211 0-.922-.5-1.211-1.211-1.211h-.5v2.422h.5ZM7 17.96v-3.687h1.659c.711 0 1.185.421 1.185 1.158 0 .738-.474 1.164-1.185 1.164h-.948v1.364H7Zm1.58-1.997c.369 0 .553-.216.553-.532 0-.316-.184-.526-.553-.526h-.869v1.058h.869Z"
            />
        </svg>
    );
}

// Generic document — neutral, paper with two folded corner + text lines (uses currentColor)
function DocumentIcon(props: IconProps) {
    return (
        <svg width={24} height={24} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
            <path
                fill="currentColor"
                fillRule="evenodd"
                clipRule="evenodd"
                d="M13 2.594c.267 0 .537.074.813.224.275.15.583.392.924.726l4.95 4.9c.542.541.813 1.091.813 1.65v7.45c0 .725-.179 1.396-.537 2.013a4 4 0 0 1-1.463 1.449 3.9 3.9 0 0 1-2 .538h-9c-.725 0-1.396-.18-2.013-.538a4.03 4.03 0 0 1-1.45-1.45 3.94 3.94 0 0 1-.537-2.012V6.594c0-.725.179-1.392.537-2a4 4 0 0 1 1.45-1.463A3.94 3.94 0 0 1 7.5 2.594H13Zm0 4.787c0 .833.242 1.495.725 1.988.493.483 1.155.725 1.988.725h4.787c0-.559-.27-1.108-.812-1.65l-4.95-4.9a4.5 4.5 0 0 0-.925-.725A1.6 1.6 0 0 0 13 2.594v4.787ZM8.5 12a.75.75 0 0 1 .75-.75h5.5a.75.75 0 0 1 0 1.5h-5.5A.75.75 0 0 1 8.5 12Zm0 3a.75.75 0 0 1 .75-.75h3.5a.75.75 0 0 1 0 1.5h-3.5A.75.75 0 0 1 8.5 15Z"
            />
        </svg>
    );
}

// Code — angle brackets + slash (Codex's B, currentColor)
function CodeIcon(props: IconProps) {
    return (
        <svg width={24} height={24} viewBox="0 0 21 21" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
            <path
                fill="currentColor"
                d="M11.903 5.33a.866.866 0 0 1 1.187.583.866.866 0 0 1-.058.491l-3.333 9-.06.12a.866.866 0 0 1-.738.292.866.866 0 0 1-.602-1.146l3.333-9 .06-.12a.866.866 0 0 1 .211-.22ZM5.219 5.359a.866.866 0 0 1 .904-.258.866.866 0 0 1 .259 1.166L4.06 10.182l2.32 4.176.054.124a.866.866 0 0 1-.31.99.866.866 0 0 1-.83-.137l-.076-.11-2.5-4.5a.866.866 0 0 1 0-.647l2.5-4.5a.866.866 0 0 1 .003-.219ZM15.477 5.1a.866.866 0 0 1 .828.148l.076.111 2.5 4.5a.866.866 0 0 1 0 .647l-2.5 4.5a.866.866 0 0 1-.904.258.866.866 0 0 1-.258-1.166l2.32-4.177-2.32-4.177-.054-.124a.866.866 0 0 1 .312-.519Z"
            />
        </svg>
    );
}

// Image — purple/teal landscape
function ImageIcon(props: IconProps) {
    return (
        <svg width={24} height={24} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
            <path fill="#8B5CF6" d="M5.5 3h13A2.5 2.5 0 0 1 21 5.5v13a2.5 2.5 0 0 1-2.5 2.5h-13A2.5 2.5 0 0 1 3 18.5v-13A2.5 2.5 0 0 1 5.5 3Z" />
            <circle cx="9" cy="9" r="1.75" fill="#FBBF24" />
            <path fill="#fff" fillOpacity="0.85" d="m4 18 5-5 4 4 3.5-3.5L20 17v1.5a2.5 2.5 0 0 1-2.5 2.5h-13Z" />
        </svg>
    );
}

// Folder — yellow folder (zip/tar/folder fall-throughs)
function FolderIcon(props: IconProps) {
    return (
        <svg width={24} height={24} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
            <path fill="#F4B400" d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7Z" />
            <path fill="#FBBF24" d="M3 9h18v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V9Z" />
        </svg>
    );
}

// Notebook (Jupyter) — orange ipynb mark
function NotebookIcon(props: IconProps) {
    return (
        <svg width={24} height={24} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
            <path
                fill="#F37726"
                d="M12 4.4c4.97 0 9 2.32 9 5.18v.06C19.92 6.71 16.27 4.5 12 4.5s-7.92 2.21-9 5.14v-.06C3 6.72 7.03 4.4 12 4.4Zm0 15.2c-4.97 0-9-2.32-9-5.18v-.06c1.08 2.93 4.73 5.14 9 5.14s7.92-2.21 9-5.14v.06c0 2.86-4.03 5.18-9 5.18Z"
            />
            <circle cx="6.5" cy="20.5" r="1.4" fill="#9E9E9E" />
            <circle cx="4.7" cy="3.7" r="1" fill="#616161" />
        </svg>
    );
}

// JSON — coral with braces
function JsonIcon(props: IconProps) {
    return (
        <svg width={24} height={24} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
            <path fill="#F87171" d="M5 5a3 3 0 0 1 3-3h8a3 3 0 0 1 3 3v14a3 3 0 0 1-3 3H8a3 3 0 0 1-3-3V5Z" />
            <path
                fill="white"
                d="M9.4 7.5c-.7 0-1.1.4-1.1 1.1v1.6c0 .5-.2.7-.7.7H7v1.2h.6c.5 0 .7.2.7.7v1.6c0 .7.4 1.1 1.1 1.1h.7v-1.1h-.4c-.3 0-.4-.1-.4-.4v-1.4c0-.6-.3-.9-.7-1 .4-.1.7-.4.7-1V8.9c0-.3.1-.4.4-.4h.4V7.5h-.7Zm5.2 0v1h.4c.3 0 .4.1.4.4v1.4c0 .6.3.9.7 1-.4.1-.7.4-.7 1v1.4c0 .3-.1.4-.4.4h-.4v1.1h.7c.7 0 1.1-.4 1.1-1.1v-1.6c0-.5.2-.7.7-.7h.6v-1.2h-.6c-.5 0-.7-.2-.7-.7V8.6c0-.7-.4-1.1-1.1-1.1h-.7Z"
            />
        </svg>
    );
}

// HTML — orange angle brackets
function HtmlIcon(props: IconProps) {
    return (
        <svg width={24} height={24} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
            <path fill="#E44D26" d="M4 3h16l-1.5 17L12 22l-6.5-2L4 3Z" />
            <path fill="#F16529" d="M12 4.5v16l5.3-1.6L18.7 4.5H12Z" />
            <path fill="#fff" d="M8.4 10.6h7.2l-.2 1.6H10l.2 1.6h5.2l-.5 4.6L12 19.5l-2.9-1.1-.2-2h1.5l.1 1 1.5.5 1.5-.5.2-1.6H8.6l-.2-5.2Z" />
        </svg>
    );
}

// CSS — blue stylesheet
function CssIcon(props: IconProps) {
    return (
        <svg width={24} height={24} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
            <path fill="#264DE4" d="M4 3h16l-1.5 17L12 22l-6.5-2L4 3Z" />
            <path fill="#2965F1" d="M12 4.5v16l5.3-1.6L18.7 4.5H12Z" />
            <path fill="#fff" d="M8.4 10.6h7.2l-.2 1.6H10l.2 1.6h5.2l-.5 4.6L12 19.5l-2.9-1.1-.2-2h1.5l.1 1 1.5.5 1.5-.5.2-1.6H8.6l-.2-5.2Z" />
        </svg>
    );
}

// TypeScript — blue badge with TS
function TypeScriptIcon(props: IconProps) {
    return (
        <svg width={24} height={24} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
            <rect width="20" height="20" x="2" y="2" rx="3" fill="#3178C6" />
            <path
                fill="#fff"
                d="M11.6 13.4h2v5h1.5v-5h2V12H11.6v1.4Zm6.7 4c0 1.1.9 1.7 2.3 1.7 1.4 0 2.4-.7 2.4-1.9 0-1-.6-1.5-2-1.9-.9-.2-1.2-.4-1.2-.7 0-.3.3-.5.7-.5.5 0 .8.2.9.5l1.2-.6c-.4-.7-1.1-1.1-2.1-1.1-1.3 0-2.2.7-2.2 1.8 0 1 .6 1.5 1.9 1.8.9.2 1.2.4 1.2.7 0 .4-.3.5-.8.5-.6 0-1-.2-1.1-.6l-1.2.5Z"
            />
        </svg>
    );
}

// JavaScript — yellow badge with JS
function JavaScriptIcon(props: IconProps) {
    return (
        <svg width={24} height={24} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
            <rect width="20" height="20" x="2" y="2" rx="3" fill="#F7DF1E" />
            <path
                fill="#000"
                d="M9 19.4v-7H7.6v6.7c0 .6-.3.8-.8.8-.4 0-.7-.2-.9-.6L4.7 20c.5.7 1.1.9 2 .9 1.4 0 2.3-.7 2.3-1.5Zm5.7 0c0 1 .9 1.5 2.2 1.5 1.4 0 2.4-.7 2.4-1.9 0-1.1-.6-1.6-1.9-2.1-.9-.3-1.2-.5-1.2-.8 0-.3.3-.6.7-.6.5 0 .8.3.9.6l1.2-.7c-.4-.8-1.1-1.1-2.1-1.1-1.3 0-2.2.8-2.2 1.9 0 1 .6 1.6 1.9 2 1 .3 1.2.5 1.2.9 0 .4-.3.6-.8.6-.6 0-1-.3-1.2-.7l-1.1.7Z"
            />
        </svg>
    );
}

// Python — yellow + blue snakes (simplified)
function PythonIcon(props: IconProps) {
    return (
        <svg width={24} height={24} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
            <path
                fill="#3776AB"
                d="M12 2c-3.4 0-3.2 1.5-3.2 1.5v1.6h3.3v.4H7.4S5 4.8 5 8.7c0 4 2.1 3.8 2.1 3.8h1.4v-1.7s-.1-2.1 2-2.1h3.3s2 0 2-2V4.3S16.1 2 12 2Zm-1.8 1c.4 0 .7.3.7.7s-.3.7-.7.7-.7-.3-.7-.7.3-.7.7-.7Z"
            />
            <path
                fill="#FFD43B"
                d="M12 22c3.4 0 3.2-1.5 3.2-1.5v-1.6H12v-.4h4.7s2.4.3 2.4-3.7c0-4-2.1-3.8-2.1-3.8h-1.4v1.7s.1 2.1-2 2.1h-3.3s-2 0-2 2v3.4S7.9 22 12 22Zm1.8-1c-.4 0-.7-.3-.7-.7s.3-.7.7-.7.7.3.7.7-.3.7-.7.7Z"
            />
        </svg>
    );
}

// Generic fallback file icon — currentColor neutral document
function FileIcon(props: IconProps) {
    return (
        <svg width={24} height={24} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
            <path
                fill="currentColor"
                fillRule="evenodd"
                clipRule="evenodd"
                d="M13 2.594c.267 0 .537.074.813.224.275.15.583.392.924.726l4.95 4.9c.542.541.813 1.091.813 1.65v7.45c0 .725-.179 1.396-.537 2.013a4 4 0 0 1-1.463 1.449 3.9 3.9 0 0 1-2 .538h-9c-.725 0-1.396-.18-2.013-.538a4.03 4.03 0 0 1-1.45-1.45 3.94 3.94 0 0 1-.537-2.012V6.594c0-.725.179-1.392.537-2a4 4 0 0 1 1.45-1.463A3.94 3.94 0 0 1 7.5 2.594H13Zm0 4.787c0 .833.242 1.495.725 1.988.493.483 1.155.725 1.988.725h4.787c0-.559-.27-1.108-.812-1.65l-4.95-4.9a4.5 4.5 0 0 0-.925-.725A1.6 1.6 0 0 0 13 2.594v4.787Z"
            />
        </svg>
    );
}

// Globe — for website resources (blue)
function GlobeIcon(props: IconProps) {
    return (
        <svg width={24} height={24} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
            <circle cx="12" cy="12" r="9" fill="#2563EB" />
            <path
                fill="#fff"
                fillOpacity="0.85"
                d="M12 3a9 9 0 0 0 0 18c2 0 4-3 4-9s-2-9-4-9Zm0 1.6c.7 0 2.4 2.3 2.4 7.4 0 5-1.7 7.4-2.4 7.4S9.6 17 9.6 12s1.7-7.4 2.4-7.4ZM3 12h18M3 9.5h18M3 14.5h18"
            />
            <path stroke="#fff" strokeOpacity="0.85" strokeWidth="0.9" d="M3.5 12h17M4 9h16M4 15h16" />
        </svg>
    );
}

/**
 * Map from internal file-kind key (see fileResourceKind.ts) to SVG component.
 * Keys not present here fall back to FileIcon.
 */
// eslint-disable-next-line react-refresh/only-export-components
export const FILE_TYPE_ICONS: Record<string, (p: IconProps) => JSX.Element> = {
    artifactDocument: WordIcon,
    spreadsheet: ExcelIcon,
    presentation: PowerPointIcon,
    pdf: PdfIcon,
    document: DocumentIcon,
    code: CodeIcon,
    image: ImageIcon,
    folder: FolderIcon,
    notebook: NotebookIcon,
    json: JsonIcon,
    html: HtmlIcon,
    css: CssIcon,
    typescript: TypeScriptIcon,
    react: TypeScriptIcon,
    javascript: JavaScriptIcon,
    python: PythonIcon,
    yaml: DocumentIcon,
    toml: DocumentIcon,
    java: CodeIcon,
    rust: CodeIcon,
    php: CodeIcon,
    cplusplus: CodeIcon,
    shell: CodeIcon,
    terminal: CodeIcon,
    skill: DocumentIcon,
    build: CodeIcon,
    hashes: DocumentIcon,
    file: FileIcon,
    website: GlobeIcon,
};

export { FileIcon, GlobeIcon };
