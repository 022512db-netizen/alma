import React from 'react';

export const FileUpload3DIcon = (props: React.SVGProps<SVGSVGElement>) => (
    <svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
        <defs>
            <linearGradient id="fu-glass" x1="0%" y1="0%" x2="100%" y2="100%">
                <stop offset="0%" stopColor="currentColor" stopOpacity="0.2" />
                <stop offset="100%" stopColor="currentColor" stopOpacity="0.0" />
            </linearGradient>
        </defs>
        <g strokeLinecap="round" strokeLinejoin="round">
            {/* 3D Depth Shadow/Glow */}
            <path d="M21.44 11.05l-9.19 9.19a6 6 0 0 1-8.49-8.49l9.19-9.19a4 4 0 0 1 5.66 5.66l-9.2 9.19a2 2 0 0 1-2.83-2.83l8.49-8.48" 
                  transform="translate(0, 1.5)" stroke="currentColor" strokeWidth="3" opacity="0.15" />
            
            {/* Glass Fill */}
            <path d="M21.44 11.05l-9.19 9.19a6 6 0 0 1-8.49-8.49l9.19-9.19a4 4 0 0 1 5.66 5.66l-9.2 9.19a2 2 0 0 1-2.83-2.83l8.49-8.48" 
                  fill="url(#fu-glass)" />
            
            {/* Crisp Outline */}
            <path d="M21.44 11.05l-9.19 9.19a6 6 0 0 1-8.49-8.49l9.19-9.19a4 4 0 0 1 5.66 5.66l-9.2 9.19a2 2 0 0 1-2.83-2.83l8.49-8.48" 
                  stroke="currentColor" strokeWidth="1.5" opacity="0.9" />
            
            {/* Exquisite Detail: Inner Glass Reflection */}
            <path d="M12.25 4.5l2.83 2.83" stroke="currentColor" strokeWidth="1.5" opacity="0.4" />
        </g>
    </svg>
);

export const Workspace3DIcon = (props: React.SVGProps<SVGSVGElement>) => (
    <svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
        <defs>
            <linearGradient id="ws-glass" x1="0%" y1="0%" x2="0%" y2="100%">
                <stop offset="0%" stopColor="currentColor" stopOpacity="0.2" />
                <stop offset="100%" stopColor="currentColor" stopOpacity="0.0" />
            </linearGradient>
        </defs>
        <g strokeLinecap="round" strokeLinejoin="round">
            {/* 3D Depth Shadow/Glow */}
            <path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2v11z" 
                  transform="translate(0, 1.5)" fill="currentColor" fillOpacity="0.05" stroke="currentColor" strokeWidth="3" opacity="0.15" />
            <path d="M2 10h20" transform="translate(0, 1.5)" stroke="currentColor" strokeWidth="3" opacity="0.15" />
            
            {/* Glass Fill */}
            <path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2v11z" 
                  fill="url(#ws-glass)" />
            
            {/* Crisp Outline */}
            <path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2v11z" 
                  stroke="currentColor" strokeWidth="1.5" opacity="0.9" />
            <path d="M2 10h20" stroke="currentColor" strokeWidth="1.5" opacity="0.9" />
            
            {/* Exquisite Detail: Interior Files Edge */}
            <path d="M6 10V7h10v3" stroke="currentColor" strokeWidth="1" opacity="0.3" />
        </g>
    </svg>
);

export const Tools3DIcon = (props: React.SVGProps<SVGSVGElement>) => (
    <svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
        <defs>
            <linearGradient id="tl-glass" x1="0%" y1="0%" x2="100%" y2="100%">
                <stop offset="0%" stopColor="currentColor" stopOpacity="0.25" />
                <stop offset="100%" stopColor="currentColor" stopOpacity="0.0" />
            </linearGradient>
        </defs>
        <g strokeLinecap="round" strokeLinejoin="round">
            {/* 3D Depth Shadow/Glow */}
            <path d="M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.77-3.77a6 6 0 0 1-7.94 7.94l-6.91 6.91a2.12 2.12 0 0 1-3-3l6.91-6.91a6 6 0 0 1 7.94-7.94l-3.76 3.76z" 
                  transform="translate(0, 1.5)" stroke="currentColor" strokeWidth="3" opacity="0.15" />
            
            {/* Glass Fill */}
            <path d="M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.77-3.77a6 6 0 0 1-7.94 7.94l-6.91 6.91a2.12 2.12 0 0 1-3-3l6.91-6.91a6 6 0 0 1 7.94-7.94l-3.76 3.76z" 
                  fill="url(#tl-glass)" />
            
            {/* Crisp Outline */}
            <path d="M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.77-3.77a6 6 0 0 1-7.94 7.94l-6.91 6.91a2.12 2.12 0 0 1-3-3l6.91-6.91a6 6 0 0 1 7.94-7.94l-3.76 3.76z" 
                  stroke="currentColor" strokeWidth="1.5" opacity="0.9" />
            <circle cx="18" cy="6" r="1.5" fill="none" stroke="currentColor" strokeWidth="1.5" opacity="0.9" />
            
            {/* Exquisite Detail: Handle Highlight Line */}
            <path d="M6.5 17.5l3-3" stroke="currentColor" strokeWidth="1.5" opacity="0.4" />
        </g>
    </svg>
);

