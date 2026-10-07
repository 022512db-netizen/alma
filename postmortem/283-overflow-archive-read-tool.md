# Postmortem: 溢出归档指针上下文中的读取工具

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-283 |
| **严重级别** | P2 - 中 (功能缺陷，未造成数据丢失或安全泄露) |
| **影响范围** | 远程 SSH 工作区中需要读取溢出归档的用户；模型上下文中出现归档指针但当前回合未激活 Read 的会话；iOS 端查看 WebFetch 等对象输出的用户 |
| **发生时间** | 2026-10-06 22:54 ~ 2026-10-06 23:21 |
| **持续时间** | 约 27 分钟（两个修复提交间隔；根因缺陷存在时间更长） |
| **修复 Commits** | 2 个 |

## 事故描述

本事故包含三个相互关联但表现不同的缺陷，核心围绕“溢出归档指针上下文中的读取工具”：

1. **远程工作区中 Read 无法打开本地溢出归档**  
   Alma 的 compaction marker 会在工具输出过大时，将完整内容写入本机 `~/.config/alma/tool-overflow` 目录，并告诉模型用 Read 工具打开该归档。但当线程工作区位于远程 SSH 主机时，Read 仍按普通工作区文件路径处理，将归档路径发送给远程主机。远程主机上不存在该路径，因此 Read 返回 `File does not exist.`。

2. **模型尝试调用未激活的 Read 工具**  
   compaction marker 指示模型用 Read 打开归档，但如果当前回合的初始激活工具集未包含 Read，模型调用 Read 时会得到 `AI_NoSuchToolError`。系统没有根据上下文中出现的归档指针动态激活 Read。

3. **iOS 工具详情面板显示空白或无法渲染超长文本**  
   WebFetch 返回的对象输出包含 `markdown` 文档字段。iOS 工具面板原先通过 pretty JSON 将其渲染为单行转义字符串，宽度可能达到数万字符，超出 Core Animation 的绘制能力，导致 Output 框显示空白。长输出使用单个 `Text` 渲染，也存在相同绘制失败风险。

以上问题由 Discord 用户 Margma 报告，并触发两个修复提交。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-10-06 22:54 | fix(tools): a fetched page shows in the iOS tool sheet, and Read opens an overflow archive in a remote workspace (Discord: Margma); iOS 1.60 | `bc22dd5a` |
| 2026-10-06 23:21 | fix(tools): Read is callable whenever an overflow archive pointer is in context (Discord: Margma) | `f9d6000e` |

## 根因分析

### 问题 1: Read 将本地溢出归档路径错误路由到远程工作区文件系统

**文件**: `electron/tools/read.ts`、`electron/tools/overflowStore.ts`

**问题**：溢出归档始终存储在运行 Alma 的本机 `~/.config/alma/tool-overflow` 目录下，但 Read 工具没有区分“本地归档”和“工作区文件”。所有路径都通过 `resolveWorkspacePath` 解析，并通过 `wfsReadFile` 读取。当工作区位于远程 SSH 主机时，本地路径被发送到远程主机，远程主机自然找不到该文件。

```typescript
// 问题代码
const resolved = resolveWorkspacePath(file_path);
await assertFileExists(resolved);

// ...
const buffer = await wfsReadFile(resolved);
```

**修复**：新增 `localOverflowArchivePath()`，显式判断目标路径是否位于本地溢出归档目录。若属于本地归档，则直接使用本地 `fs.stat` 和 `fs.readFile`，不再走工作区文件系统。

```typescript
// 修复代码 — electron/tools/overflowStore.ts
export function localOverflowArchivePath(targetPath: string): string | null {
    const expanded = targetPath.startsWith('~/') ? path.join(os.homedir(), targetPath.slice(2)) : targetPath;
    if (!path.isAbsolute(expanded)) return null;
    const resolved = path.resolve(expanded);
    return path.dirname(resolved) === OVERFLOW_DIR ? resolved : null;
}
```

```typescript
// 修复代码 — electron/tools/read.ts
// An overflow archive is always on this machine, whatever the workspace host.
const archive = localOverflowArchivePath(file_path);
const resolved = archive ?? resolveWorkspacePath(file_path);
if (!archive) {
    await assertFileExists(resolved);
} else if (
    !(await fs.stat(archive).then(
        s => s.isFile(),
        () => false
    ))
) {
    throw new Error('File does not exist.');
}

// ...
const buffer = archive ? await fs.readFile(archive) : await wfsReadFile(resolved);
```

### 问题 2: 模型上下文中存在归档指针时，Read 未被动态激活

**文件**: `electron/server.ts`、`electron/tools/activeToolSet.ts`

**问题**：Alma 的 compaction marker 会明确告诉模型使用 Read 打开归档，但工具选择阶段可能没有将 Read 纳入初始激活工具集。系统没有检测模型消息中的溢出归档指针，也没有相应的动态激活逻辑。模型按指令发起 Read 调用时，因该工具不可用而失败。

