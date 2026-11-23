import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
    Bot,
    Brain,
    Brush,
    CalendarClock,
    Cog,
    FolderOpen,
    Globe,
    HardDrive,
    Keyboard,
    MessageCircleMore,
    Mic,
    MonitorSmartphone,
    Moon,
    Palette,
    Paperclip,
    Plug,
    Puzzle,
    Radio,
    Search,
    Sparkles,
    Users,
    Volume2,
    Wand2,
    Webhook,
    Zap,
    GitBranch,
    BarChart3,
    Info,
    Eye,
    Type as TypeIcon,
    WrapText,
    Pointer,
    Bug,
    Play,
    FileCode,
    Image,
    Music,
    Bomb,
    Camera,
    Download,
    LayoutGrid,
    MessageSquarePlus,
    Columns3,
} from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import type { SettingsNavItem, SettingsToggleItem, SettingsDeepItem, PaletteActionItem, ActionRunContext } from '@/lib/commandPaletteRegistry';
import { getNestedValue, buildNestedUpdate } from '@/lib/commandPaletteRegistry';
import { useSettings } from '@/hooks/useSettings';
import { useIsWin98Theme } from '@/hooks/useIsWin98Theme';
import { chatApiClient, ThreadSearchResult } from '@/services';

// ---------------------------------------------------------------------------
// Static registry: Settings navigation items
// ---------------------------------------------------------------------------

const SETTINGS_NAV_ITEMS: SettingsNavItem[] = [
    { type: 'settings-nav', id: 'general', labelKey: 'settings.general.title', keywords: ['general', 'language', 'theme', 'tray', 'autostart'], icon: Cog },
    {
        type: 'settings-nav',
        id: 'providers',
        labelKey: 'settings.providers.title',
        keywords: ['providers', 'api', 'keys', 'openai', 'anthropic', 'gemini'],
        icon: Bot,
    },
    { type: 'settings-nav', id: 'agents', labelKey: 'settings.agents.title', keywords: ['agents', 'orchestration'], icon: GitBranch },
    { type: 'settings-nav', id: 'channels', labelKey: 'settings.channels.title', keywords: ['channels', 'telegram', 'discord', 'feishu'], icon: Radio },
    { type: 'settings-nav', id: 'workspace', labelKey: 'workspace.title', keywords: ['workspace', 'project', 'worktree'], icon: FolderOpen },
    {
        type: 'settings-nav',
        id: 'chat',
        labelKey: 'settings.chat.title',
        keywords: ['chat', 'temperature', 'tokens', 'model', 'streaming'],
        icon: MessageCircleMore,
    },
    { type: 'settings-nav', id: 'rtkSavings', labelKey: 'settings.rtk.title', keywords: ['rtk', 'savings', 'token', 'efficiency'], icon: Zap },
    { type: 'settings-nav', id: 'prompts', labelKey: 'settings.prompts.title', keywords: ['prompts', 'library', 'quick'], icon: Sparkles },
    { type: 'settings-nav', id: 'memory', labelKey: 'settings.memory.title', keywords: ['memory', 'rag', 'embedding', 'semantic'], icon: Brain },
    { type: 'settings-nav', id: 'mcp', labelKey: 'settings.mcp.title', keywords: ['mcp', 'server', 'model context protocol'], icon: Plug },
    { type: 'settings-nav', id: 'skills', labelKey: 'settings.skills.title', keywords: ['skills', 'library'], icon: Wand2 },
    { type: 'settings-nav', id: 'plugins', labelKey: 'settings.plugins.title', keywords: ['plugins', 'extensions'], icon: Puzzle },
    { type: 'settings-nav', id: 'hooks', labelKey: 'settings.hooks.title', keywords: ['hooks', 'automation', 'triggers'], icon: Webhook },
    { type: 'settings-nav', id: 'whisper', labelKey: 'settings.whisper.title', keywords: ['whisper', 'speech', 'voice', 'stt'], icon: Mic },
    { type: 'settings-nav', id: 'tts', labelKey: 'commandPalette.settings.tts', keywords: ['tts', 'text to speech', 'voice', 'elevenlabs'], icon: Volume2 },
    { type: 'settings-nav', id: 'people', labelKey: 'commandPalette.settings.people', keywords: ['people', 'users', 'profiles'], icon: Users },
    { type: 'settings-nav', id: 'websearch', labelKey: 'settings.webSearch.title', keywords: ['web', 'search', 'google'], icon: Search },
    {
        type: 'settings-nav',
        id: 'chromeRelay',
        labelKey: 'commandPalette.settings.chromeRelay',
        keywords: ['chrome', 'relay', 'browser'],
        icon: MonitorSmartphone,
    },
    { type: 'settings-nav', id: 'ui', labelKey: 'settings.ui.title', keywords: ['ui', 'interface', 'font', 'sidebar', 'density'], icon: Palette },
    { type: 'settings-nav', id: 'themeConfig', labelKey: 'settings.themeConfig.title', keywords: ['theme', 'color', 'scheme', 'nvchad'], icon: Brush },
    { type: 'settings-nav', id: 'network', labelKey: 'settings.network.title', keywords: ['network', 'proxy', 'timeout'], icon: Globe },
    {
        type: 'settings-nav',
        id: 'keybindings',
        labelKey: 'settings.keybindings.title',
        keywords: ['keybindings', 'keyboard', 'shortcuts', 'hotkeys'],
        icon: Keyboard,
    },
    { type: 'settings-nav', id: 'data', labelKey: 'settings.data.title', keywords: ['data', 'backup', 'sync', 'storage'], icon: HardDrive },
    { type: 'settings-nav', id: 'usage', labelKey: 'settings.usage.title', keywords: ['usage', 'analytics', 'statistics'], icon: BarChart3 },
    { type: 'settings-nav', id: 'about', labelKey: 'settings.about.title', keywords: ['about', 'version', 'update'], icon: Info },
];

