# Postmortem: 加载动画显示修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-193 |
| **严重级别** | P3 - 低 (体验问题) |
| **影响范围** | 所有在 AI 生成期间查看加载动画和结果出现的用户 |
| **发生时间** | 2026-08-08 |
| **持续时间** | 约 2 小时 (14:56 ~ 16:55，修复完成) |
| **修复 Commits** | 2 个 |

## 事故描述

在 AI 生成回复的过程中，加载动画存在三处视觉缺陷，降低了界面传达的准确性和连贯性：

1. **间隙球体（gap orb）状态映射错误**：在“Following the thread”阶段，球体原本使用 `solving`（解谜）动画，随后被改为 `listening`（聆听），但这两个动画均无法正确表达“模型在阶段之间主动工作”的语义——倾斜轨道上的粒子运动代表“正在工作”，而非“等待用户”或“拼合谜题”。
2. **结果内容生硬出现**：当加载动画还在播放时，记忆、技能、工具指示器以及思考步骤的结果芯片会在一帧之内以全量不透明度直接“闪入”，打断用户正在追踪的动画，让整个序列读起来像是中断，而非加载过程的自然结束。
3. **预生成状态球体尺寸失衡**：`TypingIndicator` 中的状态球体以默认 20 CSS px 渲染，而旁边伴随文字的字体大小仅为 14 px，导致球体视觉重量过重，压制了本该低调的提示文本。

这些问题组合在一起，导致状态传达混乱、视觉跳跃感明显、信息层级失调，虽未造成功能错误，但显著拉低了整体的打磨感与专业度。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 08-08 14:56 | 修复：结果过渡动画、球体尺寸控制、状态映射由 solving 改为 listening | `390f17f6` |
| 08-08 16:55 | 修复：将 `followingThread` 状态从 listening 更正为 working | `bbee3c0f` |

## 根因分析

### 问题 1: 间隙球体动画语义与阶段含义不匹配

**文件**: `src/components/ui/loading-orb.tsx`

**问题**：`followingThread` 阶段原本映射到 `solving` 状态，播放的是“拼图块组合”动画。这既不符合“模型正在沿着线索推进”的进程含义，也与轨道粒子运动的视觉隐喻相悖。第一次修复改为 `listening`（聆听），虽然比 solving 合理，但仍给人一种“等待用户输入”的错觉，而实际含义恰恰相反——模型在阶段间隙主动工作。最终修正为 `working` 才能准确表达“工作中”的状态。

```typescript
// 问题代码（原始）— 映射为 solving，语义不匹配
const ORB_BY_KIND: Record<LoadingKind, OrbState> = {
    // ...
    followingThread: 'solving',
};

// 中间状态（commit 390f17f6）— 改为 listening，仍不准确
const ORB_BY_KIND: Record<LoadingKind, OrbState> = {
    // ...
    followingThread: 'listening',
};
```

**修复**：将映射彻底改为 `working`，并补充提交说明，明确“倾斜轨道上的粒子是 working，不是 listening；listening 意味着等待用户，这与该行的本意完全相反”。

```typescript
// 最终修复代码（commit bbee3c0f）
const ORB_BY_KIND: Record<LoadingKind, OrbState> = {
    // ...
    followingThread: 'working',
};
```

### 问题 2: 加载动画与结果内容之间无衔接过渡

**文件**: `src/components/ChatMessageCard.tsx`, `src/components/ai-elements/reasoning.tsx`, `src/index.css`

**问题**：当加载动画消失、真实内容（记忆/技能/工具指示器、推理步骤结果等）出现时，这些元素直接以 `opacity: 1` 渲染在页面上，没有一个视觉上的承接过程。对于正在追踪动画的用户，这种硬切会产生“中断感”，而不是“加载结束、结果呈现”的心理预期闭环。

```tsx
// 问题代码 — 结果元素直接渲染，无过渡动画
<div className="flex items-center gap-2 text-xs text-muted-foreground/70 mb-2">
    {/* 记忆/技能/工具指示器 */}
</div>

// reasoning.tsx 中类似
<span className="ml-2 inline-flex shrink-0 items-center gap-1 whitespace-nowrap text-muted-foreground/70 cursor-help transition-colors hover:text-muted-foreground">
    <BrainIcon className="size-3" />
    // ...
</span>
```

**修复**：为这些结果容器添加 `result-settle-in` 动画类，并定义对应的 keyframe 动画：在清除加载器后等待 90ms，再用 240ms 的时间以 `cubic-bezier(0.2, 0.7, 0.3, 1)` 缓动淡入，同时伴随 2px 的上升位移（不缩放、不回弹），足以传达“同一事件的收束”而不引入新干扰。对 `prefers-reduced-motion` 用户直接关闭动画，保证无障碍访问。

```tsx
// 修复代码 — 引入 result-settle-in 动画类
<div className="result-settle-in flex items-center gap-2 text-xs text-muted-foreground/70 mb-2">
    {/* ... */}
</div>

// 对应 CSS 定义
.result-settle-in {
    animation: result-settle-in 0.24s cubic-bezier(0.2, 0.7, 0.3, 1) 0.09s both;
}
@keyframes result-settle-in {
    from { opacity: 0; transform: translateY(2px); }
    to { opacity: 1; transform: none; }
}
@media (prefers-reduced-motion: reduce) {
    .result-settle-in { animation: none; }
}
```