```typescript
// 问题代码 — electron/server.ts
import { spillOverflow } from './tools/overflowStore';
// ...
if (stepNumber > 0 && initialActiveTools && selectedTools) {
    const lastStep = steps[steps.length - 1];
    if (lastStep?.toolCalls) {
        for (const toolCall of lastStep.toolCalls) {
            // 仅处理 ToolSearch 发现的新工具
        }
    }
}
```

**修复**：在 `activeToolSet.ts` 中新增 `mentionsOverflowArchive()`，专门扫描模型消息中的工具输出，检测是否出现溢出归档路径。在 `server.ts` 中，当初始激活集未包含 Read，但工具候选中有 Read，且上下文提到归档目录时，将 Read 加入动态激活工具集。

```typescript
// 修复代码 — electron/tools/activeToolSet.ts
export function mentionsOverflowArchive(
    messages: readonly { role: string; content: unknown }[],
    overflowDir: string
): boolean {
    // Tool outputs are often JSON, where a Windows path appears with escaped backslashes.
    const escapedDir = JSON.stringify(overflowDir).slice(1, -1);
    for (const message of messages) {
        if (message.role !== 'tool' || !Array.isArray(message.content)) continue;
        for (const part of message.content as { output?: unknown }[]) {
            const output = part?.output;
            if (output === undefined) continue;
            const text = typeof output === 'string' ? output : JSON.stringify(output);
            if (text.includes(overflowDir) || text.includes(escapedDir)) return true;
        }
    }
    return false;
}
```

```typescript
// 修复代码 — electron/server.ts
if (
    initialActiveTools &&
    selectedTools?.Read &&
    !initialActiveTools.includes('Read') &&
    !dynamicallyActivatedTools.has('Read') &&
    mentionsOverflowArchive(messages, OVERFLOW_DIR)
) {
    dynamicallyActivatedTools.add('Read');
}
```

### 问题 3: iOS 工具详情面板无法渲染对象输出和超长单行文本

**文件**: `ios-native/Alma/Chat/MessageRow.swift`

**问题**：iOS 工具详情面板原先只处理字符串输出或直接使用 pretty JSON。对于 WebFetch 返回的 `{ "markdown": "..." }` 对象，pretty JSON 会将其转成一行数万字符宽的转义字符串，超出 Core Animation 的绘制能力，Output 框显示空白。代码区也使用单个 `Text` 渲染长文本，存在同样问题。

```swift
// 问题代码
private var outputText: String {
    if let s = part.output.string { return s }
    if part.output.isNull { return "" }
    return part.output.prettyText
}

// ...
ScrollView(.horizontal, showsIndicators: false) {
    Text(text.count > 40_000 ? String(text.prefix(40_000)) + "\n…" : text)
        .font(.code)
        .foregroundStyle(tint ?? .primary)
        .textSelection(.enabled)
        .padding(12)
}
```

**修复**：优先识别对象输出中的常见文档字段（`markdown`、`content`、`text`、`output`、`result`）；代码区改为按行拆分并使用 `LazyVStack` 渲染，每行超过 160 字符时继续折行，避免单个巨型 `Text` 触发绘制失败。

```swift
// 修复代码
private var outputText: String {
    if let s = part.output.string { return s }
    if part.output.isNull { return "" }
    // A tool that returns a document (WebFetch's `markdown`) reads as that
    // document. Pretty JSON put it on one escaped line tens of thousands of
    // characters wide, which drew nothing.
    if let o = part.output.object {
        for key in ["markdown", "content", "text", "output", "result"] {
            if let v = o[key]?.string, !v.isEmpty { return v }
        }
    }
    return part.output.prettyText
}

// ...
ScrollView(.horizontal, showsIndicators: false) {
    LazyVStack(alignment: .leading, spacing: 0) {
        ForEach(Self.codeRows(text)) { row in
            Text(row.text).fixedSize(horizontal: true, vertical: false)
        }
    }
    .font(.code)
    .foregroundStyle(tint ?? .primary)
    .textSelection(.enabled)
    .padding(12)
}
```

## 复现步骤

### 场景 A：远程工作区读取溢出归档失败

1. 启动 Alma，并将当前线程工作区配置为远程 SSH 主机。
2. 运行一个会产生大量输出的工具（例如 WebFetch 或 Bash），使其触发 compaction，生成指向本地 `~/.config/alma/tool-overflow` 的归档指针。
3. 要求模型使用 Read 打开该归档路径。
4. 观察结果：Read 返回 `File does not exist.`

### 场景 B：模型调用未激活的 Read

1. 构造一个线程，其上下文中包含 compaction marker，并明确指示模型用 Read 打开归档。
2. 当前回合的初始激活工具集不包含 Read。
3. 模型尝试调用 Read。
4. 观察结果：出现 `AI_NoSuchToolError`，提示工具不可用。

### 场景 C：iOS 工具详情面板空白

1. 在 iOS 端运行 WebFetch 工具，产生对象输出，例如 `{ "markdown": "..." }`。
2. 打开工具详情面板查看 Output。
3. 观察结果：Output 区域空白，或超长文本无法正常显示。

