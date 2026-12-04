# Postmortem: 聊天流式淡入动画恢复问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-129 |
| **严重级别** | P2 - 高优先级（核心体验退化，影响流式阅读与视觉连续性） |
| **影响范围** | 所有使用聊天流式输出的用户，尤其是长文本、中文混排、带 Markdown 结构、引用块或数学公式的响应展示场景 |
| **发生时间** | 2026-05-12 |
| **持续时间** | 约 1 小时 9 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故表现为聊天界面的**流式输出淡入动画失效或表现异常**。用户在 AI 回复逐字/逐段流式生成时，原本应当平滑、连续地呈现文本内容，但在实际渲染中出现了以下问题：

1. **淡入粒度错误**：文本被按字符而非稳定词级/语义片段进行动画，导致中文、英文、标点与空白的视觉节奏失衡；
2. **已渲染内容重复动画**：随着流式内容不断更新，旧内容所在 DOM 节点被重新构造，导致之前已经显示过的单词或段落再次触发淡入；
3. **流式平滑器参数失衡**：初始缓冲过大、追赶策略偏保守，造成动画明显滞后，用户感知为“卡顿”“突然跳字”或“淡入被吞掉”；
4. **特殊内容兼容性不足**：代码块、数学公式、表格等结构与文本动画逻辑耦合不当，增加了渲染不稳定性；
5. **引用响应与普通响应不一致**：`response.tsx` 与 `response-with-citations.tsx` 在流式动画接入方式上存在差异，导致不同响应容器下动画效果不统一。

这是一次**前端流式渲染策略退化**事故，不涉及数据错误或安全问题，但直接影响核心产品体验：用户对“AI 正在思考并持续生成”的感知被破坏，阅读连贯性下降，且视觉质量明显低于预期。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-05-12 11:13:42 +0800 | 第一轮修复：恢复平滑流式淡入，调整分段与节流策略 | `a75b913f` |
| 2026-05-12 12:22:59 +0800 | 第二轮修复：恢复 React 层稳定词级淡入，解决重复动画与节点稳定性问题 | `6e170ff0` |

## 根因分析

### 核心问题：动画实现层级选择错误，导致“文本切分”和“DOM 稳定性”同时失效

本次事故的根因不是单一 bug，而是**两类机制同时退化**：

1. **内容平滑输出机制**（`useSmoothStreamContent.ts`）调整后，流式输出的节奏和缓冲策略不再适配淡入动画；
2. **淡入动画实现位置**放在 rehype/HAST 树变换层，导致每次流式更新都可能重建文本包装结构，无法利用 React 对已有节点的稳定复用能力。

换言之，问题并不只是“动画没生效”，而是**内容切片策略 + 渲染层级选择 + CSS 动画作用域**三者的组合失配：

- 切得太粗：动画跟不上；
- 切得太细：字符闪烁感强；
- 放在 AST 层包 span：React 难以保留已显示词的稳定节点；
- 流式容器反复更新：旧内容重复触发动画；
- 特殊节点未充分排除：代码/数学等异步替换内容更容易产生二次动画或错位感。

以下分项说明具体问题。

---

### 问题 1：rehype 层字符级包装导致已渲染文本节点不稳定

**文件**: `src/components/ai-elements/fadeText.tsx`

**问题**：  
第一轮实现将文本在 HAST/rehype 阶段直接拆成字符，并为每个字符创建 `animate-fade-in` 包装节点：

```typescript
// 问题代码
const segmentText = (value: string): string[] => {
    if (!value) return [];
    return Array.from(value);
};

const createFadeSpan = (value: string): Element => ({
    type: 'element',
    tagName: 'span',
    properties: {
        className: 'animate-fade-in',
    },
    children: [
        {
            type: 'text',
            value,
        },
    ],
});
```

这类方案的问题在于：

- 每次流式内容追加后，markdown 重新解析，HAST 树重新生成；
- 文本节点被重新切分成大量新的 span；
- React 无法基于稳定位置保留“此前已经显示”的词/字节点；
- 结果是**旧文本也会被重新动画**，用户看到反复淡入、闪动或不自然的视觉回放。

