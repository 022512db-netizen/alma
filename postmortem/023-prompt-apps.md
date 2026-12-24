# Prompt Apps 功能问题事故报告

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故ID** | 023-prompt-apps |
| **严重程度** | P2 (中等) - 影响用户体验和功能可用性 |
| **影响范围** | Prompt Apps 编辑器、运行器、图像生成重试、占位符替换 |
| **时间范围** | 2025-12-08 17:23 ~ 2025-12-09 01:24 |
| **修复提交数** | 9 |
| **影响组件** | PromptAppEditor, PromptAppRunner, PromptAppRunnerContent, server.ts, threadState.ts |

## 事故描述

Prompt Apps 功能在发布后暴露了一系列功能和体验问题。这些问题涵盖了五个主要方面:

1. **占位符替换逻辑问题**: 服务端和客户端的正则表达式不匹配，导致模板变量无法正确替换，同时不支持全角花括号
2. **图像生成重试机制缺陷**: React 异步状态更新导致自动重试无法触发，重复重试调用，图像检测竞态条件
3. **UI 布局问题**: 图标选择器与名称输入框垂直对齐不正确
4. **用户体验问题**: 生成后页面导航阻塞，用户需要等待后端响应才能看到加载动画
5. **验证逻辑错误**: 图像占位符的必填验证使用了错误的状态源

## 时间线

| 时间 | 事件 | 提交 |
|------|------|------|
| 2025-12-08 17:23 | 发现图像占位符验证使用错误状态 | `c710d03` |
| 2025-12-08 17:36 | 实现占位符自动检测并修复正则表达式 | `8d6a2fb` |
| 2025-12-08 17:39 | 修复服务端占位符替换正则表达式 | `578ee0f` |
| 2025-12-08 18:37 | 修复生成后加载动画延迟显示 | `1dba4e6` |
| 2025-12-08 19:54 | 修复图标选择器垂直对齐问题 | `49f6708` |
| 2025-12-08 23:44 | 修复自动重试逻辑和选项处理 | `3bd8310` |
| 2025-12-08 23:52 | 使用正确的重新生成逻辑处理图像重试 | `a19dbeb` |
| 2025-12-09 00:39 | 改进图像重试逻辑并抑制中止错误 | `fe2fc3a` |
| 2025-12-09 01:24 | 防止重复重试调用并修复图像显示 | `99ff09e` |

## 根因分析

### 1. 服务端占位符替换正则表达式不匹配

**问题**: 模板中的 `{{name}}` 占位符无法被正确替换，用户输入的值不会出现在最终生成的 prompt 中。

**根因**: 服务端使用的正则表达式 `\\{\\{${key}:[^}]+\\}\\}` 期望格式为 `{{name:type}}`，但客户端实际使用的是简单的 `{{name}}` 格式。同时不支持中文输入法常见的全角花括号。

**修复代码** (`578ee0f`):

```typescript
// electron/server.ts - 修复前
const regex = new RegExp(`\\{\\{${key}:[^}]+\\}\\}`, 'g');
if (typeof value === 'boolean') {
    generatedPrompt = generatedPrompt.replace(regex, value ? `[${key}: enabled]` : '');
}

// electron/server.ts - 修复后
// Escape special regex characters in placeholder name
const escapedKey = key.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
// Support both halfwidth {{ }} and fullwidth curly braces
const regex = new RegExp(`(?:\\{\\{|\\uff5b\\uff5b)\\s*${escapedKey}\\s*(?:\\}\\}|\\uff5d\\uff5d)`, 'g');
if (typeof value === 'boolean') {
    generatedPrompt = generatedPrompt.replace(regex, value ? 'Yes' : 'No');
}
```

### 2. 自动重试无法触发 (React 异步状态更新)

**问题**: 当 AI 生成的图像结果中不包含图片时，自动重试机制无法正常触发。

**根因**: 在 `generation_completed` 事件处理中，使用 `setResultMessage` 的回调函数来检查结果并触发重试。但由于 React 的异步状态更新机制，回调执行时 `prev` 值可能不是最新的助手消息。

**修复代码** (`3bd8310`):

