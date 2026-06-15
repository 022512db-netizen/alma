import React from 'react';

/**
 * A brilliant spark/nova icon for the Skill tool.
 * Represents a node of intelligence, capability, and mastery.
 * Combines a 3D faceted crystal star with orbital logic rings.
 * Follows the same 3D glass style as PromptBarIcons.
 */
export const SkillSparkIcon = (props: React.SVGProps<SVGSVGElement>) => (
    <svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
        <defs>
            <radialGradient id="spark-core-glow" cx="50%" cy="50%" r="50%">
                <stop offset="0%" stopColor="currentColor" stopOpacity="0.4" />
                <stop offset="100%" stopColor="currentColor" stopOpacity="0.0" />
            </radialGradient>
            <linearGradient id="spark-glass-main" x1="0%" y1="0%" x2="100%" y2="100%">
                <stop offset="0%" stopColor="currentColor" stopOpacity="0.3" />
                <stop offset="50%" stopColor="currentColor" stopOpacity="0.05" />
                <stop offset="100%" stopColor="currentColor" stopOpacity="0.2" />
            </linearGradient>
            <linearGradient id="spark-facet-tl" x1="0%" y1="0%" x2="100%" y2="100%">
                <stop offset="0%" stopColor="currentColor" stopOpacity="0.5" />
                <stop offset="100%" stopColor="currentColor" stopOpacity="0.0" />
            </linearGradient>
            <linearGradient id="spark-facet-tr" x1="100%" y1="0%" x2="0%" y2="100%">
                <stop offset="0%" stopColor="currentColor" stopOpacity="0.3" />
                <stop offset="100%" stopColor="currentColor" stopOpacity="0.0" />
            </linearGradient>
        </defs>
        <g strokeLinecap="round" strokeLinejoin="round">
            {/* 1. Orbit Rings (Background logic/mastery) */}
            <g opacity="0.4">
                <ellipse cx="12" cy="12" rx="9" ry="3.5" transform="rotate(45 12 12)" stroke="currentColor" strokeWidth="1" strokeDasharray="2 3" />
                <ellipse cx="12" cy="12" rx="9" ry="3.5" transform="rotate(-45 12 12)" stroke="currentColor" strokeWidth="1" />
                <circle cx="18.36" cy="5.64" r="1.5" fill="currentColor" opacity="0.8" />
                <circle cx="5.64" cy="18.36" r="1" fill="currentColor" opacity="0.5" />
            </g>

            {/* 2. 3D Depth Shadow */}
            <path d="M12 2L14 10L22 12L14 14L12 22L10 14L2 12L10 10Z" transform="translate(0, 1.5)" stroke="currentColor" strokeWidth="3.5" opacity="0.12" />

            {/* 3. Core Glow */}
            <circle cx="12" cy="12" r="7" fill="url(#spark-core-glow)" />

            {/* 4. Base Glass Body */}
            <path d="M12 2L14 10L22 12L14 14L12 22L10 14L2 12L10 10Z" fill="url(#spark-glass-main)" />

            {/* 5. Facets for Crystal 3D effect */}
            {/* Top-Left Light Facets */}
            <path d="M12 12L10 10L12 2Z" fill="url(#spark-facet-tl)" />
            <path d="M12 12L2 12L10 10Z" fill="url(#spark-facet-tl)" opacity="0.8" />

            {/* Top-Right Medium Facets */}
            <path d="M12 12L14 10L12 2Z" fill="url(#spark-facet-tr)" />
            <path d="M12 12L22 12L14 10Z" fill="url(#spark-facet-tr)" opacity="0.6" />

            {/* Inner Facet Lines */}
            <path d="M12 2V22" stroke="currentColor" strokeWidth="1" opacity="0.3" />
            <path d="M2 12H22" stroke="currentColor" strokeWidth="1" opacity="0.3" />

            {/* 6. Crisp Main Outline */}
            <path d="M12 2L14 10L22 12L14 14L12 22L10 14L2 12L10 10Z" stroke="currentColor" strokeWidth="1.5" opacity="0.9" />

            {/* 7. Exquisite Highlights */}
            {/* Center diamond highlight */}
            <path d="M12 9.5L14.5 12L12 14.5L9.5 12Z" stroke="currentColor" strokeWidth="1.2" opacity="0.5" />

            {/* Magic Sparkles */}
            <path d="M19 3L19.5 4.5L21 5L19.5 5.5L19 7L18.5 5.5L17 5L18.5 4.5Z" fill="currentColor" opacity="0.7" />
            <circle cx="7" cy="6" r="0.6" fill="currentColor" opacity="0.6" />
            <circle cx="16" cy="18" r="0.8" fill="currentColor" opacity="0.5" />
        </g>
    </svg>
);