尤其在流式场景下，DOM 稳定性比“理论上的文本切分精度”更重要。字符级分段进一步放大了这个问题。

**修复**：  
第二轮修复彻底放弃 rehype 层 AST 包装，改为在 React 组件层遍历 `children`，按词级切分文本，并依赖 React 子节点位置生成稳定 key，使已存在的内容保留原有 DOM，仅新增内容触发动画：

```typescript
// 修复代码
import { Children, cloneElement, Fragment, isValidElement, type FC, type ReactNode } from 'react';

// Word-level fade-in via Streamdown `components` overrides. Walking the React
// children tree gives React stable per-position keys, so existing words keep
// their DOM nodes while only newly appearing words animate.

type WordSegmenter = { segment(input: string): Iterable<{ segment: string; isWordLike?: boolean }> };
const SegmenterCtor = (Intl as unknown as { Segmenter?: new (locale: string, opts: { granularity: string }) => WordSegmenter }).Segmenter;
const segmenter: WordSegmenter | null = SegmenterCtor ? new SegmenterCtor('zh', { granularity: 'word' }) : null;

const isWhitespace = (s: string) => /^\s+$/.test(s);

const splitText = (value: string): Array<{ value: string; fade: boolean }> => {
    if (!value) return [];
    if (!segmenter) {
        return value
            .split(/(\s+)/)
            .filter(Boolean)
            .map(v => ({ value: v, fade: !isWhitespace(v) }));
    }

    const out: Array<{ value: string; fade: boolean }> = [];
    for (const seg of segmenter.segment(value)) {
        if (!seg.segment) continue;
        out.push({ value: seg.segment, fade: !isWhitespace(seg.segment) });
    }
    return out;
};

const renderTextAsSpans = (text: string): ReactNode => {
    const parts = splitText(text);
    if (parts.length === 0) return text;

    return parts.map((part, i) => {
        if (!part.fade) return <Fragment key={`t${i}`}>{part.value}</Fragment>;
        return (
            <span key={`w${i}`} className="alma-fade-word">
                {part.value}
            </span>
        );
    });
};
```

这一修复的本质是：**把“动画应该作用于哪些文本”这个决定，从 markdown AST 变换阶段，前移到 React 渲染阶段**，从而恢复节点稳定性。

---

### 问题 2：特殊节点跳过规则不完整，导致结构化内容渲染风险上升

**文件**: `src/components/ai-elements/fadeText.tsx`

**问题**：  
第一轮修复虽然增加了对部分结构节点的排除，但依旧采用“遍历元素并包裹文本”的策略。特殊节点识别依赖 tag 与 className，逻辑复杂且容易遗漏：

```typescript
// 问题代码
const SKIP_TAGS = new Set(['code', 'pre', 'script', 'style', 'svg', 'table', 'math', 'mjx-container']);

const hasClassName = (node: Element, className: string, exact = true): boolean => {
    const raw = node.properties?.className;
    if (Array.isArray(raw)) return raw.some(value => (exact ? value === className : String(value).includes(className)));
    return typeof raw === 'string' && (exact ? raw.split(/\s+/).includes(className) : raw.includes(className));
};

const shouldSkipElement = (node: Element): boolean =>
    SKIP_TAGS.has(node.tagName) || hasClassName(node, 'katex', false) || hasClassName(node, 'animate-fade-in');
```

这种方式的缺陷在于：

- 数学渲染、代码高亮、异步替换型节点会在后续渲染中再次改变 DOM；
- 在 rehype 阶段过早包裹文本，容易与后续组件层或第三方库的内部 DOM 更新冲突；
- 即便“跳过规则”写得更完整，也仍无法解决 AST 层动画包裹的根本问题。

**修复**：  
第二轮修复简化为只在 React 文本层对常见排版标签应用淡入组件，并明确跳过不适合做词级包装的标签：