```tsx
// PromptAppRunner.tsx - 修复前
} else if (message.type === 'generation_completed') {
    setResultMessage(prev => {
        if (promptApp.expectsImageResult && prev) {
            const fileParts = extractFileParts(prev.message.parts);
            // prev 可能不是最新的消息
            // ...
        }
    });
}

// PromptAppRunner.tsx - 修复后
// 使用 ref 追踪最新的结果消息
const resultMessageRef = useRef<ChatMessage | null>(null);

// 在消息更新时同步更新 ref
if (chatMessage.message.role === 'assistant') {
    resultMessageRef.current = chatMessage;
    setResultMessage(chatMessage);
}

// 在 generation_completed 中使用 ref
} else if (message.type === 'generation_completed') {
    const currentResult = resultMessageRef.current;
    if (promptApp.expectsImageResult && currentResult) {
        const fileParts = extractFileParts(currentResult.message.parts);
        // 使用 ref 确保获取最新消息
    }
}
```

### 3. 重试时创建新消息而非替换版本

**问题**: 图像生成重试时，系统会创建新的助手消息而不是替换现有消息的版本，导致消息列表混乱。

**根因**: 重试逻辑没有传递 `retryOfMessageId` 参数，且上下文计算使用了错误的消息过滤方式。

**修复代码** (`a19dbeb`):

```tsx
// PromptAppRunner.tsx - 修复前
const userMessages = updatedThread.messages
    .filter(msg => msg.message.role === 'user')
    .map(msg => msg.message);

await newChatThreadManager.generateResponse(generatedThreadId, model, userMessages, {
    tools: toolsForApi,
    reasoningEffort: promptApp.reasoningEffort || undefined,
    retryOfMessageId: messageToRetry?.id,  // 可能为 undefined
});

// PromptAppRunner.tsx - 修复后
// Calculate depth and get parent context (same as retryAssistantMessage in ChatMessageCard)
const depth =
    typeof messageToRetry.metadata?.depth === 'number'
        ? messageToRetry.metadata.depth
        : updatedThread.messages.findIndex(m => m.id === messageToRetry.id);
const parentContext = updatedThread.messages.slice(0, Math.max(0, depth)).map(m => m.message);

await newChatThreadManager.generateResponse(generatedThreadId, model, parentContext, {
    tools: toolsForApi,
    reasoningEffort: promptApp.reasoningEffort || undefined,
    retryOfMessageId: messageToRetry.id,  // 确保不为 undefined
});
```

### 4. React 18 双重调用导致重复重试

**问题**: 图像重试会被触发两次，导致多余的 API 调用和消息混乱。

**根因**: React 18 的 StrictMode 会在开发模式下双重调用 setState 回调。将 `setTimeout` 放在 `setState` 回调内部，导致每次状态更新都会调度一次重试。

**修复代码** (`99ff09e`):

```tsx
// PromptAppRunner.tsx - 修复前
setRetryCount(currentRetry => {
    if (currentRetry < MAX_IMAGE_RETRIES) {
        setTimeout(() => {
            triggerRegenerationRef.current?.();
        }, 100);
        return currentRetry + 1;
    }
    return currentRetry;
});

// PromptAppRunner.tsx - 修复后
// 使用 ref 同步追踪重试次数
const retryCountRef = useRef<number>(0);

const newCount = retryCountRef.current + 1;
retryCountRef.current = newCount;
setRetryCount(newCount);

if (newCount <= MAX_IMAGE_RETRIES) {
    // setTimeout 移出 setState 回调
    setTimeout(() => {
        triggerRegenerationRef.current?.();
    }, 100);
} else {
    setIsGenerating(false);
    setGenerationError(t('promptApps.runner.maxRetriesReached'));
}
```

### 5. 生成后加载动画延迟显示

**问题**: 用户点击生成按钮后，需要等待后端创建线程和消息才能看到加载动画，体验不流畅。

**根因**: 页面导航被阻塞，直到所有后端操作完成才跳转到聊天页面。

**修复代码** (`1dba4e6`):

```tsx
// 创建共享的线程状态管理
// src/lib/threadState.ts
export function setThreadLoadingState(threadId: string, isLoading: boolean): void {
    const current = threadStates.get(threadId);
    if (current) {
        threadStates.set(threadId, { ...current, isLoading });
    } else {
        threadStates.set(threadId, {
            input: '',
            isLoading,
            attachedFiles: [],
            selectedTools: [],
            reasoningEffort: 'medium',
        });
    }
}

// PromptAppRunner.tsx - 在导航前设置加载状态
// Set loading state BEFORE navigating so the chat page shows loading immediately
setThreadLoadingState(threadId, true);

// Close the dialog and navigate to the thread
onOpenChange(false);
if (navigate) {
    navigate(`/chat/${threadId}`);
}

// Trigger AI generation asynchronously (don't block navigation)
(async () => {
    try {
        const updatedThread = await newChatThreadManager.getThread(threadId);
        // ... 异步执行 AI 生成
    } catch (err) {
        console.error('Failed to generate AI response:', err);
    }
})();
```