## 引起事故的 Commits

由于本次事故由既有实现中的路径路由假设、工具激活逻辑缺失和 iOS 渲染方式缺陷共同导致，本次数据中未提供具体的引入提交。相关根因对应如下：

| 相关实现 | 根因 |
|------|------|
| 溢出归档设计假设（`overflowStore.ts` 原实现） | 归档写入本机，但上层 Read 仍按工作区路径解析 |
| 工具动态激活逻辑（`server.ts` / `activeToolSet.ts` 原实现） | 未检测上下文中的归档指针并激活 Read |
| iOS `MessageRow.swift` 原实现 | pretty JSON 单行超宽文本超出 Core Animation 绘制能力 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `bc22dd5a` | fix(tools): a fetched page shows in the iOS tool sheet, and Read opens an overflow archive in a remote workspace (Discord: Margma); iOS 1.60 |
| `f9d6000e` | fix(tools): Read is callable whenever an overflow archive pointer is in context (Discord: Margma) |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **远程工作区读取失败** | 高 | 远程 SSH 工作区用户无法读取本机溢出归档，Read 返回 `File does not exist.` |
| **工具调用失败** | 高 | 模型按 compaction marker 调用 Read 时收到 `AI_NoSuchToolError`，对话流程被打断 |
| **上下文丢失** | 中 | 无法读取归档导致模型无法访问被 compacted 的完整输出 |
| **iOS 显示异常** | 中 | WebFetch 等对象输出在工具详情面板中显示空白 |
| **渲染性能** | 低 | 超长单行文本可能导致 iOS 绘制失败或界面卡顿 |

## 经验教训

### 1. 工具路径解析必须区分“本机存储”与“工作区存储”

溢出归档明确属于本机存储，但 Read 长期将其当作普通工作区文件处理。读写工具在设计时必须显式区分路径归属，尤其是工作区可能位于远程主机时。

**行动项**: 审查所有读写工具，识别只存在于本机或只存在于工作区宿主上的路径类型，建立统一的路径分类与解析策略。

### 2. 工具可调用性必须跟随上下文中的指令引用

当系统自身生成的 marker 指示模型调用某个工具时，该工具必须在该回合可调用。不能假设工具选择阶段总会主动包含它。上下文驱动的动态工具激活是必要的兜底机制。

**行动项**: 建立通用的“上下文触发工具激活”机制，对 compaction marker、权限请求、子代理结果等系统生成指令进行检测，自动激活所需工具。

### 3. UI 渲染长文本应使用分行/虚拟化策略，而非单个巨型视图

iOS 的 `Text` 在遇到超宽单行内容时会触发 Core Animation 绘制失败。代码框、工具输出等场景应始终按行拆分，并对超长行设置折行上限。

**行动项**: 提取可复用的代码框/长文本渲染组件，统一处理行拆分、长度截断和折行逻辑，并补充超长文本渲染测试。

## 预防措施

### 短期

- [ ] 为 Read 在远程工作区中读取本地溢出归档添加集成测试（已随 `bc22dd5a` 添加 `readOverflowArchive.test.ts`，需纳入 CI）。
- [ ] 为 `mentionsOverflowArchive` 覆盖 Unix、Windows 路径及用户文本忽略场景添加单元测试（已随 `f9d6000e` 添加）。
- [ ] 审查 iOS `ToolDetailSheet` 中其他可能使用 pretty JSON 单行输出的路径。
- [ ] 添加日志或遥测，记录远程工作区中 Read 尝试读取非工作区路径的情况。

### 长期

- [ ] 重构路径解析模块，引入 `LocalOnlyPath`、`WorkspacePath` 等显式类型，避免本地路径被错误发送到远程宿主。
- [ ] 实现统一的上下文 marker 检测与动态工具激活框架，扩展到所有系统生成指令。
- [ ] 在 iOS 端抽象可复用的 `CodeTextView`，统一处理长文本分行、截断与折行。
- [ ] 增加覆盖“compaction -> 归档 -> Read”全链路的 E2E 测试，包括本地和远程工作区场景。

## 相关文档

- `electron/tools/overflowStore.ts` - 溢出归档存储；新增 `localOverflowArchivePath`，导出 `OVERFLOW_DIR`
- `electron/tools/read.ts` - Read 工具执行逻辑；新增本地归档路径优先处理
- `electron/tools/readOverflowArchive.test.ts` - 远程工作区读取本地归档的回归测试
- `electron/server.ts` - 服务端步骤处理；新增溢出归档上下文触发的 Read 动态激活
- `electron/tools/activeToolSet.ts` - 工具集逻辑；新增 `mentionsOverflowArchive`
- `electron/tools/activeToolSet.test.ts` - `mentionsOverflowArchive` 单元测试
- `ios-native/Alma/Chat/MessageRow.swift` - iOS 工具详情面板输出渲染修复
- `ios-native/project.yml` - iOS 版本号提升至 1.60