```typescript
// 修复代码
const SKIP_TAGS = new Set(['code', 'pre', 'math', 'mjx-container', 'svg']);

export const fadeWalk = (node: ReactNode): ReactNode => {
    if (node === null || node === undefined || typeof node === 'boolean') return node;
    if (typeof node === 'string') return renderTextAsSpans(node);
    if (typeof node === 'number') return node;

    if (Array.isArray(node)) {
        return Children.map(node, (child, i) => <Fragment key={i}>{fadeWalk(child)}</Fragment>);
    }

    if (isValidElement(node)) {
        const props = node.props as { children?: ReactNode } | undefined;
        if (typeof node.type === 'string' && SKIP_TAGS.has(node.type)) return node;
        if (props?.children !== undefined) {
            return cloneElement(node, undefined, fadeWalk(props.children));
        }
    }

    return node;
};
```

该修复将“跳过规则”的复杂度从 AST 层剥离出来，使动画逻辑更聚焦于**纯文本可视节点**。

---

### 问题 3：流式平滑器初始缓冲与追赶算法过于保守，导致动画滞后与跳变

**文件**: `src/hooks/useSmoothStreamContent.ts`

**问题**：  
旧逻辑的初始缓冲区较大，且等待时间偏长：

```typescript
// 问题代码
const INITIAL_BUFFER_MIN_CHARS = 16;
const INITIAL_BUFFER_MAX_CHARS = 36;
const INITIAL_BUFFER_MAX_WAIT_SECONDS = 0.85;
```

这意味着在实际 token 到达较快时，前端会刻意攒出较多内容后再显示。用户主观体验是：

- 响应起步慢；
- 一旦开始显示，往往是整段跳出；
- 与淡入动画组合时，动画像被压缩或掩盖；
- “边生成边阅读”的体验减弱。

此外，旧版还采用“词边界前瞻”对 chunk 对齐：

```typescript
// 问题代码
const wordEnd = alignWordChunkEnd(targetRef.current, cur, Math.min(cur + chars, total), total);
const nextCount = alignStreamingMarkdownLinkEnd(targetRef.current, cur, wordEnd, total);
```

该策略虽然试图保证词边界完整，但在流式细粒度更新时会造成：
- 等待额外字符才能提交；
- 中英文混合下边界判断不稳定；
- 渲染节奏不够线性。

更重要的是，旧版吞吐控制围绕“最坏 gap 安全速度”做保守估算：

```typescript
// 问题代码
const maxGapS = Math.max(0.5, maxGapMsRef.current / 1000);
const SAFETY = 1.5 + stallCountRef.current * 0.2;
const safeCps = backlog / (maxGapS * SAFETY);
const arrivalCap = Math.min(arrivalCps, effectiveCps);
const sustainableCps = Math.min(safeCps, arrivalCap);
const cps = sustainableCps >= MIN_CPS ? clamp(sustainableCps, MIN_CPS, MAX_CPS) : clamp(sustainableCps, 1, MIN_CPS);
```

这种算法重心在“绝不追过头”，但在实际 UI 上表现为**过度保守**，使动画失去“顺滑贴近数据流”的感觉。

**修复**：  
第一轮修复显著缩小初始缓冲，提升流式起步速度：

```typescript
// 修复代码
const INITIAL_BUFFER_MIN_CHARS = 3;
const INITIAL_BUFFER_MAX_CHARS = 8;
const INITIAL_BUFFER_MAX_WAIT_SECONDS = 0.18;
```

同时取消词边界前瞻，以更轻量、可预测的片段边界策略为主：

```typescript
// 修复代码
const nextCount = alignSliceEnd(targetRef.current, Math.min(cur + chars, total));
```

并重写基于 backlog 压力与目标滞后量的显示控制逻辑：