// ---------------------------------------------------------------------------
// Static registry: Actions — every directly-invocable feature, Raycast-style.
// All of them reuse existing entry points (window.* bridges / the moreMenu
// action IPC that the sidebars and WindowCaptureHost already listen to), so
// the palette is a second door, never a second implementation.
// ---------------------------------------------------------------------------

const PALETTE_ACTIONS: PaletteActionItem[] = [
    {
        type: 'action',
        id: 'action:capture-window',
        labelKey: 'capture.title',
        fallbackLabel: 'Capture Window',
        keywords: ['capture', 'screenshot', 'window', 'redact', 'privacy', 'share'],
        icon: Camera,
        // Same IPC round-trip the more-menu uses; WindowCaptureHost listens.
        run: () => window.moreMenu?.emit('open-window-capture'),
    },
    {
        type: 'action',
        id: 'action:new-chat',
        labelKey: 'chat.newChat',
        fallbackLabel: 'New Chat',
        keywords: ['new', 'chat', 'thread', 'conversation', 'create'],
        icon: MessageSquarePlus,
        run: ({ navigate }) => navigate('/'),
    },
    {
        type: 'action',
        id: 'action:quick-chat',
        labelKey: 'settings.quickChat.title',
        fallbackLabel: 'Quick Chat',
        keywords: ['quick', 'chat', 'popup', 'floating'],
        icon: Zap,
        run: () => window.quickChatWindow?.toggle().catch(console.error),
    },
    {
        type: 'action',
        id: 'action:gallery',
        labelKey: 'gallery.title',
        fallbackLabel: 'Gallery',
        keywords: ['gallery', 'images', 'pictures', 'media'],
        icon: Image,
        run: () => window.galleryWindow?.open().catch(console.error),
    },
    {
        type: 'action',
        id: 'action:live-coding',
        labelKey: 'liveCoding.title',
        fallbackLabel: 'Live Coding',
        keywords: ['live', 'coding', 'music', 'strudel'],
        icon: Music,
        run: () => window.liveCodingWindow?.open().catch(console.error),
    },
    {
        type: 'action',
        id: 'action:time-clues',
        labelKey: 'timeClues.title',
        fallbackLabel: 'Time clues',
        keywords: ['time', 'clues', 'dates', 'reminders', 'schedule', 'calendar', 'day'],
        icon: CalendarClock,
        // The dialogs listen for these; the same actions the "..." menu emits.
        run: () => window.moreMenu?.emit('open-time-clues'),
    },
    {
        type: 'action',
        id: 'action:references',
        labelKey: 'references.scratch.title',
        fallbackLabel: 'References',
        keywords: ['references', 'scratch', 'saved', 'clips', 'snippets', 'attach'],
        icon: Paperclip,
        run: () => window.moreMenu?.emit('open-references'),
    },
    {
        type: 'action',
        id: 'action:prompt-apps',
        labelKey: 'promptApps.manage',
        fallbackLabel: 'Manage Prompt Apps',
        keywords: ['prompt', 'apps', 'manage', 'library'],
        icon: LayoutGrid,
        // The sidebars listen for this and open the manager.
        run: () => window.moreMenu?.emit('open-prompt-apps-manager'),
    },
    {
        type: 'action',
        id: 'action:reset-layout',
        labelKey: 'layout.reset',
        fallbackLabel: 'Reset Layout',
        keywords: ['layout', 'reset', 'restore', 'default', 'sidebar', 'width', 'panel', 'columns'],
        icon: Columns3,
        run: ({ resetLayout }) => resetLayout(),
    },
    {
        type: 'action',
        id: 'action:check-updates',
        labelKey: 'commandPalette.action.checkUpdates',
        fallbackLabel: 'Check for Updates',
        keywords: ['update', 'upgrade', 'version', 'release', 'check'],
        icon: Download,
        run: () => window.settingsWindow?.open('about').catch(console.error),
    },
    {
        type: 'action',
        id: 'action:minesweeper',
        labelKey: 'minesweeper.title',
        fallbackLabel: 'Minesweeper',
        keywords: ['minesweeper', 'game', 'win98'],
        icon: Bomb,
        when: ({ isWin98 }) => isWin98,
        run: () => window.minesweeperWindow?.open().catch(console.error),
    },
];

