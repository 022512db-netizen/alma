# Postmortem: 图片上下文成本处理

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-212 |
| **严重级别** | P1 - 严重 (性能与上下文资源处理) |
| **影响范围** | 所有在桌面端使用 Read 读取图片或大二进制文件，并启用自动上下文压缩的线程 |
| **发生时间** | 2026-08-30 02:35 ~ 2026-08-30 02:39 |
| **持续时间** | 约 4 分钟（修复提交间隙；问题持续存在直至修复） |
| **修复 Commits** | 2 个 |

## 事故描述

用户报告称，某个线程在**每一条消息发送**时都显示 "Compacting context…" 动画，但实际上从未看到任何压缩完成的效果。经过对真实线上数据的诊断，发现该线程的真实 API 使用量为 **288k tokens（占 1M 上下文的 28.9%）**，远低于 80% 的自动压缩触发阈值，但系统对该对话的 token 估算值却高达 **3.93M tokens（393%）**。原因在于工具 Read 读取图片后，其返回结果中的 base64 图片数据（最大单个字段约 500 万字符）被 token 估算器当作普通文本以 `字符数/4` 的方式计价，产生了约 125 万 token 的幻影成本，而实际 API 供应商对一张图片仅计费约 1-2k tokens。自动压缩的触发逻辑取 `max(真实用量, 估算用量)`，因此每次发送都跨越阈值，触发压缩；但压缩无法减少这些幻影的 base64 数据，压缩结果被静默丢弃，导致用户每次看到 "Compacting context…" 闪现却没有任何实际效果。

此外，Read 工具的描述中明确写道“读取图片是一种快速向用户展示图片的方式”，这进一步引导 Agent 选择高上下文成本的操作路径，而实际上使用 send-file 技能可以在零上下文成本下向用户展示图片。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-30 02:35 | 修复 token 估算器对 base64 图片的错误计价；添加防抖断路器 | `9e8478ad` |
| 2026-08-30 02:39 | 修复 Read 工具描述，避免引导高成本图片展示方式 | `798b2d8b` |

## 根因分析

### 问题 1: Token 估算器将 base64 图片数据当作普通文本计价

**文件**: `electron/token-counter.ts`、`electron/context-compactor.ts`

**问题**：在计算消息 token 估算值时，对于 tool-result 类型的消息部分，代码使用 `JSON.stringify(result)` 将整个结果对象序列化为字符串。当结果中包含 base64 编码的图片（如 `image_base64` 字段）时，这些二进制数据也会被完整包含在字符串中。然后 token 估算函数 `estimateTokensFromText` 以 `字符数/4` 的方式估算 token 数，对于一个 500 万字符的 base64 图片，估算结果为约 125 万 token，而 API 供应商对图片的实际计费仅为 1-2k tokens。这导致估算值严重虚高。

**问题代码**（来自 `electron/token-counter.ts` 的 `extractTextFromPart` 函数）：
```typescript
const resultText = result === undefined || result === null ? '' : typeof result === 'string' ? result : JSON.stringify(result);
```
上述代码中，`JSON.stringify(result)` 对包含 base64 的对象未做任何处理，直接生成了巨量文本。

同理，在 `electron/context-compactor.ts` 的 `estimateModelMessageTokens` 函数中，tool-result 的估算也直接序列化了完整 payload：
```typescript
total += estimateTokensFromText(stringifyToolPayload(partAny.output ?? partAny.result)) + 8;
```

**修复**：引入 `stringifyWithBinaryPlaceholders` 函数，在 JSON 序列化过程中检测到 base64 二进制字段（key 在 `BINARY_VALUE_KEYS` 集合中，且值长度 > 4000 字符，并匹配 base64 字符集）时，将其替换为一个固定成本的占位符 `IMAGE_TOKEN_PLACEHOLDER`（约 1600 个英文字符，代表一张图片的 token 成本）。在 `extractTextFromPart` 和 `estimateModelMessageTokens` 中均使用该函数，确保二进制数据不会被误计价。

