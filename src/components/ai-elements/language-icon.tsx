import { memo } from 'react';
import { cn } from '@/lib/utils';

// Map language names to devicon icon names
const LANGUAGE_ICON_MAP: Record<string, string> = {
    // Common languages
    javascript: 'javascript',
    js: 'javascript',
    typescript: 'typescript',
    ts: 'typescript',
    python: 'python',
    py: 'python',
    java: 'java',
    c: 'c',
    'c++': 'cplusplus',
    cpp: 'cplusplus',
    'c#': 'csharp',
    csharp: 'csharp',
    cs: 'csharp',
    go: 'go',
    golang: 'go',
    rust: 'rust',
    rs: 'rust',
    ruby: 'ruby',
    rb: 'ruby',
    php: 'php',
    swift: 'swift',
    kotlin: 'kotlin',
    kt: 'kotlin',
    scala: 'scala',
    r: 'r',
    perl: 'perl',
    lua: 'lua',
    dart: 'dart',
    elixir: 'elixir',
    erlang: 'erlang',
    haskell: 'haskell',
    clojure: 'clojure',
    fsharp: 'fsharp',
    'f#': 'fsharp',
    julia: 'julia',
    ocaml: 'ocaml',
    zig: 'zig',

    // Web technologies
    html: 'html5',
    html5: 'html5',
    css: 'css3',
    css3: 'css3',
    sass: 'sass',
    scss: 'sass',
    less: 'less',
    tailwind: 'tailwindcss',
    tailwindcss: 'tailwindcss',

    // Frameworks
    react: 'react',
    jsx: 'react',
    tsx: 'react',
    vue: 'vuejs',
    vuejs: 'vuejs',
    angular: 'angularjs',
    svelte: 'svelte',
    nextjs: 'nextjs',
    nuxt: 'nuxtjs',
    nuxtjs: 'nuxtjs',
    nestjs: 'nestjs',
    express: 'express',
    fastapi: 'fastapi',
    django: 'django',
    flask: 'flask',
    rails: 'rails',
    laravel: 'laravel',
    spring: 'spring',

    // Data & Config
    json: 'json',
    yaml: 'yaml',
    yml: 'yaml',
    xml: 'xml',
    toml: 'tomcat',
    graphql: 'graphql',
    sql: 'azuresqldatabase',
    mysql: 'mysql',
    postgresql: 'postgresql',
    postgres: 'postgresql',
    mongodb: 'mongodb',
    redis: 'redis',

    // DevOps & Tools
    docker: 'docker',
    dockerfile: 'docker',
    kubernetes: 'kubernetes',
    k8s: 'kubernetes',
    terraform: 'terraform',
    ansible: 'ansible',
    nginx: 'nginx',
    apache: 'apache',

    // Shell & Scripting
    bash: 'bash',
    shell: 'bash',
    sh: 'bash',
    zsh: 'bash',
    powershell: 'powershell',
    ps1: 'powershell',

    // Markup & Docs
    markdown: 'markdown',
    md: 'markdown',
    latex: 'latex',
    tex: 'latex',

    // Version Control
    git: 'git',

    // Mobile
    android: 'android',
    ios: 'apple',

    // Other
    vim: 'vim',
    neovim: 'neovim',
    vscode: 'vscode',
    nodejs: 'nodejs',
    node: 'nodejs',
    npm: 'npm',
    yarn: 'yarn',
    webpack: 'webpack',
    vite: 'vitejs',
    babel: 'babel',
    eslint: 'eslint',
    jest: 'jest',
    cmake: 'cmake',
    gradle: 'gradle',
    maven: 'maven',
};

interface LanguageIconProps {
    language: string;
    className?: string;
    size?: number;
}

export const LanguageIcon = memo(function LanguageIcon({ language, className, size = 14 }: LanguageIconProps) {
    const normalizedLang = language.toLowerCase().trim();
    const iconName = LANGUAGE_ICON_MAP[normalizedLang];

    if (!iconName) {
        return null;
    }

    const iconUrl = `https://cdn.jsdelivr.net/gh/devicons/devicon@latest/icons/${iconName}/${iconName}-original.svg`;

    return (
        <img
            src={iconUrl}
            alt={language}
            className={cn('inline-block', className)}
            style={{ width: size, height: size }}
            onError={e => {
                // Hide the image if it fails to load
                (e.target as HTMLImageElement).style.display = 'none';
            }}
        />
    );
});
