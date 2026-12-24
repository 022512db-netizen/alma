# Postmortem: 音频可视化与分析器配置

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-042 |
| **严重级别** | P2 - 中等 (功能性问题) |
| **影响范围** | 所有使用 Live Coding 音频可视化功能的用户 |
| **发生时间** | 2026-01-18 19:28 ~ 2026-01-18 20:18 |
| **持续时间** | 约 50 分钟 |
| **修复 Commits** | 5 个 |

## 事故描述

Live Coding 功能中的音频可视化无法正常工作，用户在播放 Strudel 代码时看不到频谱可视化效果。问题的根本原因是音频分析器(AnalyserNode)未正确连接到音频输出流，导致可视化组件无法获取实时音频频谱数据。

修复过程经历了多次技术方案迭代：
1. 首先尝试通过自定义 AudioContext 分析器链路
2. 然后通过 AudioContext 原型链劫持方式拦截音频
3. 使用动态导入确保补丁时机正确
4. 最终采用 Strudel 框架原生的音频分析器 API

该问题影响了所有依赖音频可视化的 Live Coding 用户体验，但不影响音频播放功能本身。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01-18 19:28 | 初始修复：创建自定义音频分析器链路 | `f4ee9ff` |
| 01-18 19:43 | 补丁 AudioContext 原型链拦截音频输出 | `c02fac4` |
| 01-18 19:48 | 使用动态导入确保补丁执行时机 | `252d8f1` |
| 01-18 20:07 | **主要修复**：简化包依赖和 AudioContext 补丁 | `8f49044` |
| 01-18 20:18 | **最终方案**：采用 Strudel 原生分析器 API | `310abef` |

## 根因分析

### 核心问题：音频分析器未正确连接到音频流

系统中音频可视化功能依赖 AnalyserNode 来获取实时频谱数据，但该节点未正确插入到 Strudel 的音频输出链路中。

### 问题 1: 分析器与音频输出链路断开

**文件**: `src/lib/strudel/engine.ts`

**问题**：最初的实现中，analyser 节点直接连接到 destination，但 Strudel 的音频输出并未通过该分析器。

```typescript
// 问题代码
const analyser = audioContext.createAnalyser();
analyser.fftSize = 256;
analyser.smoothingTimeConstant = 0.8;

// Connect analyser to destination
analyser.connect(audioContext.destination);
```

**修复**：创建音频链路 gainNode -> analyser -> destination，并将 Strudel 输出路由到 gainNode。

```typescript
// 修复代码
// Create our audio chain: gainNode -> analyser -> destination
const gainNode = audioContext.createGain();
gainNode.gain.value = 1.0;

const analyser = audioContext.createAnalyser();
analyser.fftSize = 256;
analyser.smoothingTimeConstant = 0.8;

// Connect: gainNode -> analyser -> destination
gainNode.connect(analyser);
analyser.connect(audioContext.destination);
```

### 问题 2: AudioContext 劫持时机错误

**文件**: `src/lib/strudel/engine.ts`

**问题**：尝试在 Strudel 初始化后劫持 AudioContext，但此时 AudioContext 已被创建并使用。

```typescript
// 问题代码 - 劫持时机太晚
async function initStrudelEngine(): Promise<StrudelEngine> {
    await initStrudel(); // AudioContext 已创建
    patchAudioContext(); // 补丁无效
}
```

**修复**：在动态导入 Strudel 模块之前先执行 AudioContext 补丁。

```typescript
// 修复代码
async function loadStrudelModules() {
    if (strudelWeb) return;
    
    // Patch BEFORE loading Strudel
    patchAudioContext();
    
    // Dynamic imports - these will use the patched AudioContext
    strudelWeb = await import('@strudel/web');
    strudelMini = await import('@strudel/mini');
}
```

### 问题 3: 包依赖重复和版本冲突

**文件**: `package.json`, `electron.vite.config.ts`

**问题**：安装了多个重复的 Strudel 包，导致模块加载时出现"loaded more than once"警告和版本冲突。

```json
// 问题代码
"@strudel/core": "^1.2.6",
"@strudel/mini": "^1.2.6",
"@strudel/repl": "^1.3.0",
"@strudel/tonal": "^1.2.6",
"@strudel/transpiler": "^1.2.6",
"@strudel/web": "^1.3.0",
"@strudel/webaudio": "^1.3.0"
```

**修复**：只保留 @strudel/web，添加包版本锁定和重复删除。

```json
// 修复代码
"@strudel/web": "^1.3.0",

"overrides": {
  "node-abi": "^4.24.0",
  "@strudel/core": "1.2.6"
}
```

