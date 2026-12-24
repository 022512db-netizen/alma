# Postmortem: Chrome Relay工具集成问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-082 |
| **严重级别** | P2 - 中等 (功能缺陷影响用户体验) |
| **影响范围** | 所有使用 Chrome Relay 工具进行浏览器自动化的用户 |
| **发生时间** | 2026-02-23 |
| **持续时间** | 约 1.5 小时 |
| **修复 Commits** | 4 个 |

## 事故描述

Chrome Relay 工具集成出现多个关键问题，严重影响用户使用 AI 进行浏览器自动化的体验：

1. **AI 工具选择错误**：AI 倾向于使用截图工具而非文本读取工具来获取网页内容，导致效率低下
2. **截图功能权限不足**：Chrome 扩展缺少必要的 `<all_urls>` 权限，导致程序化截图调用失败
3. **开发环境扩展路径错误**：在开发模式下，扩展路径解析错误，导致无法正确加载扩展
4. **用户手动安装困难**：扩展安装路径隐藏在系统目录中，用户难以找到并手动安装扩展

这些问题导致 Chrome Relay 功能在多种场景下无法正常工作，用户无法有效利用 AI 进行网页内容提取和浏览器自动化操作。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-23 14:45 | 修复扩展路径为用户友好路径 | `3241d3b7` |
| 02-23 15:35 | 调整扩展路径到更易发现的位置 | `f96faffd` |
| 02-23 15:43 | 添加全站权限并修复开发模式路径 | `daeea5c5` |
| 02-23 15:55 | 优化工具描述引导 AI 正确选择工具 | `3e4901e8` |

## 根因分析

### 问题 1: AI 工具选择策略不当

**文件**: `electron/tool-analysis.ts`, `electron/tools/chromeRelay.ts`

**问题**：AI 工具描述不够明确，导致 AI 倾向于使用 `ChromeRelayScreenshot` 进行文本内容读取，而非更高效的 `ChromeRelayRead` 工具。

```typescript
// 问题代码
ChromeRelayScreenshot: 'Take a screenshot of a Chrome browser tab for visual analysis',
ChromeRelayRead: 'Read Chrome browser tab content as markdown text',
```

**修复**：明确指定各工具的使用场景，强调文本内容读取应优先使用 `ChromeRelayRead`。

```typescript
// 修复代码
ChromeRelayScreenshot:
    'Take a visual screenshot of a Chrome browser tab. Only use when you need to see the visual layout, images, or UI appearance. For reading text content, prefer ChromeRelayRead instead',
ChromeRelayRead:
    'Read and extract text content from a Chrome browser tab as clean markdown. This is the preferred tool when the user wants to read, summarize, or understand page content',
```

### 问题 2: Chrome 扩展权限不足

**文件**: `electron/chrome-extension/manifest.json`

**问题**：Chrome 扩展缺少 `<all_urls>` 权限，导致 `captureVisibleTab` API 在程序化调用时失败，无法通过 WebSocket 远程触发截图。

```json
"host_permissions": [
    "http://127.0.0.1/*",
    "http://localhost/*"
]
```

**修复**：添加 `<all_urls>` 权限，允许扩展在所有网站上执行截图操作。

```json
"host_permissions": ["<all_urls>", "http://127.0.0.1/*", "http://localhost/*"]
```

### 问题 3: 开发环境扩展路径解析错误

**文件**: `electron/tools/chromeRelayManager.ts`

**问题**：在开发模式下，`__dirname` 指向编译输出目录 `out/main/`，而非源码目录，导致扩展路径解析失败。

```typescript
// 问题代码
private getBundledExtensionPath(): string {
    if (app.isPackaged) {
        return path.join(process.resourcesPath, 'chrome-extension');
    }
    return path.join(__dirname, '..', 'chrome-extension');
}
```

**修复**：使用 `app.getAppPath()` 并提供多个候选路径，确保能正确找到扩展目录。

