/**
 * go-bridge(turns): built-in tools whose common path the Go turn runner runs
 * itself (server-go/internal/turns/native.go). The tag names the tool kind; Go
 * hands anything it cannot reproduce exactly back to /turn/tool.
 * Symbol.for, so go-turn-bridge.ts needs no tool imports.
 */
export const NATIVE_TOOL = Symbol.for('alma.nativeTool');

export function tagNativeTool<T extends object>(
    tool: T,
    kind:
        | 'Read'
        | 'Write'
        | 'Edit'
        | 'EditHashline'
        | 'PresentationListDesigns'
        | 'PresentationListLayouts'
        | 'PresentationListIcons'
        | 'PresentationValidate'
        | 'Grep'
        | 'Glob'
        | 'Bash'
        | 'BashOutput'
        | 'KillShell'
        | 'WebFetch'
        | 'WebSearch'
        | 'AttemptCompletion'
        | 'widgetReadme'
        | 'widgetRenderer'
        | 'pieChart'
        | 'barChart'
        | 'Skill'
        | 'ToolSearch'
        | 'SlashCommand'
        | 'AskUserQuestion'
        | 'TaskOutput'
        | 'Task'
        | 'BrowserOpen'
        | 'BrowserClick'
        | 'BrowserType'
        | 'BrowserEval'
        | 'BrowserBack'
        | 'BrowserForward'
        | 'BrowserReload'
        | 'BrowserClose'
        | 'BrowserRead'
        | 'BrowserReadDom'
        | 'BrowserScreenshot'
        | 'ChromeRelayListTabs'
        | 'ChromeRelayNavigate'
        | 'ChromeRelayClick'
        | 'ChromeRelayType'
        | 'ChromeRelayScreenshot'
        | 'ChromeRelayRead'
        | 'ChromeRelayReadDom'
        | 'ChromeRelayEval'
        | 'ChromeRelayScroll'
        | 'ChromeRelayUpload'
        | 'ChromeRelayBack'
        | 'ChromeRelayForward'
        | 'ChromeRelayCloseTab'
        | 'run_script'
): T {
    (tool as any)[NATIVE_TOOL] = kind;
    return tool;
}

/**
 * On Windows the Go turn runs only the tools whose win32 paths it matches
 * (native_path_windows.go, pinned by nativeWindows.go.test.ts; Bash under
 * Git Bash or PowerShell by native_bash_windows.go, pinned by
 * nativeBashWindows.go.test.ts, PowerShell found as libuv's search_path;
 * WebFetch, WebSearch and ToolSearch, which touch no paths, as everywhere;
 * run_script in Go's Bun sandbox, with libuv's required variables; Skill
 * and SlashCommand, /ls in the file system's order; Task and TaskOutput,
 * the subagent's environment note naming Git Bash or PowerShell;
 * PresentationValidate, its output_path by path.win32.relative; the
 * in-app browser and Chrome relay tools, screenshots under os.tmpdir()
 * as Node names it, TEMP before TMP).
 */
const WINDOWS_NATIVE_KINDS: ReadonlySet<string> = new Set([
    'Read',
    'Write',
    'Edit',
    'EditHashline',
    'Grep',
    'Glob',
    'Bash',
    'BashOutput',
    'KillShell',
    'AttemptCompletion',
    'widgetReadme',
    'widgetRenderer',
    'pieChart',
    'barChart',
    'AskUserQuestion',
    'PresentationListDesigns',
    'PresentationListLayouts',
    'PresentationListIcons',
    'WebFetch',
    'WebSearch',
    'ToolSearch',
    'run_script',
    'Skill',
    'SlashCommand',
    'Task',
    'TaskOutput',
    'PresentationValidate',
    'BrowserOpen',
    'BrowserClick',
    'BrowserType',
    'BrowserEval',
    'BrowserBack',
    'BrowserForward',
    'BrowserReload',
    'BrowserClose',
    'BrowserRead',
    'BrowserReadDom',
    'BrowserScreenshot',
    'ChromeRelayListTabs',
    'ChromeRelayNavigate',
    'ChromeRelayClick',
    'ChromeRelayType',
    'ChromeRelayScreenshot',
    'ChromeRelayRead',
    'ChromeRelayReadDom',
    'ChromeRelayEval',
    'ChromeRelayScroll',
    'ChromeRelayUpload',
    'ChromeRelayBack',
    'ChromeRelayForward',
    'ChromeRelayCloseTab',
]);

/** Go may run this kind on this platform. */
export function nativeKindOnPlatform(kind: string, platform: NodeJS.Platform = process.platform): boolean {
    return platform !== 'win32' || WINDOWS_NATIVE_KINDS.has(kind);
}

/** Every tool call stays in Node: ALMA_GO_NATIVE_TOOLS=0, or ALMA_NODE_WIN_NATIVE_TOOLS=1 on Windows. */
export function nativeToolsOff(platform: NodeJS.Platform = process.platform, env: NodeJS.ProcessEnv = process.env): boolean {
    return env.ALMA_GO_NATIVE_TOOLS === '0' || (platform === 'win32' && env.ALMA_NODE_WIN_NATIVE_TOOLS === '1');
}