/**
 * A refined glass "run code" icon for the run_script (PTC) tool.
 * Two graceful braces frame a faceted glass play head — reads as
 * "execute a script" rather than a flat `{}`. Tuned to stay crisp and
 * legible at 16px while sharing the glass language of SkillSparkIcon.
 */
export const ScriptRunIcon = (props: React.SVGProps<SVGSVGElement>) => (
    <svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
        <defs>
            <radialGradient id="script-core-glow" cx="50%" cy="48%" r="52%">
                <stop offset="0%" stopColor="currentColor" stopOpacity="0.28" />
                <stop offset="100%" stopColor="currentColor" stopOpacity="0.0" />
            </radialGradient>
            {/* Vertical depth gradient: braces are brighter at the top, fade lower */}
            <linearGradient id="script-brace-stroke" x1="0%" y1="0%" x2="0%" y2="100%">
                <stop offset="0%" stopColor="currentColor" stopOpacity="1" />
                <stop offset="100%" stopColor="currentColor" stopOpacity="0.55" />
            </linearGradient>
            <linearGradient id="script-play-glass" x1="0%" y1="0%" x2="100%" y2="100%">
                <stop offset="0%" stopColor="currentColor" stopOpacity="0.55" />
                <stop offset="100%" stopColor="currentColor" stopOpacity="0.12" />
            </linearGradient>
        </defs>
        <g strokeLinecap="round" strokeLinejoin="round">
            {/* Soft glow behind the play head */}
            <circle cx="11.6" cy="12" r="6.5" fill="url(#script-core-glow)" />

            {/* Left glass brace { — graceful single curve with a centered tip */}
            <path
                d="M8 3.75C6.2 3.75 6.3 5.5 6.3 7.4C6.3 9.4 5.5 11 4.3 12C5.5 13 6.3 14.6 6.3 16.6C6.3 18.5 6.2 20.25 8 20.25"
                stroke="url(#script-brace-stroke)"
                strokeWidth="1.5"
            />
            {/* Right glass brace } */}
            <path
                d="M16 3.75C17.8 3.75 17.7 5.5 17.7 7.4C17.7 9.4 18.5 11 19.7 12C18.5 13 17.7 14.6 17.7 16.6C17.7 18.5 17.8 20.25 16 20.25"
                stroke="url(#script-brace-stroke)"
                strokeWidth="1.5"
            />

            {/* Central play head — faceted glass body with crisp outline */}
            <path
                d="M10.1 8.9L14.6 11.7C14.9 11.85 14.9 12.15 14.6 12.3L10.1 15.1C9.85 15.25 9.55 15.05 9.55 14.75V9.25C9.55 8.95 9.85 8.75 10.1 8.9Z"
                fill="url(#script-play-glass)"
            />
            <path
                d="M10.1 8.9L14.6 11.7C14.9 11.85 14.9 12.15 14.6 12.3L10.1 15.1C9.85 15.25 9.55 15.05 9.55 14.75V9.25C9.55 8.95 9.85 8.75 10.1 8.9Z"
                stroke="currentColor"
                strokeWidth="1.4"
            />
            {/* Bright leading-edge highlight on the play head */}
            <path d="M9.9 9.6V14.4" stroke="currentColor" strokeWidth="1.1" opacity="0.55" />
        </g>
    </svg>
);