```typescript
// 修复代码
private getBundledExtensionPath(): string {
    if (app.isPackaged) {
        return path.join(process.resourcesPath, 'chrome-extension');
    }
    // In dev mode, __dirname is out/main/ (compiled output), but source files
    // are at electron/chrome-extension/ relative to the project root.
    const candidates = [path.join(app.getAppPath(), 'electron', 'chrome-extension'), path.join(app.getAppPath(), '..', 'electron', 'chrome-extension')];
    for (const candidate of candidates) {
        if (existsSync(path.join(candidate, 'manifest.json'))) {
            return candidate;
        }
    }
    return candidates[0];
}
```

### 问题 4: 用户手动安装路径不友好

**文件**: `electron/tools/chromeRelayManager.ts`

**问题**：扩展被复制到隐藏目录 `~/.alma/chrome-extension`，用户难以发现和手动安装扩展。

```typescript
// 问题代码
private getStablePath(): string {
    return path.join(os.homedir(), '.alma', 'chrome-extension');
}
```

**修复**：将路径调整为更易发现的 `~/alma/chrome-extension`，移除隐藏目录标记。

```typescript
// 修复代码
private getStablePath(): string {
    return path.join(os.homedir(), 'alma', 'chrome-extension');
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `3241d3b7` | 返回用户友好的扩展路径，自动复制到稳定位置 |
| `f96faffd` | 将扩展路径移至 `~/alma/chrome-extension` 提高可发现性 |
| `daeea5c5` | 添加 `<all_urls>` 权限并修复开发模式路径解析 |
| `3e4901e8` | 优化工具描述引导 AI 优先选择文本读取工具 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能完全失效** | 严重 | 截图功能因权限不足无法使用 |
| **开发体验受阻** | 高 | 开发环境下扩展无法正确加载 |
| **效率严重降低** | 中 | AI 使用低效的截图方式读取文本内容 |
| **安装复杂度高** | 中 | 用户难以找到并手动安装扩展 |
| **功能不可用** | 高 | 整体 Chrome Relay 工具链受影响 |

## 经验教训

### 1. AI 工具描述需要明确指导使用场景

工具描述不仅要说明功能，更要明确指导 AI 在什么情况下选择该工具。模糊的描述会导致 AI 做出低效的工具选择。

**行动项**: 建立工具描述规范，包含明确的使用场景和优先级指导。

### 2. Chrome 扩展权限设计需考虑程序化调用

Chrome 扩展的权限设计必须考虑非用户手势触发的程序化调用场景，特别是通过 WebSocket 等方式的远程调用。

**行动项**: 审查所有 Chrome 扩展 API 调用，确保具备必要的权限。

### 3. 路径解析需考虑开发和生产环境差异

Electron 应用在开发模式和打包模式下的目录结构存在差异，路径解析逻辑必须兼容两种环境。

**行动项**: 建立统一的路径解析工具函数，处理开发/生产环境差异。

### 4. 用户手动操作的可发现性设计

当功能需要用户手动操作时，相关资源的位置必须易于发现和访问，避免使用隐藏目录。

**行动项**: 制定用户资源放置规范，优先使用可见目录。

## 预防措施

### 短期

- [ ] 添加 Chrome Relay 工具的端到端测试，覆盖所有工具选择场景
- [ ] 建立扩展权限自动检查机制，验证关键 API 的可用性
- [ ] 添加开发环境路径解析的单元测试

### 长期

- [ ] 重构工具描述系统，支持结构化的使用场景定义
- [ ] 实现 Chrome 扩展的自动安装和权限检查机制
- [ ] 建立跨平台的资源路径管理框架

## 相关文档

- `electron/tool-analysis.ts` - AI 工具选择和描述管理
- `electron/tools/chromeRelay.ts` - Chrome Relay 核心工具实现
- `electron/chrome-extension/manifest.json` - Chrome 扩展配置和权限
- `electron/tools/chromeRelayManager.ts` - 扩展路径管理和安装逻辑