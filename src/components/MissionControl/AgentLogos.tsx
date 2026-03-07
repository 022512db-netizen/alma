/**
 * Agent logo SVG components — real brand marks, not emoji
 */

// Anthropic Claude — the spark/asterisk mark
export function ClaudeLogo({ className = 'w-6 h-6' }: { className?: string }) {
    return (
        <svg className={className} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
            <path
                d="M16.852 8.149a.695.695 0 0 0-1.222 0L12.34 14.91a.201.201 0 0 1-.177.105H7.869a.696.696 0 0 0-.611 1.04l1.063 1.913a.695.695 0 0 0 .61.364h4.538a.696.696 0 0 0 .612-.364l4.233-7.624a.695.695 0 0 0-.001-.653L16.852 8.15Z"
                fill="#D97757"
            />
            <path
                d="M11.148 8.149a.695.695 0 0 1 1.222 0l1.46 2.541a.695.695 0 0 1 .001.653l-2.077 3.742a.201.201 0 0 1-.177.105H8.48a.201.201 0 0 1-.177-.305l3.847-6.736Z"
                fill="#D97757"
            />
        </svg>
    );
}

// OpenAI — the hexagonal knot mark (for Codex)
export function OpenAILogo({ className = 'w-6 h-6' }: { className?: string }) {
    return (
        <svg className={className} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
            <path
                d="M22.282 9.821a5.985 5.985 0 0 0-.516-4.91 6.046 6.046 0 0 0-6.51-2.9A6.065 6.065 0 0 0 4.981 4.18a5.998 5.998 0 0 0-3.998 2.9 6.046 6.046 0 0 0 .743 7.097 5.98 5.98 0 0 0 .51 4.911 6.051 6.051 0 0 0 6.515 2.9A5.985 5.985 0 0 0 13.26 24a6.056 6.056 0 0 0 5.772-4.206 5.99 5.99 0 0 0 3.997-2.9 6.056 6.056 0 0 0-.747-7.073ZM13.26 22.43a4.476 4.476 0 0 1-2.876-1.04l.141-.081 4.779-2.758a.795.795 0 0 0 .392-.681v-6.737l2.02 1.168a.071.071 0 0 1 .038.052v5.583a4.504 4.504 0 0 1-4.494 4.494ZM3.6 18.304a4.47 4.47 0 0 1-.535-3.014l.142.085 4.783 2.759a.771.771 0 0 0 .78 0l5.843-3.369v2.332a.08.08 0 0 1-.033.062L9.74 19.95a4.5 4.5 0 0 1-6.14-1.646ZM2.34 7.896a4.485 4.485 0 0 1 2.366-1.973V11.6a.766.766 0 0 0 .388.676l5.815 3.355-2.02 1.168a.076.076 0 0 1-.071 0l-4.83-2.786A4.504 4.504 0 0 1 2.34 7.872v.024Zm16.597 3.855-5.833-3.387L15.119 7.2a.076.076 0 0 1 .071 0l4.83 2.791a4.494 4.494 0 0 1-.676 8.105v-5.678a.79.79 0 0 0-.407-.667Zm2.01-3.023-.141-.085-4.774-2.782a.776.776 0 0 0-.785 0L9.409 9.23V6.897a.066.066 0 0 1 .028-.061l4.83-2.787a4.5 4.5 0 0 1 6.68 4.66v.019ZM8.3 12.71l-2.02-1.164a.08.08 0 0 1-.038-.057V5.906a4.5 4.5 0 0 1 7.375-3.453l-.142.08L8.69 5.295a.787.787 0 0 0-.392.68l-.003 6.735h.005Zm1.097-2.365L12 8.69l2.602 1.5v3.025L12 14.73l-2.603-1.5v-2.885Z"
                fill="#10A37F"
            />
        </svg>
    );
}

// Generic code agent icon (for OpenCode, Pi, etc.)
export function CodeAgentLogo({ className = 'w-6 h-6', color = '#06b6d4' }: { className?: string; color?: string }) {
    return (
        <svg className={className} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
            <rect x="2" y="3" width="20" height="18" rx="3" stroke={color} strokeWidth="1.5" opacity="0.3" />
            <path d="M8 10L5 12L8 14" stroke={color} strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
            <path d="M16 10L19 12L16 14" stroke={color} strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
            <path d="M13 8L11 16" stroke={color} strokeWidth="1.5" strokeLinecap="round" />
        </svg>
    );
}

// acpx — ACP protocol bridge icon
export function AcpxLogo({ className = 'w-6 h-6' }: { className?: string }) {
    return (
        <svg className={className} viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
            <circle cx="12" cy="12" r="9" stroke="#06b6d4" strokeWidth="1.5" opacity="0.3" />
            <circle cx="12" cy="6" r="2" fill="#06b6d4" />
            <circle cx="6.5" cy="16" r="2" fill="#22d3ee" />
            <circle cx="17.5" cy="16" r="2" fill="#22d3ee" />
            <path d="M12 8L7.5 14.5M12 8L16.5 14.5M7.5 16H16.5" stroke="#06b6d4" strokeWidth="1.2" strokeLinecap="round" />
        </svg>
    );
}

// Map agent binary name → logo component
export function AgentLogo({ bin, className = 'w-6 h-6' }: { bin: string; className?: string }) {
    switch (bin) {
        case 'acpx':
            return <AcpxLogo className={className} />;
        case 'claude':
            return <ClaudeLogo className={className} />;
        case 'codex':
            return <OpenAILogo className={className} />;
        case 'opencode':
            return <CodeAgentLogo className={className} color="#22d3ee" />;
        case 'pi':
            return <CodeAgentLogo className={className} color="#a78bfa" />;
        default:
            return <CodeAgentLogo className={className} />;
    }
}