// ---------------------------------------------------------------------------
// Static registry: Toggleable settings
// ---------------------------------------------------------------------------

const TOGGLEABLE_SETTINGS: SettingsToggleItem[] = [
    {
        type: 'settings-toggle',
        id: 'toggle:general.theme',
        labelKey: 'commandPalette.toggle.theme',
        keywords: ['theme', 'dark', 'light', 'appearance', 'mode'],
        icon: Moon,
        path: 'general.theme',
        mode: 'cycle',
        cycleValues: ['light', 'dark', 'system'],
        cycleLabelKeys: {
            light: 'commandPalette.theme.light',
            dark: 'commandPalette.theme.dark',
            system: 'commandPalette.theme.system',
        },
    },
    {
        type: 'settings-toggle',
        id: 'toggle:chat.streamResponse',
        labelKey: 'commandPalette.toggle.streamResponse',
        keywords: ['stream', 'streaming', 'response', 'realtime'],
        icon: Play,
        path: 'chat.streamResponse',
    },
    {
        type: 'settings-toggle',
        id: 'toggle:chat.showTokenUsage',
        labelKey: 'commandPalette.toggle.showTokenUsage',
        keywords: ['token', 'usage', 'count', 'statistics'],
        icon: Eye,
        path: 'chat.showTokenUsage',
    },
    {
        type: 'settings-toggle',
        id: 'toggle:chat.enableMarkdown',
        labelKey: 'commandPalette.toggle.enableMarkdown',
        keywords: ['markdown', 'render', 'format'],
        icon: FileCode,
        path: 'chat.enableMarkdown',
    },
    {
        type: 'settings-toggle',
        id: 'toggle:chat.infographicEnabled',
        labelKey: 'commandPalette.toggle.infographic',
        keywords: ['infographic', 'visualization', 'chart'],
        icon: Image,
        path: 'chat.infographicEnabled',
    },
    {
        type: 'settings-toggle',
        id: 'toggle:chat.soundEffects.enabled',
        labelKey: 'commandPalette.toggle.soundEffects',
        keywords: ['sound', 'effects', 'audio', 'notification'],
        icon: Music,
        path: 'chat.soundEffects.enabled',
    },
    {
        type: 'settings-toggle',
        id: 'toggle:memory.enabled',
        labelKey: 'commandPalette.toggle.memory',
        keywords: ['memory', 'rag', 'remember'],
        icon: Brain,
        path: 'memory.enabled',
    },
    {
        type: 'settings-toggle',
        id: 'toggle:ui.showLineNumbers',
        labelKey: 'commandPalette.toggle.lineNumbers',
        keywords: ['line', 'numbers', 'code'],
        icon: TypeIcon,
        path: 'ui.showLineNumbers',
    },
    {
        type: 'settings-toggle',
        id: 'toggle:ui.wordWrap',
        labelKey: 'commandPalette.toggle.wordWrap',
        keywords: ['word', 'wrap', 'text'],
        icon: WrapText,
        path: 'ui.wordWrap',
    },
    {
        type: 'settings-toggle',
        id: 'toggle:ui.useSystemCaret',
        labelKey: 'commandPalette.toggle.systemCaret',
        keywords: ['caret', 'cursor', 'system', 'input'],
        icon: Pointer,
        path: 'ui.useSystemCaret',
    },
    {
        type: 'settings-toggle',
        id: 'toggle:whisper.enabled',
        labelKey: 'commandPalette.toggle.whisper',
        keywords: ['whisper', 'speech', 'voice', 'stt'],
        icon: Mic,
        path: 'whisper.enabled',
    },
    {
        type: 'settings-toggle',
        id: 'toggle:advanced.debugMode',
        labelKey: 'commandPalette.toggle.debugMode',
        keywords: ['debug', 'developer', 'dev'],
        icon: Bug,
        path: 'advanced.debugMode',
    },
];

