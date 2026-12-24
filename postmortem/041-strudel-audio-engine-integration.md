# Postmortem: Strudel音频引擎集成与播放

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-041 |
| **严重级别** | P1 - 高 (核心功能故障) |
| **影响范围** | 所有使用Live Coding音频播放功能的用户 |
| **发生时间** | 2026-01-18 19:24:13 ~ 2026-01-18 19:49:59 |
| **持续时间** | 约 25 分钟 |
| **修复 Commits** | 6 个 |

## 事故描述

Strudel音频引擎的集成实现过程中出现了多个严重问题，导致Live Coding音频播放功能完全不可用。主要问题包括：

1. **AudioContext补丁失效**：尝试通过补丁AudioContext来捕获音频输出用于可视化，但导致音频播放链断裂
2. **全局函数缺失**：@strudel/web的全局函数（stack、note、sound等）未正确注册，导致代码评估失败
3. **模式调度器不兼容**：手动设置的音频调度器与Strudel内置的播放机制冲突
4. **停止函数未正确处理**：音频播放后无法正确停止，导致资源泄漏和多重播放问题
5. **依赖管理混乱**：动态导入模块和全局状态管理导致初始化顺序错误

这是一个影响核心音频功能的严重问题，用户完全无法使用Live Coding的音频播放功能。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01-18 19:24 | 添加@strudel/web包和全局函数注册 | `5613013` |
| 01-18 19:31 | 使用reify确保模式具有所有方法 | `b26005c` |
| 01-18 19:35 | 简化引擎，使用模式内置play()方法 | `e41d856` |
| 01-18 19:38 | 捕获play()返回的停止函数 | `4ff5122` |
| 01-18 19:41 | 直接导入hush函数 | `8771738` |
| 01-18 19:49 | **主要修复**：回退到简单可工作版本 | `d218379` |

## 根因分析

### 核心问题：过度复杂的音频链设计和错误的Strudel集成方式

系统试图通过补丁AudioContext来同时实现音频播放和可视化，但这种方式与Strudel的内部机制冲突，导致音频播放完全失效。

### 问题1：AudioContext补丁导致音频链断裂

**文件**: `src/lib/strudel/engine.ts`

**问题**：尝试通过补丁AudioContext类来拦截音频输出，但破坏了Strudel的正常音频路由

```typescript
// 问题代码
function patchAudioContext() {
    const OriginalAudioContext = window.AudioContext;
    (window as any).AudioContext = class PatchedAudioContext extends OriginalAudioContext {
        private _patchedDestination: GainNode | null = null;
        public _almaAnalyser: AnalyserNode | null = null;

        get destination(): AudioDestinationNode {
            return this._patchedDestination as unknown as AudioDestinationNode;
        }
    };
}
```

**修复**：移除AudioContext补丁，使用标准的AudioContext和简单的analyser节点

```typescript
// 修复代码
// Get Strudel's AudioContext
const audioContext = getAudioContext();

// Create analyser for visualization
const analyser = audioContext.createAnalyser();
analyser.fftSize = 256;
analyser.smoothingTimeConstant = 0.8;
```

### 问题2：动态模块导入导致初始化顺序错误

**文件**: `src/lib/strudel/engine.ts`

**问题**：使用动态导入和复杂的模块管理，导致全局函数注册时机错误

```typescript
// 问题代码
let strudelWeb: any = null;
let strudelMini: any = null;

async function loadStrudelModules() {
    patchAudioContext(); // 在模块加载前补丁
    strudelWeb = await import('@strudel/web');
    strudelMini = await import('@strudel/mini');
}
```

**修复**：直接导入所需模块，简化初始化流程

```typescript
// 修复代码
import { mini } from '@strudel/mini';
import { initStrudel, evaluate as strudelEvaluate, hush as strudelHush } from '@strudel/web';

// Initialize Strudel with all global functions (stack, note, sound, etc.)
await initStrudel();
```

### 问题3：手动调度器与内置播放机制冲突

**文件**: `src/lib/strudel/engine.ts`

**问题**：尝试手动创建和管理音频调度器，与Strudel模式的内置play()方法冲突

```typescript
// 问题代码
const output = webaudioOutput({
    audioContext,
    destination: engine.gainNode || audioContext.destination,
});

const cps = playbackState.bpm / 60 / 4;
currentScheduler = pattern.withCps(cps).scheduler(output, 0.1);
currentScheduler.start();
```

**修复**：使用Strudel模式的内置play()方法，让框架自己处理调度

```typescript
// 修复代码
if (typeof pattern.play === 'function') {
    const result = pattern.play();
    if (typeof result === 'function') {
        stopPlayback = result;
    }
    playbackState.isPlaying = true;
}
```

### 问题4：停止函数处理不当

**文件**: `src/lib/strudel/engine.ts`

**问题**：没有正确处理play()方法返回的停止函数，导致无法干净地停止播放

```typescript
// 问题代码
export function stop(): void {
    if (currentScheduler) {
        currentScheduler.stop();
    }
    playbackState.isPlaying = false;
}
```

**修复**：正确捕获和调用play()返回的停止函数，并使用hush()作为备选

```typescript
// 修复代码
let stopPlayback: (() => void) | null = null;

export function stop(): void {
    if (stopPlayback) {
        stopPlayback();
        stopPlayback = null;
    }
    
    try {
        strudelHush();
    } catch (e) {
        console.warn('[Strudel] hush() error:', e);
    }
}
```