### 问题 3: 预生成状态球体尺寸与周边文字失衡

**文件**: `src/components/TypingIndicator.tsx`, `src/components/ui/loading-orb.tsx`

**问题**：在生成前的状态提示行中，`LoadingOrb` 使用默认的 20×20px 渲染尺寸，而同一行的提示文字为 14px。20px 的球体在视觉上明显压过文字，使本该作为“安静脚注”的状态行变得像一条告示，破坏了信息层级。

```tsx
// 问题代码 — 使用默认 20px 大小
<LoadingOrb kind={kind} label={displayMessage} />
```

**修复**：为 `LoadingOrb` 组件增加 `cssSize` 属性，允许在不改变内部 canvas 渲染分辨率的条件下缩放 CSS 显示尺寸。在 `TypingIndicator` 中将其设为 16px，既保留了 Canvas 20px 渲染的细腻度，又在布局上取得了与 14px 文字协调的重量。

```tsx
// 修复代码 — 通过 cssSize 收敛视觉尺寸
// TypingIndicator.tsx
<LoadingOrb kind={kind} label={displayMessage} cssSize={16} />

// loading-orb.tsx 新增 cssSize 支持
export const LoadingOrb = ({ kind, label, size = 20, cssSize, className }: LoadingOrbProps) => (
    <ThinkingOrb
        state={ORB_BY_KIND[kind]}
        size={size}
        className={cn('shrink-0 opacity-80', className)}
        aria-label={label}
        style={cssSize ? { width: cssSize, height: cssSize } : undefined}
    />
);
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `390f17f6` | 核心修复：结果渐入动画、球体 cssSize 控制、`followingThread` 从 solving 更正为 listening |
| `bbee3c0f` | 最终纠正：`followingThread` 从 listening 更正为 working |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **状态误解** | 低 | 球体播放 solving/listening 动画，让用户误以为模型在解密或等待输入，而非主动工作 |
| **视觉跳跃** | 低 | 结果元素突然出现，无过渡衔接，导致用户感到中断与不连贯 |
| **视觉层级混乱** | 低 | 预生成状态球体过大，文字被压制，信息层级失衡 |
| **整体体验** | 低 | 综合造成产品打磨感不足，但无功能或数据损害 |

## 经验教训

### 1. 动画语义必须与功能阶段严格对齐

loading 动画的每一个视觉状态都在向用户传递“系统正在做什么”的信号。`solving`、`listening`、`working` 具有截然不同的心智模型。将 orbital particle 运动贴错标签，会直接误导用户对等待策略的判断。今后引入新状态时，必须由设计师和开发共同 review 动画在具体上下文中的语意。

**行动项**: 建立 loading 动画状态映射文档，要求每次引入新阶段时进行语义审核。

### 2. 内容呈现需有可感知的“切换完成”信号

当系统完成一项持续数秒的操作并将控制权交还给结果时，不应让结果“瞬间出现”导致视觉跳跃。哪怕仅 240ms 的微弱过渡，也足以将用户的注意力从动画自然导引至内容。这种微交互并不增加等待时间，却显著消除割裂感。

**行动项**: 制定组件入场动画规范（如淡入 + 轻微平移，不超过 300ms），并统一封装为可复用工具类。

### 3. 容器尺寸应与所处排版上下文协调

同一个 20px 的图标在操作栏中可能恰好，但在伴文行中则会破坏行高和视觉平衡。必须允许组件根据上下文微调显示尺寸，且该调整不应损失渲染精度（内部保持原生分辨率）。

**行动项**: 对所有图标化组件添加 `cssSize` 或等价的视觉缩放能力，避免写死宽高。

## 预防措施

### 短期

- [ ] 审查所有 loading 动画状态配置，确保语义与阶段描述一致
- [ ] 为所有主要结果区域添加 muted 入场动画，并封装为 CSS 工具类
- [ ] 检查所有行内图标与文字的大小比例，提供快速调优入口

### 长期

- [ ] 将动画参数（时长、缓动、位移）移入设计系统 token，便于统一迭代
- [ ] 在启用 `prefers-reduced-motion` 的环境下自动禁用非必要入场动画，并通过 CI 做回归检查
- [ ] 引入视觉回归测试覆盖 loading 到结果展示的完整过渡流程

## 相关文档

- `src/components/ui/loading-orb.tsx` - 球体状态映射及 cssSize 属性扩展
- `src/components/TypingIndicator.tsx` - 预生成状态行，应用 cssSize 调整
- `src/components/ChatMessageCard.tsx` - 消息卡片，结果芯片渐入动画的接入点之一
- `src/components/ai-elements/reasoning.tsx` - 推理步骤结果，渐入动画的另一接入点
- `src/index.css` - `.result-settle-in` 动画定义与无障碍适配