### 6. 图像占位符验证使用错误状态

**问题**: 当图像占位符设为必填时，即使用户已选择图片，验证仍显示无效。

**根因**: 验证逻辑使用 `inputValues[placeholder.name]` 检查图像值，但图像实际存储在独立的 `imageFiles` 状态中。

**修复代码** (`c710d03`):

```tsx
// PromptAppRunner.tsx
const isValid = useMemo(() => {
    for (const placeholder of promptApp.placeholders) {
        if (placeholder.required) {
            if (placeholder.type === 'image') {
                // For image type, check imageFiles
                if (imageFiles.length === 0) {
                    return false;
                }
            } else {
                const value = inputValues[placeholder.name];
                if (value === undefined || value === null || value === '') {
                    return false;
                }
            }
        }
    }
    return true;
}, [promptApp.placeholders, inputValues, imageFiles]);
```

### 7. 选项文本域 Windows 换行符处理

**问题**: 在 Windows 系统上，选项列表粘贴后可能出现空选项或格式错误。

**根因**: 文本拆分使用 `split('\n')` 只处理 Unix 换行符，未处理 Windows 的 CRLF (`\r\n`)。

**修复代码** (`3bd8310`):

```tsx
// PromptAppEditor.tsx
<Textarea
    value={(placeholder.options || []).join('\n')}
    onChange={e => onUpdate({ options: e.target.value.split(/\r?\n/) })}
    onBlur={e =>
        onUpdate({
            options: e.target.value
                .split(/\r?\n/)
                .map(s => s.trim())
                .filter(Boolean),
        })
    }
    onKeyDown={e => e.stopPropagation()}
    placeholder="Option 1&#10;Option 2&#10;Option 3"
    className="min-h-[80px] text-sm"
/>
```

## 用户影响

1. **所有用户**: 模板占位符无法正确替换，生成的 prompt 包含原始 `{{name}}` 标记
2. **使用中文输入法的用户**: 全角花括号无法被识别为占位符
3. **期望图像生成的用户**: 自动重试机制失效，需要手动重试多次
4. **所有用户**: 重试时消息列表显示重复的助手消息
5. **所有用户**: 点击生成后界面无响应感，体验差
6. **需要上传图片的用户**: 即使已选择图片，提交按钮仍然禁用
7. **Windows 用户**: 粘贴选项列表后可能包含空选项
8. **所有用户**: 点击停止按钮时显示错误提示

## 经验教训

### 做得好的方面

1. **快速迭代修复**: 在约8小时内完成了所有问题的修复
2. **系统性问题处理**: 使用 ref 模式统一解决 React 异步状态问题
3. **重用现有逻辑**: 采用 ChatMessageCard 中已验证的 depth 计算方式
4. **用户体验优先**: 将加载状态提前显示，提升感知性能
5. **跨平台考虑**: 处理了 Windows 特有的 CRLF 换行问题

### 需要改进的方面

1. **正则表达式测试不足**: 客户端和服务端的正则表达式未进行一致性测试
2. **状态管理复杂**: React state 与 ref 的混用增加了代码复杂度
3. **React 18 特性理解不足**: 未预见到 StrictMode 双重调用的影响
4. **验证逻辑分散**: 不同类型占位符的验证逻辑分散在不同地方
5. **缺乏集成测试**: 图像生成重试流程缺乏端到端测试

## 预防措施

### 短期措施

1. [ ] 为占位符替换逻辑添加单元测试，覆盖半角/全角花括号场景
2. [ ] 添加 React 18 StrictMode 兼容性检查清单
3. [ ] 统一验证逻辑，将不同占位符类型的验证集中管理
4. [ ] 为自动重试机制添加集成测试

### 长期措施

1. [ ] 建立客户端/服务端共享的占位符解析库
2. [ ] 制定 React 状态管理最佳实践，明确何时使用 state 与 ref
3. [ ] 引入 E2E 测试覆盖 Prompt Apps 的完整流程
4. [ ] 添加图像生成场景的模拟测试
5. [ ] 建立跨平台输入处理规范（换行符、特殊字符等）

---

*报告生成时间: 2025-12-09*
*报告作者: 自动生成*