### 问题5：模式验证逻辑错误

**文件**: `src/lib/strudel/engine.ts`

**问题**：evaluate结果的验证逻辑不正确，没有使用reify确保模式具有所有必要方法

```typescript
// 问题代码
const result: any = (evalResult as any)?.pattern || evalResult;

if (!result || (!result._Pattern && typeof result.query !== 'function')) {
    throw new Error('Code did not produce a valid pattern');
}
```

**修复**：使用reify确保模式对象具有完整的方法集合

```typescript
// 修复代码
const pattern = reify(result);

console.log('[Strudel] pattern methods:', {
    hasScheduler: typeof pattern.scheduler === 'function',
    hasWithCps: typeof pattern.withCps === 'function',
    hasQuery: typeof pattern.query === 'function',
});
```

## 复现步骤

1. 打开Live Coding界面
2. 输入基本的Strudel代码（如：`sound("bd hh").cpm(120)`）
3. 尝试播放音频
4. 观察：
   - 代码评估失败（全局函数未定义）
   - 音频无法播放（AudioContext补丁问题）
   - 停止按钮无效（停止函数缺失）
   - 可视化功能不工作

## 修复方案

### 1. 简化音频引擎架构

移除复杂的AudioContext补丁机制，使用Strudel框架的标准初始化和播放流程：

```typescript
// 直接导入必要模块
import { initStrudel, evaluate as strudelEvaluate, hush as strudelHush } from '@strudel/web';

// 使用标准初始化
await initStrudel();
const audioContext = getAudioContext();
```

### 2. 正确处理播放生命周期

使用Strudel模式的内置播放机制，正确处理播放和停止：

```typescript
// 播放：使用模式内置方法
const result = pattern.play();
if (typeof result === 'function') {
    stopPlayback = result; // 保存停止函数
}

// 停止：调用保存的停止函数
if (stopPlayback) {
    stopPlayback();
}
strudelHush(); // 备选清理
```

### 3. 延迟实现可视化功能

将音频可视化功能与播放功能分离，优先确保播放功能正常：

```typescript
// 创建分析器用于未来的可视化（不连接到音频链）
const analyser = audioContext.createAnalyser();
analyser.fftSize = 256;
// 注意：暂不连接到音频流，避免干扰播放
```

## 引起事故的原因

| 问题 | 根因 |
|------|------|
| 架构设计过度复杂 | 试图同时实现播放和可视化导致功能冲突 |
| 对Strudel框架理解不足 | 没有按照框架推荐的方式进行集成 |
| 缺乏渐进式开发 | 没有先确保基本功能再添加高级特性 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `5613013` | 添加@strudel/web包和正确的全局函数注册 |
| `b26005c` | 使用reify确保模式对象完整性 |
| `e41d856` | 简化引擎，使用模式内置播放方法 |
| `4ff5122` | 正确捕获和处理停止函数 |
| `8771738` | 直接导入hush函数避免全局访问问题 |
| `d218379` | **关键修复**：回退到最简可工作版本 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能完全不可用** | 严重 | Live Coding音频播放完全失效 |
| **代码评估失败** | 严重 | 全局函数缺失导致所有Strudel代码无法运行 |
| **资源泄漏** | 高 | 音频播放无法正确停止 |
| **用户体验极差** | 高 | 核心功能不工作，用户无法正常使用 |

## 经验教训

### 1. 遵循框架设计理念

Strudel框架有其既定的音频处理和播放机制，不应该试图通过补丁或替换核心组件来实现功能。应该：
- 使用框架提供的标准API
- 遵循官方文档和最佳实践
- 在需要定制时寻找框架支持的扩展点

**行动项**: 建立第三方框架集成规范，要求先实现最小可工作版本。

### 2. 渐进式功能开发

不应该同时实现多个复杂功能（播放+可视化+调度），应该采用渐进式开发：
- 首先实现基本播放功能
- 验证功能正常后再添加可视化
- 每个功能独立测试和验证

**行动项**: 制定功能开发优先级规范，核心功能优先。

### 3. 正确处理外部依赖的生命周期

对于如Strudel这样的音频框架，需要正确理解和处理：
- 初始化顺序
- 资源管理（AudioContext、调度器等）
- 清理和释放机制

**行动项**: 为音频和媒体相关功能建立专门的测试和集成指南。

## 预防措施

### 短期

- [ ] 添加Strudel集成的单元测试和集成测试
- [ ] 建立Live Coding功能的回归测试套件
- [ ] 创建音频功能的手动测试清单

### 长期

- [ ] 设计可插拔的音频可视化架构，与播放功能解耦
- [ ] 建立第三方音频框架集成的标准化流程
- [ ] 实现更健壮的错误处理和降级机制

## 架构建议

### 推荐的音频引擎架构

```
Strudel引擎
    │
    ├─ 基础播放 (优先级1)
    │       │
    │       ├─ initStrudel()
    │       ├─ pattern.play()
    │       └─ hush()
    │
    ├─ 音频可视化 (优先级2)
    │       │
    │       ├─ 独立的AnalyserNode
    │       └─ 可选的音频监听
    │
    └─ 高级功能 (优先级3)
            │
            ├─ 自定义效果
            └─ 录音功能
```

## 相关文档

- `src/lib/strudel/engine.ts` - 主要引擎实现
- `src/types/strudel.d.ts` - TypeScript类型声明
- `package.json` - 依赖管理和Strudel包版本
- `pnpm-lock.yaml` - 锁定的依赖版本