**修复代码**（来自 `electron/token-counter.ts` 新增部分）：
```typescript
// 二进制字段 key 集合，与 toolResultCleaner 的 BINARY_STRING_KEYS 保持一致
const BINARY_VALUE_KEYS = new Set(['image_base64', 'audio_base64', 'file_base64', 'blob', 'binary', 'data']);
// 供应商对图片的实际计费数量级约 1-2k tokens，而非 base64 长度/4
const IMAGE_TOKEN_PLACEHOLDER = 'I'.repeat(1_600 * CHARS_PER_TOKEN_ENGLISH);

/**
 * JSON.stringify 时用固定成本占位符替换二进制值，使 token 估算与供应商实际计费一致
 */
export function stringifyWithBinaryPlaceholders(value: unknown): string {
    return JSON.stringify(value, (key, v) => {
        if (typeof v === 'string' && v.length > 4_000 && BINARY_VALUE_KEYS.has(key) && /^[A-Za-z0-9+/=\-_]+$/.test(v.slice(0, 256))) {
            return IMAGE_TOKEN_PLACEHOLDER;
        }
        return v;
    });
}
```

修改后的 `extractTextFromPart` 片段：
```typescript
const resultText = result === undefined || result === null ? '' : typeof result === 'string' ? result : stringifyWithBinaryPlaceholders(result);
```

`electron/context-compactor.ts` 中对应修改：
```typescript
const payload = partAny.output ?? partAny.result;
const text = typeof payload === 'string' ? payload : stringifyWithBinaryPlaceholders(payload ?? '');
total += estimateTokensFromText(text) + 8;
```

同时添加了回归测试 `electron/token-counter.test.ts`，验证 base64 图片按图片成本计价、普通文本不受影响、非 base64 的 `data` 字段不被误替换。

### 问题 2: 自动压缩触发机制缺乏防抖，导致无效重复压缩

**文件**: `electron/server.ts`

**问题**：自动压缩的触发逻辑仅基于 `usagePercent >= threshold`，而 `usagePercent` 取真实用量与估算用量的最大值。由于问题 1 导致估算值长期虚高，线程每次发送消息都会满足触发条件，从而执行压缩。但压缩无法减少 base64 幻影数据，压缩结果被静默丢弃（因为压缩后估算依然超标），用户看到的是每次发送都闪现 "Compacting context…" 却无任何实际效果。此外，系统没有检测“稳态上下文本身就超过窗口阈值”的机制，导致即使压缩也无法降到阈值以下的线程反复触发压缩，浪费 LLM 调用并影响体验。

**问题代码**（截取自自动压缩判定处）：
```typescript
// Trigger compaction if usage exceeds threshold
shouldDoCompact = usagePercent >= threshold;
```

**修复**：引入“防抖断路器”（Anti-thrash breaker）状态机。在 `APIServer` 类中添加 `compactionThrashState` Map，跟踪每个线程的压缩后验证状态。当一次自动压缩完成后，下一个发送周期会检查**真实用量**是否仍然超过阈值；如果仍超过，说明该线程的稳态上下文（系统提示 + 工具 + 保留轮次 + 汇总）本身就大于阈值，无法通过压缩解决，于是将该线程标记为 `suspended`，暂停基于用量的自动压缩，直到用量明确降至阈值以下（`threshold - 10`）才恢复。这样可以避免每次发送都烧一次 summarizing 调用并闪烁 UI。

**修复代码**（来自 `electron/server.ts` 新增的属性）：
```typescript
// Anti-thrash breaker for auto-compaction (Hermes pattern)
private compactionThrashState = new Map<string, { phase: 'verify' | 'suspended' }>();
```