### 问题 4: 音频数据类型和数值范围不匹配

**文件**: `src/hooks/useLiveCoding.ts`, `src/components/livecoding/LiveCodingVisualization.tsx`

**问题**：使用 Uint8Array (0-255) 类型期望音频数据，但 Strudel 原生分析器返回 Float32Array 分贝值 (-100 to 0)。

```typescript
// 问题代码
const [audioData, setAudioData] = useState<Uint8Array>(new Uint8Array(128));

// 可视化中的错误处理
const value = audioData[dataIndex] || 0;
const barHeight = (value / 255) * height; // 错误的数值范围
```

**修复**：更改为 Float32Array 类型，并正确处理分贝值范围。

```typescript
// 修复代码
const [audioData, setAudioData] = useState<Float32Array>(new Float32Array(512));

// 正确的分贝值范围处理
const minDb = -80; // minimum visible dB level
const maxDb = -10; // maximum dB level
const normalized = Math.max(0, Math.min(1, (dbValue - minDb) / (maxDb - minDb)));
const barHeight = Math.max(1, normalized * height);
```

### 问题 5: 复杂的 AudioContext 补丁方案

**文件**: `src/lib/strudel/engine.ts`

**问题**：通过原型链劫持 AudioContext.destination 的复杂实现，容易出错且难以维护。

```typescript
// 问题代码
Object.defineProperty(AudioContext.prototype, 'destination', {
    get: function (this: AudioContext) {
        const realDest = originalDestinationGetter.call(this);
        // 复杂的拦截逻辑...
        return interceptNode;
    },
    configurable: true,
});
```

**修复**：直接使用 Strudel 框架提供的原生音频分析器 API。

```typescript
// 修复代码
// Add analyzer for visualization
let patternWithAnalyzer = result;
if (typeof result.analyze === 'function') {
    patternWithAnalyzer = result.analyze(ANALYSER_ID);
    console.log('[Strudel] Added analyzer with ID:', ANALYSER_ID);
}

// Get audio data using Strudel's native API
const data = strudelWeb.getAnalyzerData('frequency', ANALYSER_ID);
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `f4ee9ff` | 初始尝试：创建自定义音频分析器链路 |
| `c02fac4` | AudioContext 原型链补丁实现音频拦截 |
| `252d8f1` | 动态导入确保补丁执行时机正确 |
| `8f49044` | **主要修复**：简化依赖、版本锁定、完善补丁 |
| `310abef` | **最终方案**：采用 Strudel 原生分析器 API |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **可视化功能失效** | 中 | Live Coding 音频可视化无显示 |
| **用户体验下降** | 中 | 缺少视觉反馈影响编程体验 |
| **功能不完整** | 低 | 音频播放正常但缺少可视化 |
| **开发调试困难** | 低 | 无法通过可视化判断音频状态 |

## 经验教训

### 1. 优先使用框架原生 API 而非底层劫持

复杂的底层补丁和原型链劫持容易引入难以调试的问题。应当首先调研框架是否提供原生解决方案。

**行动项**: 建立技术选型指南，优先考虑框架原生 API。

### 2. 包依赖管理和版本控制

多个相关包的重复安装会导致模块冲突和运行时警告，影响应用稳定性。

**行动项**: 添加依赖检查工具，定期审查和清理重复包依赖。

### 3. 数据类型和数值范围的严格匹配

不同 API 返回的数据类型和数值范围可能不同，需要在接口层面进行严格的类型检查和数值转换。

**行动项**: 为音频数据处理添加类型安全的适配器层。

### 4. 渐进式调试和方案验证

复杂问题应当通过小步快跑的方式逐步验证，避免一次性引入过多变更。

**行动项**: 建立功能开发的渐进式验证流程。

## 预防措施

### 短期

- [ ] 添加音频可视化功能的自动化测试
- [ ] 审查所有音频相关组件的数据类型一致性
- [ ] 建立 Strudel 框架 API 使用文档

### 长期

- [ ] 实现音频数据处理的统一适配器层
- [ ] 建立第三方框架集成的最佳实践指南
- [ ] 添加包依赖自动检查和清理工具
- [ ] 建立音频功能的端到端测试套件

## 相关文档

- `src/lib/strudel/engine.ts` - Strudel 引擎核心实现
- `src/hooks/useLiveCoding.ts` - Live Coding 功能 Hook
- `src/components/livecoding/LiveCodingVisualization.tsx` - 音频可视化组件
- `src/components/ai-elements/strudel-block.tsx` - AI 元素中的 Strudel 块
- `package.json` - 包依赖管理
- `electron.vite.config.ts` - Vite 构建配置
- `src/index.css` - 样式文件