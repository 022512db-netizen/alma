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
        | 'run_script'
): T {
    (tool as any)[NATIVE_TOOL] = kind;
    return tool;
}