**修复代码**（自动压缩触发逻辑新增的防抖处理）：
```typescript
// Anti-thrash: 本次用量是上一次压缩后运行的真实大小
const thrash = this.compactionThrashState.get(threadId);
if (thrash?.phase === 'verify') {
    if ((count / contextWindow) * 100 >= threshold) {
        this.compactionThrashState.set(threadId, { phase: 'suspended' });
        shouldDoCompact = false;
        console.warn(
            `[AutoCompact] Post-compaction usage is still ${((count / contextWindow) * 100).toFixed(1)}% >= ${threshold}% — ` +
                `steady-state context exceeds the threshold for this window; suspending usage-triggered auto-compaction for thread ${threadId}`
        );
    } else {
        this.compactionThrashState.delete(threadId);
    }
} else if (thrash?.phase === 'suspended') {
    // 仅在用量明确低于阈值 10 个百分点时恢复（例如用户删除了轮次、窗口变大等结构性变化）
    if (usagePercent < threshold - 10) {
        this.compactionThrashState.delete(threadId);
    } else {
        shouldDoCompact = false;
    }
}
```

### 问题 3: Read 工具描述错误引导 Agent 使用高成本上下文路径

**文件**: `electron/tools/read.ts`、`electron/skills/bundled/send-file/SKILL.md`

**问题**：Read 工具的描述中写道：“In the desktop GUI, an image you Read is also rendered inline in the chat, so the user sees it too — reading an image file is a quick way to show one to the user while discussing it.” 这明确鼓励 Agent 使用 Read 来向用户展示图片。然而每次 Read 图片都会将图片内容加入上下文，并在后续每一轮对话中持续占用约 1-2k tokens。相反，send-file 技能可以在零上下文成本下将图片显示在聊天线程中。该描述误导 Agent 选择了高成本路径，加剧了上下文膨胀和 token 浪费。

**问题代码**（`electron/tools/read.ts` 的描述片段）：
```typescript
description: `... In the desktop GUI, an image you Read is also rendered inline in the chat, so the user sees it too — reading an image file is a quick way to show one to the user while discussing it. ...`
```

**修复**：重写 Read 工具描述，明确使用边界：
- Read 图片**仅当 Agent 自己需要查看图片内容**（检查、验证、讨论图片内容）时使用，且图片会进入上下文，每轮持续占用约 1-2k tokens。
- 如果仅仅是想让**用户看到**图片（展示结果、截图、生成的图片），则**不要**使用 Read，而应使用 send-file 技能（`alma send photo <path>`），该方式零上下文成本。
同时 update send-file 技能描述，明确其为零上下文成本的展示路径，与 Read 的高成本形成对比。