// ---------------------------------------------------------------------------
// Static registry: Deep settings items (individual setting items across all tabs)
// ---------------------------------------------------------------------------

const DEEP_SETTINGS_ITEMS: SettingsDeepItem[] = [
    // --- General ---
    {
        type: 'settings-deep',
        id: 'deep:general.toolModel',
        labelKey: 'commandPalette.deep.toolModel',
        keywords: ['tool', 'model', 'agent'],
        tab: 'general',
        anchor: 'settings-general-tool-model',
    },
    {
        type: 'settings-deep',
        id: 'deep:general.codingAgent',
        labelKey: 'commandPalette.deep.codingAgent',
        keywords: ['coding', 'agent', 'acp', 'claude code'],
        tab: 'general',
        anchor: 'settings-general-coding-agent',
    },
    {
        type: 'settings-deep',
        id: 'deep:general.language',
        labelKey: 'commandPalette.deep.language',
        keywords: ['language', 'locale', 'i18n'],
        tab: 'general',
        anchor: 'settings-general-language',
    },
    {
        type: 'settings-deep',
        id: 'deep:general.appIcon',
        labelKey: 'commandPalette.deep.appIcon',
        keywords: ['icon', 'app', 'logo'],
        tab: 'general',
        anchor: 'settings-general-app-icon',
    },
    {
        type: 'settings-deep',
        id: 'deep:general.startup',
        labelKey: 'commandPalette.deep.startup',
        keywords: ['startup', 'autostart', 'boot', 'launch'],
        tab: 'general',
        anchor: 'settings-general-startup',
    },
    {
        type: 'settings-deep',
        id: 'deep:general.window',
        labelKey: 'commandPalette.deep.window',
        keywords: ['window', 'tray', 'minimize', 'close'],
        tab: 'general',
        anchor: 'settings-general-window',
    },
    {
        type: 'settings-deep',
        id: 'deep:general.quickChat',
        labelKey: 'commandPalette.deep.quickChat',
        keywords: ['quick', 'chat', 'blur', 'hide'],
        tab: 'general',
        anchor: 'settings-general-quick-chat',
    },
    {
        type: 'settings-deep',
        id: 'deep:general.permissions',
        labelKey: 'commandPalette.deep.permissions',
        keywords: ['permission', 'approve', 'auto', 'tool'],
        tab: 'general',
        anchor: 'settings-general-permissions',
    },
    // --- Chat ---
    {
        type: 'settings-deep',
        id: 'deep:chat.temperature',
        labelKey: 'commandPalette.deep.temperature',
        keywords: ['temperature', 'randomness', 'creative'],
        tab: 'chat',
        anchor: 'settings-chat-parameters',
    },
    {
        type: 'settings-deep',
        id: 'deep:chat.maxTokens',
        labelKey: 'commandPalette.deep.maxTokens',
        keywords: ['max', 'tokens', 'length', 'limit'],
        tab: 'chat',
        anchor: 'settings-chat-parameters',
    },
    {
        type: 'settings-deep',
        id: 'deep:chat.streaming',
        labelKey: 'commandPalette.deep.streaming',
        keywords: ['stream', 'streaming', 'realtime', 'response'],
        tab: 'chat',
        anchor: 'settings-chat-response',
    },
    {
        type: 'settings-deep',
        id: 'deep:chat.tokenUsage',
        labelKey: 'commandPalette.deep.tokenUsage',
        keywords: ['token', 'usage', 'count', 'display'],
        tab: 'chat',
        anchor: 'settings-chat-response',
    },
    {
        type: 'settings-deep',
        id: 'deep:chat.markdown',
        labelKey: 'commandPalette.deep.markdown',
        keywords: ['markdown', 'render', 'format'],
        tab: 'chat',
        anchor: 'settings-chat-response',
    },
    {
        type: 'settings-deep',
        id: 'deep:chat.singleDollarMath',
        labelKey: 'commandPalette.deep.singleDollarMath',
        keywords: ['math', 'latex', 'dollar', 'equation'],
        tab: 'chat',
        anchor: 'settings-chat-response',
    },
    {
        type: 'settings-deep',
        id: 'deep:chat.infographic',
        labelKey: 'commandPalette.deep.infographic',
        keywords: ['infographic', 'visualization', 'chart'],
        tab: 'chat',
        anchor: 'settings-chat-response',
    },
    {
        type: 'settings-deep',
        id: 'deep:chat.autoSuggestions',
        labelKey: 'commandPalette.deep.autoSuggestions',
        keywords: ['suggestion', 'auto', 'recommend'],
        tab: 'chat',
        anchor: 'settings-chat-response',
    },
    {
        type: 'settings-deep',
        id: 'deep:chat.toolSelection',
        labelKey: 'commandPalette.deep.toolSelection',
        keywords: ['tool', 'selection', 'auto', 'default'],
        tab: 'chat',
        anchor: 'settings-chat-tool-selection',
    },
    {
        type: 'settings-deep',
        id: 'deep:chat.skillSelection',
        labelKey: 'commandPalette.deep.skillSelection',
        keywords: ['skill', 'selection', 'auto', 'default'],
        tab: 'chat',
        anchor: 'settings-chat-skill-selection',
    },
    {
        type: 'settings-deep',
        id: 'deep:chat.soundEffects',
        labelKey: 'commandPalette.deep.soundEffects',
        keywords: ['sound', 'effects', 'audio', 'preset', 'volume'],
        tab: 'chat',
        anchor: 'settings-chat-sound-effects',
    },
    {
        type: 'settings-deep',
        id: 'deep:chat.autoCompact',
        labelKey: 'commandPalette.deep.autoCompact',
        keywords: ['compact', 'auto', 'context', 'compress'],
        tab: 'chat',
        anchor: 'settings-chat-auto-compact',
    },
    {
        type: 'settings-deep',
        id: 'deep:chat.hashlineEdit',
        labelKey: 'commandPalette.deep.hashlineEdit',
        keywords: ['hashline', 'edit', 'mode'],
        tab: 'chat',
        anchor: 'settings-chat-hashline-edit',
    },
    {
        type: 'settings-deep',
        id: 'deep:chat.skillModel',
        labelKey: 'commandPalette.deep.skillModel',
        keywords: ['skill', 'model', 'routing', 'router'],
        tab: 'chat',
        anchor: 'settings-chat-skill-model',
    },
    {
        type: 'settings-deep',
        id: 'deep:chat.listUnpickedSkills',
        labelKey: 'commandPalette.deep.listUnpickedSkills',
        keywords: ['skill', 'unpicked', 'names', 'context'],
        tab: 'chat',
        anchor: 'settings-chat-unpicked-skills',
    },
    // --- UI ---
    {
        type: 'settings-deep',
        id: 'deep:ui.theme',
        labelKey: 'commandPalette.deep.uiTheme',
        keywords: ['theme', 'dark', 'light', 'appearance'],
        tab: 'ui',
        anchor: 'settings-ui-theme',
    },
    {
        type: 'settings-deep',
        id: 'deep:ui.font',
        labelKey: 'commandPalette.deep.font',
        keywords: ['font', 'family', 'size', 'typography'],
        tab: 'ui',
        anchor: 'settings-ui-font',
    },
    {
        type: 'settings-deep',
        id: 'deep:ui.density',
        labelKey: 'commandPalette.deep.density',
        keywords: ['density', 'compact', 'spacious', 'comfortable', 'layout'],
        tab: 'ui',
        anchor: 'settings-ui-layout',
    },
    {
        type: 'settings-deep',
        id: 'deep:ui.sidebarWidth',
        labelKey: 'commandPalette.deep.sidebarWidth',
        keywords: ['sidebar', 'width', 'layout'],
        tab: 'ui',
        anchor: 'settings-ui-layout',
    },
    {
        type: 'settings-deep',
        id: 'deep:ui.sidebarMode',
        labelKey: 'commandPalette.deep.sidebarMode',
        keywords: ['sidebar', 'mode', 'simple', 'gtd', 'project'],
        tab: 'ui',
        anchor: 'settings-ui-sidebar',
    },
    {
        type: 'settings-deep',
        id: 'deep:ui.lineNumbers',
        labelKey: 'commandPalette.deep.lineNumbers',
        keywords: ['line', 'numbers', 'code', 'editor'],
        tab: 'ui',
        anchor: 'settings-ui-editor',
    },
    {
        type: 'settings-deep',
        id: 'deep:ui.wordWrap',
        labelKey: 'commandPalette.deep.uiWordWrap',
        keywords: ['word', 'wrap', 'text', 'editor'],
        tab: 'ui',
        anchor: 'settings-ui-editor',
    },
    {
        type: 'settings-deep',
        id: 'deep:ui.minimap',
        labelKey: 'commandPalette.deep.minimap',
        keywords: ['minimap', 'navigation', 'code'],
        tab: 'ui',
        anchor: 'settings-ui-editor',
    },
    {
        type: 'settings-deep',
        id: 'deep:ui.systemCaret',
        labelKey: 'commandPalette.deep.systemCaret',
        keywords: ['caret', 'cursor', 'system', 'native'],
        tab: 'ui',
        anchor: 'settings-ui-editor',
    },
    {
        type: 'settings-deep',
        id: 'deep:ui.toolCardExpand',
        labelKey: 'commandPalette.deep.toolCardExpand',
        keywords: ['tool', 'card', 'expand', 'collapse', 'default'],
        tab: 'ui',
        anchor: 'settings-ui-editor',
    },
    {
        type: 'settings-deep',
        id: 'deep:ui.terminalFont',
        labelKey: 'commandPalette.deep.terminalFont',
        keywords: ['terminal', 'font', 'console'],
        tab: 'ui',
        anchor: 'settings-ui-terminal',
    },
    {
        type: 'settings-deep',
        id: 'deep:ui.persistTerminals',
        labelKey: 'commandPalette.deep.persistTerminals',
        keywords: ['terminal', 'persist', 'keep', 'session'],
        tab: 'ui',
        anchor: 'settings-ui-terminal',
    },
    {
        type: 'settings-deep',
        id: 'deep:ui.terminalCursorBlink',
        labelKey: 'commandPalette.deep.terminalCursorBlink',
        keywords: ['terminal', 'cursor', 'blink', 'caret'],
        tab: 'ui',
        anchor: 'settings-ui-terminal',
    },
    // --- Network ---
    {
        type: 'settings-deep',
        id: 'deep:network.proxy',
        labelKey: 'commandPalette.deep.proxy',
        keywords: ['proxy', 'http', 'socks', 'host', 'port'],
        tab: 'network',
        anchor: 'settings-network-proxy',
    },
    {
        type: 'settings-deep',
        id: 'deep:network.timeout',
        labelKey: 'commandPalette.deep.timeout',
        keywords: ['timeout', 'retry', 'request', 'network'],
        tab: 'network',
        anchor: 'settings-network-parameters',
    },
    // --- Memory ---
    {
        type: 'settings-deep',
        id: 'deep:memory.config',
        labelKey: 'commandPalette.deep.memoryConfig',
        keywords: ['memory', 'rag', 'embedding', 'similarity', 'threshold'],
        tab: 'memory',
        anchor: '',
    },
    // --- Keybindings ---
    {
        type: 'settings-deep',
        id: 'deep:keybindings.shortcuts',
        labelKey: 'commandPalette.deep.shortcuts',
        keywords: ['keybinding', 'shortcut', 'hotkey', 'keyboard'],
        tab: 'keybindings',
        anchor: '',
    },
    // --- Whisper ---
    {
        type: 'settings-deep',
        id: 'deep:whisper.model',
        labelKey: 'commandPalette.deep.whisperModel',
        keywords: ['whisper', 'model', 'speech', 'language', 'download'],
        tab: 'whisper',
        anchor: '',
    },
    // --- TTS ---
    {
        type: 'settings-deep',
        id: 'deep:tts.provider',
        labelKey: 'commandPalette.deep.ttsProvider',
        keywords: ['tts', 'voice', 'provider', 'elevenlabs', 'openai', 'local'],
        tab: 'tts',
        anchor: '',
    },
    // --- Web Search ---
    {
        type: 'settings-deep',
        id: 'deep:websearch.engine',
        labelKey: 'commandPalette.deep.searchEngine',
        keywords: ['search', 'engine', 'google', 'xiaohongshu'],
        tab: 'websearch',
        anchor: '',
    },
    // --- Data ---
    {
        type: 'settings-deep',
        id: 'deep:data.backup',
        labelKey: 'commandPalette.deep.backup',
        keywords: ['backup', 'restore', 'export', 'import', 'data'],
        tab: 'data',
        anchor: '',
    },
    { type: 'settings-deep', id: 'deep:data.sync', labelKey: 'commandPalette.deep.cloudSync', keywords: ['cloud', 'sync', 'icloud'], tab: 'data', anchor: '' },
    // --- Theme Config ---
    {
        type: 'settings-deep',
        id: 'deep:themeConfig.dark',
        labelKey: 'commandPalette.deep.darkTheme',
        keywords: ['dark', 'theme', 'color', 'scheme'],
        tab: 'themeConfig',
        anchor: '',
    },
    {
        type: 'settings-deep',
        id: 'deep:themeConfig.light',
        labelKey: 'commandPalette.deep.lightTheme',
        keywords: ['light', 'theme', 'color', 'scheme'],
        tab: 'themeConfig',
        anchor: '',
    },
];

