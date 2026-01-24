# PM-043: Streaming Write Tool 创建部分文件名

## 概述

| 属性 | 值 |
|------|-----|
| 严重级别 | P2 中 |
| 影响范围 | 使用 Write 工具创建文件时 |
| 发现时间 | 2026-01-24 |
| 修复时间 | 2026-01-24 |
| 涉及文件 | `electron/server.ts` |

## 问题描述

当用户使用 Write 工具创建文件时（例如创建 `.claude/skills/test-skill/SKILL.md`），系统会在目标目录下创建大量 0KB 的部分文件名文件：

```
.claude/skills/
├── i           (0KB)
├── in          (0KB)
├── int         (0KB)
├── inter       (0KB)
├── intervi     (0KB)
├── intervie    (0KB)
├── interview-  (0KB)
├── interview-c (0KB)
├── interview-coach/  (正常目录)
├── r           (0KB)
├── re          (0KB)
├── resume      (0KB)
├── resume-o    (0KB)
├── resume-optimizer/ (正常目录)
...
```

## 根因分析

### 问题代码位置

`electron/server.ts` 第 9903-9934 行

### 原始代码

```typescript
const writeInput = (part as { input?: { file_path?: string; content?: string } }).input;
if (
    !isAcpProvider &&
    part.type === 'tool-Write' &&
    workspacePath &&
    writeInput?.file_path &&
    writeInput.content // content has actual value = file_path is complete
) {
    const filePath = writeInput.file_path;
    if (!touchedFilesThisGeneration.has(filePath)) {
        touchedFilesThisGeneration.add(filePath);
        // ...
        touchFile(workspacePath, relativePath).catch(err => {
            console.error('[Streaming] Failed to touch file:', err);
        });
    }
}
```

### 问题原因

1. **流式 JSON 解析的不稳定性**：`bestEffortJsonParse` 在解析流式 JSON 时会返回部分对象
2. **错误的假设**：代码假设当 `content` 字段有值时，`file_path` 一定已完整
3. **实际情况**：JSON 在流式传输过程中，`file_path` 可能只有部分值（如 `".claude/s"`），而 `content` 字段已经开始有值

### 触发流程

```
JSON 流式传输: {"file_path": ".claude/skills/interview-coach/SKILL.md", "content": "# ..."}
                          ↓
第 1 次解析: {file_path: ".claude/s", content: ""}  → 未触发（content 为空）
第 2 次解析: {file_path: ".claude/sk", content: "#"} → 触发！创建 ".claude/sk" 文件
第 3 次解析: {file_path: ".claude/ski", content: "# "} → 触发！创建 ".claude/ski" 文件
...以此类推
```

## 修复方案

### 方案选择

采用**稳定性验证**方案：只有当 `file_path` 在多次连续流式更新中保持相同值时，才创建文件。

### 修复代码

```typescript
// Track file_path stability across streaming updates to avoid creating files with partial paths
// Key: toolCallId or part index, Value: { path: last seen file_path, stableCount: number of consecutive same values }
const writeToolPathTracker = new Map<string, { path: string; stableCount: number }>();
const REQUIRED_STABLE_COUNT = 2; // file_path must be stable for this many consecutive updates

// ... in the streaming loop ...

const writeInput = (part as { input?: { file_path?: string; content?: string } }).input;
if (
    !isAcpProvider &&
    part.type === 'tool-Write' &&
    workspacePath &&
    writeInput?.file_path &&
    writeInput.content
) {
    const filePath = writeInput.file_path;
    const toolCallId = (part as { toolCallId?: string }).toolCallId;
    const trackerKey = toolCallId ?? `idx-${uiMessage.parts!.indexOf(part)}`;
    const tracker = writeToolPathTracker.get(trackerKey);

    if (!tracker || tracker.path !== filePath) {
        // Path changed or first time seeing this tool call - reset counter
        writeToolPathTracker.set(trackerKey, { path: filePath, stableCount: 1 });
    } else {
        // Same path as before - increment counter
        tracker.stableCount++;

        // Only touch file if path has been stable for enough updates and not already touched
        if (tracker.stableCount >= REQUIRED_STABLE_COUNT && !touchedFilesThisGeneration.has(filePath)) {
            touchedFilesThisGeneration.add(filePath);
            // ... create file ...
        }
    }
}
```

## 经验教训

### 1. 流式数据的不稳定性

**问题**：流式 JSON 解析返回的对象可能包含不完整的字段值

**教训**：
- 对流式解析的结果永远不要假设字段值已完整
- 需要验证数据稳定性后再执行副作用操作

### 2. 副作用操作需要防抖

**问题**：每次流式更新都触发文件创建操作

**教训**：
- 文件系统操作应该在数据稳定后再执行
- 可以使用稳定性计数器、防抖或延迟执行

### 3. 测试边缘情况

**问题**：只测试了最终状态，没有测试中间状态

**教训**：
- 流式处理需要测试各种中间状态
- 特别是网络延迟较高时的部分数据场景

## 预防措施

1. **流式数据处理规范**：对于所有流式解析的数据，在执行副作用前需要验证数据稳定性
2. **文件操作审查**：审查所有在流式处理中创建/修改文件的代码路径
3. **添加测试**：为流式场景添加模拟部分数据的测试用例

## 相关 Postmortem

- [PM-013](./013-subagent-streaming-persistence.md) - Subagent 流式传输和持久化
- [PM-019](./019-streaming-delta-performance.md) - Streaming Delta 性能问题

---

*创建时间: 2026-01-24*