**修复代码**（`electron/tools/read.ts` 的新描述）：
```typescript
description: `Read a file. Text files: output is truncated to ${MAX_LINES} lines or ${MAX_BYTES / 1024}KB (whichever is hit first). Use offset/limit for large files. Image files (jpg/png/gif/webp/bmp/tiff/heic): returned as visual content for multimodal models — resized to fit ${MAX_IMAGE_LONGEST_SIDE}px on the longest side. Read an image ONLY when YOU need to see its content (inspect, verify, discuss what's in it): the image enters your context (~1-2k tokens each) and stays there for every following turn. If you merely want the USER to see an image — showing a result, a screenshot, generated art — do NOT Read it; use the send-file skill (\`alma send photo <path>\`), which displays it in the thread at zero context cost. (A Read image does render inline in the desktop GUI as a side effect, but that is never a reason to Read one. Delivery to channel chats like Telegram/Discord also goes through send-file.)`
```

同时 `electron/skills/bundled/send-file/SKILL.md` 的 description 尾部新增句子：
```markdown
This is also the ZERO-CONTEXT-COST way to show the user an image: sending displays it in the thread WITHOUT the image entering your context, unlike Read (which costs ~1-2k tokens per image, every turn, forever). Only Read an image when you yourself need to see its content.
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `9e8478ad` | fix(compaction): 停止将 base64 图片当作文本计价；添加防抖断路器。修复 token 估算器，引入 `stringifyWithBinaryPlaceholders`，替换二进制字段为固定成本占位符；在自动压缩触发逻辑中添加 Anti-thrash breaker，防止稳态上下文过大导致的重复压缩；添加回归测试 `token-counter.test.ts`。 |
| `798b2d8b` | fix(tools): 修复 Read 工具描述，避免引导高上下文成本的“展示”行为。明确 Read 仅用于 Agent 自身需要查看图片内容，用户展示应使用 send-file 技能；更新 send-file 技能描述，强调其零上下文成本优势。 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **性能/体验** | 高 | 用户每次发送消息都看到 "Compacting context…" 动画，但无实际效果，造成困惑和焦虑 |
| **资源浪费** | 高 | 反复触发自动压缩，每次压缩会调用 LLM summarizer，产生不必要的 API 费用和延迟 |
| **上下文污染** | 中 | 估算器虚高导致无法正确评估真实上下文用量，可能阻止必要的压缩或产生错误决策 |
| **引导错误** | 中 | Read 工具描述鼓励使用高成本路径展示图片，导致 Agent 频繁将图片读入上下文，进一步加剧上下文膨胀 |
| **用户信任** | 低 | 闪烁的压缩提示毫无效果，降低用户对系统稳定性的信任 |

## 经验教训

### 1. Token 估算必须与实际计费口径一致

二进制数据（如图片、音频、文件）在 API 供应商处以固定成本计价，而非按字符数/4 估算。使用 `JSON.stringify` 直接序列化包含 base64 的对象会导致估算值严重偏离实际，进而影响所有依赖估算值的自动机制。系统必须对所有二进制字段采用与实际计费一致的占位符或估算方式。

**行动项**: 审查所有 token 估算路径，确保二进制数据处理符合供应商计价模型；为估算函数添加针对二进制数据、超长字符串的专项测试。

### 2. 自动触发机制需要防抖和回滞

基于阈值的自动操作（如自动压缩）如果仅以单一条件触发，可能在稳态上下文无法达到阈值时反复触发，造成资源浪费和用户体验问题。应采用防抖（Debounce）或回滞（Hysteresis）机制：在操作完成后验证效果，若无效则暂停触发，直到条件显著改善。

**行动项**: 为所有自动触发操作（压缩、摘要、清理等）设计防抖/回滞模式，防止无效重复执行；添加日志和监控指标跟踪触发频率和效果。

### 3. 工具描述应引导最优路径，避免隐性成本

工具和技能的 description 是 Agent 决策的重要依据，若包含误导性示例（如“快速展示”），会导致 Agent 选择高成本路径。在编写工具描述时，必须明确成本影响，并引导使用零成本或低成本替代方案。

**行动项**: 对所有工具描述进行成本审计，特别是涉及上下文、token、网络、时间的隐性成本，补充最优实践指引。

## 预防措施

### 短期
- [ ] 完善 `token-counter.test.ts` 回归测试，覆盖更多二进制字段（audio_base64、file_base64、blob 等）和边界情况（长度刚好 4000、非 base64 的 data 字段）。
- [ ] 监控生产环境中 `AutoCompact` 触发频率和 `compactionThrashState` 进入 `suspended` 状态的线程数量，验证修复效果。
- [ ] 审查所有工具描述，特别是涉及文件、图片、上下文的描述，移除任何可能诱导高成本行为的措辞。

### 长期
- [ ] 重构 token 估算器，引入供应商特定的 tokenizer 或计费模型，实现更精确的上下文用量统计。
- [ ] 将防抖断路器抽象为通用工具，应用于所有基于用量的自动触发逻辑。
- [ ] 在 Agent 决策提示中加入上下文成本意识，引导其优先选择低上下文占用的工具和操作路径。

## 相关文档

- `electron/token-counter.ts` - Token 估算核心模块，新增二进制占位符替换逻辑
- `electron/context-compactor.ts` - 上下文压缩器，修复其 ModelMessage 估算中的二进制处理
- `electron/server.ts` - 服务端自动压缩触发逻辑，新增 anti-thrash breaker
- `electron/token-counter.test.ts` - 回归测试，验证二进制 token 估算修复
- `electron/tools/read.ts` - Read 工具描述修复，明确图片读取边界
- `electron/skills/bundled/send-file/SKILL.md` - send-file 技能描述更新，强调零上下文成本展示路径