export const Skills3DIcon = (props: React.SVGProps<SVGSVGElement>) => (
    <svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
        <defs>
            <radialGradient id="sk-glass" cx="50%" cy="50%" r="50%">
                <stop offset="0%" stopColor="currentColor" stopOpacity="0.25" />
                <stop offset="100%" stopColor="currentColor" stopOpacity="0.0" />
            </radialGradient>
        </defs>
        <g strokeLinecap="round" strokeLinejoin="round">
            {/* 3D Depth Shadow/Glow */}
            <path d="M4 20 L14.5 9.5" transform="translate(0, 1.5)" stroke="currentColor" strokeWidth="3" opacity="0.15" />
            <path d="M16 2 Q16 8 22 8 Q16 8 16 14 Q16 8 10 8 Q16 8 16 2z" 
                  transform="translate(0, 1.5)" fill="currentColor" fillOpacity="0.05" stroke="currentColor" strokeWidth="1.5" opacity="0.15" />
            
            {/* Star Glow Area */}
            <circle cx="16" cy="8" r="8" fill="url(#sk-glass)" />

            {/* Wand Stick Crisp Outline */}
            <path d="M4 20 L14.5 9.5" stroke="currentColor" strokeWidth="2.5" opacity="0.9" />
            
            {/* Exquisite Detail: Inner Wand Highlight */}
            <path d="M5.5 18.5 L7.5 16.5" stroke="currentColor" strokeWidth="1.5" opacity="0.5" />
            
            {/* Tip Star (Glass Fill + Outline) */}
            <path d="M16 2 Q16 8 22 8 Q16 8 16 14 Q16 8 10 8 Q16 8 16 2z" 
                  fill="currentColor" fillOpacity="0.15" stroke="currentColor" strokeWidth="1.5" opacity="0.9" />
            
            {/* Exquisite Detail: Inner Star Reflection / Facet */}
            <path d="M16 5.5 Q16 8 18.5 8 Q16 8 16 10.5 Q16 8 13.5 8 Q16 8 16 5.5z" fill="currentColor" opacity="0.4" />
            
            {/* Elegant Sparkles / Magic Dust */}
            <path d="M7 2 Q7 5 10 5 Q7 5 7 8 Q7 5 4 5 Q7 5 7 2z" fill="currentColor" fillOpacity="0.15" stroke="currentColor" strokeWidth="1" opacity="0.8" />
            <path d="M19 14 Q19 16 21 16 Q19 16 19 18 Q19 16 17 16 Q19 16 19 14z" fill="currentColor" fillOpacity="0.2" stroke="currentColor" strokeWidth="1" opacity="0.7" />
            
            <circle cx="11" cy="14" r="1.5" fill="currentColor" opacity="0.4" />
            <circle cx="12" cy="4" r="1" fill="currentColor" opacity="0.5" />
        </g>
    </svg>
);

export const Reasoning3DIcon = (props: React.SVGProps<SVGSVGElement>) => (
    <svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" {...props}>
        <defs>
            <radialGradient id="rs-glass" cx="50%" cy="50%" r="50%">
                <stop offset="0%" stopColor="currentColor" stopOpacity="0.25" />
                <stop offset="100%" stopColor="currentColor" stopOpacity="0.0" />
            </radialGradient>
        </defs>
        <g strokeLinecap="round" strokeLinejoin="round">
            {/* 3D Depth Shadow/Glow */}
            <path d="M9 18h6M10 22h4M15.09 14c.18-.98.65-1.74 1.41-2.5A6 6 0 1 0 7.5 11.5c.76.76 1.23 1.52 1.41 2.5h6.18z" 
                  transform="translate(0, 1.5)" stroke="currentColor" strokeWidth="3" opacity="0.15" />
            
            {/* Glass Fill */}
            <path d="M15.09 14c.18-.98.65-1.74 1.41-2.5A6 6 0 1 0 7.5 11.5c.76.76 1.23 1.52 1.41 2.5h6.18z" 
                  fill="url(#rs-glass)" />
            
            {/* Crisp Outline */}
            <path d="M9 18h6M10 22h4M15.09 14c.18-.98.65-1.74 1.41-2.5A6 6 0 1 0 7.5 11.5c.76.76 1.23 1.52 1.41 2.5h6.18z" 
                  stroke="currentColor" strokeWidth="1.5" opacity="0.9" />
            
            {/* Inner Filament */}
            <path d="M12 7v4M12 11l-1.5 1.5M12 11l1.5 1.5" stroke="currentColor" strokeWidth="1.5" opacity="0.7" />
            
            {/* Exquisite Detail: Glass Bulb Arc Shine */}
            <path d="M8.5 7.5A3.5 3.5 0 0 1 12 4.5" stroke="currentColor" strokeWidth="1.5" opacity="0.4" />
        </g>
    </svg>
);