// ---------------------------------------------------------------------------
// Resolved item types (with translated labels and current values)
// ---------------------------------------------------------------------------

export interface ResolvedSettingsDeep {
    type: 'settings-deep';
    id: string;
    label: string;
    keywords: string[];
    tab: string;
    anchor: string;
    /** Tab display name for breadcrumb */
    tabLabel: string;
}

export interface ResolvedSettingsNav {
    type: 'settings-nav';
    id: string;
    label: string;
    keywords: string[];
    icon: LucideIcon;
}

export interface ResolvedSettingsToggle {
    type: 'settings-toggle';
    id: string;
    label: string;
    keywords: string[];
    icon: LucideIcon;
    path: string;
    currentValue: unknown;
    mode: 'boolean' | 'cycle';
    cycleValues?: string[];
    currentCycleLabel?: string;
}

export interface ResolvedThreadResult {
    type: 'thread';
    id: string;
    threadId: string;
    title: string;
    snippet: string;
    matchCount: number;
    updatedAt: string;
}

export interface ResolvedAction {
    type: 'action';
    id: string;
    label: string;
    keywords: string[];
    icon: LucideIcon;
    run: (ctx: ActionRunContext) => void | Promise<unknown>;
}

export type ResolvedCommandItem = ResolvedSettingsNav | ResolvedSettingsToggle | ResolvedSettingsDeep | ResolvedThreadResult | ResolvedAction;