```typescript
// 修复代码
const arrivalCap = Math.min(arrivalCps, effectiveCps);
const targetLagChars = clamp(Math.round(arrivalCap * 0.12), 2, 24);
const backlogPressure = targetLagChars > 0 ? backlog / targetLagChars : 1;
const pressure = clamp(backlogPressure * 0.7 + (stallCountRef.current > 0 ? 0.2 : 0), 0.85, 4);
const cps = clamp(arrivalCap * pressure, MIN_CPS, MAX_CPS);
const desiredDisplayed = Math.max(0, total - targetLagChars);
const maxReveal = Math.max(0, desiredDisplayed - cur);

if (maxReveal < 1) {
    phaseRef.current = 'waiting';
    currentCpsRef.current = 0;
    rafRef.current = requestAnimationFrame(tick);
    return;
}
```

以及在每帧 reveal 时限制最多只追到“期望滞后线”之前：

```typescript
// 修复代码
charAccumRef.current += cps * dt;
const chars = Math.min(Math.floor(charAccumRef.current), backlog, maxReveal);
if (chars < 1) {
    rafRef.current = requestAnimationFrame(tick);
    return;
}

const sliceEnd = alignSliceEnd(targetRef.current, Math.min(cur + chars, total));
const nextCount = alignStreamingMarkdownLinkEnd(targetRef.current, cur, sliceEnd, total);
```

修复后的策略不是一味追求“完整词再出现”，而是追求**稳定、低延迟、贴近输入速率**的展示节奏，使动画重新可见且自然。

---

### 问题 4：CSS 动画作用对象与时长不匹配，导致视觉效果失真

**文件**: `src/index.css`

**问题**：  
第一轮修复使用的是 `.animate-fade-in` 和 `.katex-html span` 统一动画，时长被调整为 280ms：

```css
/* 问题代码 */
.streaming-response .animate-fade-in,
.streaming-response .katex-html span {
    opacity: 1;
    animation: almaWordFadeIn 280ms cubic-bezier(0.33, 0, 0.67, 1) forwards;
}
```

这一方案的问题包括：

- 选择器过宽，公式内部 span 也会被动画波及；
- 与字符级切分结合后，280ms 对高频小粒度更新过快，容易表现为“闪一下就没了”；
- 动画作用于 AST 包裹节点，旧内容重新挂载时也会再次触发。

**修复**：  
第二轮修复将 CSS 目标收敛到 React 层生成的 `alma-fade-word`，并明确对预挂载内容禁用动画：

```css
/* 修复代码 */
.streaming-response .alma-fade-word {
    opacity: 1;
    animation: almaWordFadeIn 0.6s ease-out;
}

.streaming-response > [data-pre-mounted] .alma-fade-word {
    animation: none;
}

@media (prefers-reduced-motion: reduce) {
    .streaming-response .alma-fade-word {
        animation: none;
    }
}
```

这使动画语义变得清晰：

- 只有“新词”才动画；
- 已经存在的块级节点不会在后续流式更新中被重复动效污染；
- 视觉时长恢复到更接近阅读节奏的 0.6s。

---

### 问题 5：响应组件中淡入插件接入方式错误，导致普通响应与引用响应行为不一致

**文件**: `src/components/ai-elements/response.tsx`  
**文件**: `src/components/ai-elements/response-with-citations.tsx`

**问题**：  
旧实现通过 `rehypePlugins` 条件注入 `rehypeStreamAnimated`，并依赖 streaming 状态控制是否启用：

```typescript
// 问题代码 - response.tsx
const shouldUseFadePlugin = smootherEnabledRef.current;

const rehypePlugins = useMemo(
    () =>
        [rehypeLocalFileImages, ...Object.values(defaultRehypePlugins), ...(shouldUseFadePlugin ? [rehypeStreamAnimated] : [])] as Parameters<
            typeof Streamdown
        >[0]['rehypePlugins'],
    [shouldUseFadePlugin]
);
```