// ---------------------------------------------------------------------------
// Hook
// ---------------------------------------------------------------------------

export function useCommandPaletteItems(query: string, open: boolean) {
    const { t } = useTranslation();
    const { settings, updateSettings } = useSettings();
    const isWin98 = useIsWin98Theme();

    // --- Resolved action items ---
    const actionItems = useMemo<ResolvedAction[]>(
        () =>
            PALETTE_ACTIONS.filter(item => !item.when || item.when({ isWin98 })).map(item => ({
                type: 'action' as const,
                id: item.id,
                label: t(item.labelKey, item.fallbackLabel),
                keywords: [...item.keywords, t(item.labelKey, item.fallbackLabel)],
                icon: item.icon,
                run: item.run,
            })),
        [t, isWin98]
    );

    // --- Resolved settings nav items ---
    const settingsNavItems = useMemo<ResolvedSettingsNav[]>(
        () =>
            SETTINGS_NAV_ITEMS.map(item => ({
                type: 'settings-nav' as const,
                id: item.id,
                label: t(item.labelKey, item.id),
                keywords: [...item.keywords, t(item.labelKey, item.id)],
                icon: item.icon,
            })),
        [t]
    );

    // --- Resolved toggle items ---
    const toggleItems = useMemo<ResolvedSettingsToggle[]>(() => {
        if (!settings) return [];
        return TOGGLEABLE_SETTINGS.map(item => {
            const currentValue = getNestedValue(settings as unknown as Record<string, unknown>, item.path);
            const mode = item.mode ?? 'boolean';
            let currentCycleLabel: string | undefined;
            if (mode === 'cycle' && item.cycleLabelKeys && typeof currentValue === 'string') {
                const key = item.cycleLabelKeys[currentValue];
                currentCycleLabel = key ? t(key, currentValue) : String(currentValue);
            }
            return {
                type: 'settings-toggle' as const,
                id: item.id,
                label: t(item.labelKey, item.id),
                keywords: [...item.keywords, t(item.labelKey, item.id)],
                icon: item.icon,
                path: item.path,
                currentValue,
                mode,
                cycleValues: item.cycleValues,
                currentCycleLabel,
            };
        });
    }, [settings, t]);

    // --- Resolved deep settings items ---
    const deepSettingsItems = useMemo<ResolvedSettingsDeep[]>(
        () =>
            DEEP_SETTINGS_ITEMS.map(item => {
                // Find the nav item to get the tab label
                const navItem = SETTINGS_NAV_ITEMS.find(n => n.id === item.tab);
                const tabLabel = navItem ? t(navItem.labelKey, item.tab) : item.tab;
                return {
                    type: 'settings-deep' as const,
                    id: item.id,
                    label: t(item.labelKey, item.id),
                    keywords: [...item.keywords, t(item.labelKey, item.id), tabLabel],
                    tab: item.tab,
                    anchor: item.anchor,
                    tabLabel,
                };
            }),
        [t]
    );

    // --- Toggle handler ---
    const handleToggle = useCallback(
        (item: ResolvedSettingsToggle) => {
            if (!settings) return;
            let newValue: unknown;
            if (item.mode === 'cycle' && item.cycleValues) {
                const idx = item.cycleValues.indexOf(String(item.currentValue));
                newValue = item.cycleValues[(idx + 1) % item.cycleValues.length];
            } else {
                newValue = !item.currentValue;
            }
            const update = buildNestedUpdate(settings, item.path, newValue);
            updateSettings(update);
        },
        [settings, updateSettings]
    );

    // --- Async thread search ---
    const [threadResults, setThreadResults] = useState<ResolvedThreadResult[]>([]);
    const [isSearchingThreads, setIsSearchingThreads] = useState(false);
    const abortRef = useRef<AbortController | null>(null);
    const requestIdRef = useRef(0);

    // Debounced query for thread search
    const [debouncedQuery, setDebouncedQuery] = useState('');
    useEffect(() => {
        if (!open) {
            setDebouncedQuery('');
            return;
        }
        const trimmed = query.trim();
        if (trimmed.length < 2) {
            setDebouncedQuery('');
            return;
        }
        const id = window.setTimeout(() => setDebouncedQuery(trimmed), 300);
        return () => window.clearTimeout(id);
    }, [open, query]);

    useEffect(() => {
        if (!open) {
            setThreadResults([]);
            setIsSearchingThreads(false);
            requestIdRef.current += 1;
            return;
        }

        if (abortRef.current) {
            abortRef.current.abort();
            abortRef.current = null;
        }

        if (!debouncedQuery) {
            setThreadResults([]);
            setIsSearchingThreads(false);
            requestIdRef.current += 1;
            return;
        }

        const currentId = ++requestIdRef.current;
        setIsSearchingThreads(true);
        const controller = new AbortController();
        abortRef.current = controller;

        chatApiClient
            .searchThreads(debouncedQuery, { signal: controller.signal })
            .then((data: ThreadSearchResult[]) => {
                if (requestIdRef.current !== currentId) return;
                setThreadResults(
                    data.map(r => ({
                        type: 'thread' as const,
                        id: `thread:${r.id}`,
                        threadId: r.id,
                        title: r.title,
                        snippet: buildSnippet(r, debouncedQuery),
                        matchCount: r.matchCount,
                        updatedAt: r.updatedAt,
                    }))
                );
            })
            .catch(err => {
                if (requestIdRef.current !== currentId) return;
                if (err.name === 'AbortError') return;
                setThreadResults([]);
            })
            .finally(() => {
                if (requestIdRef.current === currentId) {
                    setIsSearchingThreads(false);
                    abortRef.current = null;
                }
            });

        return () => controller.abort();
    }, [open, debouncedQuery]);

    return {
        actionItems,
        settingsNavItems,
        toggleItems,
        deepSettingsItems,
        threadResults,
        isSearchingThreads,
        handleToggle,
    };
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

function buildSnippet(result: ThreadSearchResult, query: string): string {
    if (!result.messages || result.messages.length === 0) return '';
    const normalized = query.toLowerCase();

    for (const message of result.messages) {
        const text = extractText(message);
        if (!text) continue;
        const idx = text.toLowerCase().indexOf(normalized);
        if (idx !== -1) {
            const start = Math.max(0, idx - 40);
            const end = Math.min(text.length, idx + normalized.length + 40);
            const prefix = start > 0 ? '…' : '';
            const suffix = end < text.length ? '…' : '';
            return `${prefix}${text.slice(start, end)}${suffix}`;
        }
    }

    return extractText(result.messages[0]).slice(0, 120);
}

// eslint-disable-next-line @typescript-eslint/no-explicit-any
function extractText(message: any): string {
    const parts = message?.message?.parts ?? message?.message?.content;
    if (!Array.isArray(parts)) return '';
    return parts
        .filter((p: { type: string; text?: string }) => p.type === 'text' && p.text)
        .map((p: { text: string }) => p.text)
        .join('\n\n');
}