```typescript
// 问题代码 - response-with-citations.tsx
const shouldUseFadePlugin = smootherEnabledRef.current;

const rehypePlugins = useMemo(
    () =>
        [...Object.values(defaultRehypePlugins), ...(shouldUseFadePlugin ? [rehypeStreamAnimated] : [])] as Parameters<
            typeof Streamdown
        >[0]['rehypePlugins'],
    [shouldUseFadePlugin]
);
```

问题在于：

- 动画是否启用被绑定在 plugin 列表上，增加了渲染链复杂度；
- `response.tsx` 与 `response-with-citations.tsx` 的 plugin 组合不完全一致；
- 一旦 markdown 块重算，rehype 插件再次执行，旧节点稳定性继续受损。

**修复**：  
两个组件统一改为使用 `fadeComponents` 注入 Streamdown 组件覆盖层，不再通过 rehype 做文本包装：

```typescript
// 修复代码 - response.tsx
const allComponents = useMemo(
    () => ({
        a: ExternalLink,
        code: AsyncCode,
        img: LocalImage,
        ...fadeComponents,
        ...components,
    }),
    [components]
);

const rehypePlugins = useMemo(
    () => [rehypeLocalFileImages, ...Object.values(defaultRehypePlugins)] as Parameters<typeof Streamdown>[0]['rehypePlugins'],
    []
);
```

```typescript
// 修复代码 - response-with-citations.tsx
const allComponents = useMemo(
    () => ({
        a: ExternalLink,
        code: AsyncCode,
        ...fadeComponents,
        ...components,
    }),
    [components]
);

const rehypePlugins = useMemo(() => [...Object.values(defaultRehypePlugins)] as Parameters<typeof Streamdown>[0]['rehypePlugins'], []);
```

通过统一组件层注入，普通响应与带引用响应恢复到一致行为模型。

---

### 问题 6：缺少“预挂载内容”标记，导致历史内容在流式容器建立时也参与动画

**文件**: `src/components/ai-elements/response.tsx`  
**文件**: `src/components/ai-elements/response-with-citations.tsx`

**问题**：  
当 `.streaming-response` 容器首次渲染时，内部可能已经存在部分块级子元素。如果没有额外标记，CSS 选择器会把这些**非新增内容**也视为“应动画内容”。

这会导致：

- 初次进入流式状态时，已存在文本一起淡入；
- 大块历史文本在挂载时闪动；
- 用户误认为重新生成或重绘。

**修复**：  
在两个组件中增加 `useLayoutEffect`，于布局阶段给已存在的直接子节点打上 `data-pre-mounted` 标记：

```typescript
// 修复代码 - response.tsx / response-with-citations.tsx
useLayoutEffect(() => {
    const streamingEl = containerRef.current?.querySelector('.streaming-response');
    if (!streamingEl) return;
    for (const child of Array.from(streamingEl.children)) {
        (child as HTMLElement).dataset.preMounted = '';
    }
}, []);
```

随后配合 CSS：

```css
.streaming-response > [data-pre-mounted] .alma-fade-word {
    animation: none;
}
```

这一步非常关键，它将“历史已存在内容”和“后续新增内容”区分开来，避免初始挂载时的误动画。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `a75b913f` | fix(chat): restore smooth streaming fade |
| `6e170ff0` | fix(chat): restore react word fade |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **流式阅读体验退化** | 高 | AI 回复虽能正常生成，但缺少稳定、平滑的逐步展示，影响阅读节奏 |
| **视觉连续性受损** | 高 | 已显示内容可能重复淡入，出现闪动、回放感或不自然跳变 |
| **中文/混排表现异常** | 中 | 字符级拆分使中文、标点、空格与英文单词的淡入节奏失衡 |
| **Markdown 结构展示不稳定** | 中 | 标题、列表、引用、带引用响应等场景动画表现不一致 |
| **代码/数学内容兼容风险** | 中 | 特殊渲染节点可能受到不应有的动画影响，增加视觉噪声 |
| **无障碍与动态效果一致性问题** | 低 | 若动画选择器不收敛，`prefers-reduced-motion` 的效果控制可能不够精确 |

## 经验教训

### 1. 流式动画应优先建立在“稳定 DOM 节点”之上

在流式渲染场景中，最重要的不是把文本拆得多细，而是确保**已经显示过的内容不会因后续更新而被重新创建**。  
将动画逻辑放在 rehype/AST 层，虽然实现看似集中，但会随着 markdown 重解析频繁重建包装节点，不适合作为“增量文本动画”的基础。

**行动项**: 建立前端渲染规范：涉及流式渐进显示的动画一律优先在 React 组件层实现，除非能证明 AST 层具备稳定节点复用能力。

### 2. 平滑器参数必须与动画策略联动设计

流式平滑算法并不是独立于动画存在的。  
如果缓冲过大，动画会失去意义；如果切片过细且节奏不稳，动画会表现为抖动。平滑器与视觉表现必须被视为同一系统进行调优，而不能分别“各自最优”。

**行动项**: 为 `useSmoothStreamContent` 建立体验基线测试，覆盖“首字延迟”“平均追赶滞后”“每秒可见字符变化稳定度”等指标。

### 3. 特殊内容应采用显式白名单/黑名单策略，而非隐式兼容

代码块、数学公式、SVG、表格等内容本身就有独立的渲染生命周期。对这些节点尝试“通用文本动画”通常会引入边界问题。  
这类节点应被明确排除，或采用独立动画策略，而不是试图通过更复杂的遍历规则“兼容一切”。

**行动项**: 将代码、数学、表格、引用、图片等渲染类型纳入流式动画兼容矩阵，并在 PR 模板中要求说明新增节点是否参与淡入。

### 4. 样式选择器必须表达“语义边界”，不能只表达“结构命中”

此前 `.animate-fade-in`、`.katex-html span` 这类选择器，更多是“能选中目标”，而不是“只选中新出现且应动画的目标”。  
CSS 选择器应尽量服务于明确语义，如“新词节点”“预挂载节点”“活动流式容器”。

**行动项**: 在样式评审中增加一项检查：动画类名必须反映语义，而不是仅代表视觉效果。

## 预防措施

### 短期
- [ ] 为 `useSmoothStreamContent` 增加单元测试，覆盖初始缓冲、stall、backlog pressure 与 markdown link 对齐场景
- [ ] 为 `fadeText.tsx` 增加 React 渲染测试，验证“旧词不重复动画、新词才动画”
- [ ] 为 `response.tsx` 与 `response-with-citations.tsx` 增加快照与交互测试，确保两种响应容器行为一致
- [ ] 增加中文、英文、混排、数学、代码块、列表、引用块的视觉回归测试
- [ ] 将 `prefers-reduced-motion` 纳入流式组件测试矩阵

### 长期
- [ ] 建立统一的“流式渲染架构规范”，将文本平滑、动画、markdown 增量渲染作为一个完整子系统设计
- [ ] 引入自动化视觉回归基线，对流式聊天场景做逐帧录制或 DOM 变化比对
- [ ] 为核心聊天体验建立性能与体验双指标监控，包括首字出现时间、平均流式滞后、动画重复率
- [ ] 抽象统一的流式文本组件，避免多个响应组件分别维护动画接入逻辑
- [ ] 在发布流程中增加“高频 UI 体验变更”专项验收，防止仅凭功能正确就合入

## 相关文档

- `src/components/ai-elements/fadeText.tsx` - 流式文本淡入逻辑的核心实现，从 rehype AST 方案切换为 React 组件层词级淡入
- `src/components/ai-elements/response.tsx` - 普通聊天响应渲染组件，接入 `fadeComponents` 并为预挂载内容打标
- `src/components/ai-elements/response-with-citations.tsx` - 带引用的聊天响应组件，统一接入 React 层淡入逻辑
- `src/hooks/useSmoothStreamContent.ts` - 流式内容平滑输出算法，调整初始缓冲、追赶策略和 reveal 节奏
- `src/index.css` - 流式淡入动画样式定义，新增 `alma-fade-word` 语义类与预挂载禁动效规则