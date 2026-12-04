# Postmortem: 触觉棘轮与时间线交互修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-200 |
| **严重级别** | P2 - 中等 (用户体验 / 功能缺陷) |
| **影响范围** | 使用 macOS Force Touch 触控板且启用时间线导航条触觉反馈的用户；外接 Magic Trackpad 2 及多触控设备用户受影响更明显 |
| **发生时间** | 2026-08-22 04:05 ~ 2026-08-22 04:53 (+0800) |
| **持续时间** | 约 48 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

2026-08-22 凌晨，用户反馈时间线导航条交互存在三类问题：

1. **视觉高亮滞后**：指针在导航条上快速扫过 marker 时，高亮不会立即跟随指针，必须停住约 90ms 后才有反馈，用户感觉"扫动是死的"。
2. **触觉震动发错设备**：在有内置触控板 + 外接 Magic Trackpad 的 Mac 上，震动总是发到内置触控板。用户手放在外接触控板上却完全感觉不到触觉反馈，而无人触碰的内置触控板却在震。
3. **快速扫动时触觉反馈失真**：固定触觉序列在 marker 快速连续触发时会重叠、模糊，甚至因 Taptic Engine 约 30 pulses/s 的饱和限制而丢失，无法呈现高质量机械棘轮手感。

虽然整体严重级别为 P2，但这些问题直接破坏了时间线导航条的核心交互体验，尤其影响依赖触觉反馈进行快速定位的用户。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-22 04:05:06 | 修复时间线高亮即时跟随指针，解耦视觉高亮与卡片重定位 | `24d940aa` |
| 2026-08-22 04:46:22 | 修复触觉执行器仅驱动第一个多点触控设备的问题 | `d5af351f` |
| 2026-08-22 04:53:08 | 引入 EDC 机械棘轮，根据扫动速度自适应合成触觉序列 | `89cdc393` |

> 注：上述顺序按实际提交时间排列。`89cdc393` 虽然是 `feat` 提交，但在本事故中被视为最终修复方案的一部分。

## 根因分析

### 核心问题：时间线导航条的视觉状态、触觉执行器设备枚举、触觉序列合成均存在设计缺陷

### 问题 1: 视觉高亮与卡片重定位错误复用 `hoveredIndex` 和 dwell 门控

**文件**: `src/components/ConversationTimeline.tsx`

**问题**：v6 引入的 90ms dwell 门控，本意是防止卡片在指针快速滑过时跟随重定位。但同一个 `hoveredIndex` 状态同时驱动了卡片重定位和 marker 高亮。dwell 门控把 marker 高亮也一并延迟，导致扫动导航条时视觉反馈滞后——用户快速扫过 marker，什么反应都没有，指针停下来后高亮才出现。

```typescript
// 问题代码：只有一个 hoveredIndex 状态，高亮和卡片重定位共用
const [hoveredIndex, setHoveredIndex] = useState<number | null>(null);

// mousemove 中，dwell 门控同样作用于视觉高亮
if (idx === hoveredIndex) {
    cancelPendingRetarget();
    return;
}
if (e.clientX - rect.left < 14) {
    cancelPendingRetarget();
    return;
}

// 渲染时，高亮完全由 hoveredIndex 或 activeIndex 决定
const isActive = index === activeIndex;
const width = isActive || isCurrent ? baseWidth : baseWidth * 0.55;
```

**修复**：新增独立的 `pointerIndex` 状态，每次 `mousemove` 都即时更新并驱动 marker 视觉强调；卡片重定位继续使用 dwell 门控的 `hoveredIndex`。同时处理了左侧 departure lane，避免指针从卡片外溢时高亮被错误带走。marker 过渡动画也从 200ms 收紧到 150ms。

```typescript
// 修复代码：增加即时视觉高亮状态 pointerIndex
const [hoveredIndex, setHoveredIndex] = useState<number | null>(null);
const [pointerIndex, setPointerIndex] = useState<number | null>(null);

// mousemove 中即时更新 pointerIndex，仅 departure lane 不更新
const inDepartureLane = isHovered && hoveredIndex !== null && e.clientX - rect.left < 14;
if (!inDepartureLane) {
    setPointerIndex(idx);
}
if (!isHovered || hoveredIndex === null) {
    cancelPendingRetarget();
    setHoveredIndex(idx);
    return;
}
if (idx === hoveredIndex || inDepartureLane) {
    cancelPendingRetarget();
    return;
}

// 渲染时，高亮优先响应 pointerIndex
const isUnderPointer = index === pointerIndex;
const width = isActive || isUnderPointer || isCurrent ? baseWidth : baseWidth * 0.55;

// 进入卡片时，将 pointerIndex 吸附回当前卡片 marker
onMouseEnter={() => {
    cancelPendingRetarget();
    setPointerIndex(activeIndex);
    open();
}}
```

### 问题 2: 触觉执行器只打开第一个多点触控设备，震动发送到错误硬件

**文件**: `haptictool/src/main.swift`

**问题**：`PrivateActuator` 从 IORegistry 枚举 `AppleMultitouchDevice`，但只保留第一个成功 open 的设备。带内置触控板 + 外接 Magic Trackpad 的机器上，第一个设备通常是内置触控板，导致所有触觉脉冲都打到无人触碰的内置触控板上。之前使用 `NSHapticFeedbackManager` (v1) 会自动路由到活动设备，掩盖了这个问题；改为私有 actuator 后问题暴露。

```swift
// 问题代码：只打开第一个成功的设备
private let actuator: CFTypeRef

var deviceIDs: [UInt64] = []
...
for deviceID in deviceIDs {
    guard let candidate = create(deviceID)?.takeRetainedValue() else { continue }
    if open(candidate) == 0 {
        self.actuator = candidate
        self.actuateFn = actuate
        return  // 找到第一个就返回
    }
}
return nil

func tick(_ actuationID: Int32) -> Bool {
    return actuateFn(actuator, actuationID, 0, 0, 0) == 0
}
```

**修复**：改为枚举并打开所有设备，每次脉冲对所有 actuator 执行。ready 行输出设备产品名，便于诊断；新增 `raw:N` 命令用于直接触发指定 actuation ID 进行调优探查。

```swift
// 修复代码：打开所有多点触控设备，脉冲广播到所有设备
private let actuators: [(product: String, ref: CFTypeRef)]

var devices: [(product: String, id: UInt64)] = []
...
let product = IORegistryEntryCreateCFProperty(service, "Product" as CFString, ...) as? String ?? "unknown"
devices.append((product, prop.uint64Value))

var opened: [(product: String, ref: CFTypeRef)] = []
for device in devices {
    guard let candidate = create(device.id)?.takeRetainedValue() else { continue }
    if open(candidate) == 0 {
        opened.append((device.product, candidate))
    }
}
if opened.isEmpty { return nil }
self.actuators = opened
self.actuateFn = actuate

func tick(_ actuationID: Int32) -> Bool {
    var ok = false
    for actuator in actuators where actuateFn(actuator.ref, actuationID, 0, 0, 0) == 0 {
        ok = true
    }
    return ok
}
```

### 问题 3: 静态触觉序列无法适应扫动速度，快速触发时糊成一片

**文件**: `src/lib/haptics.ts`, `src/components/ConversationTimeline.tsx`

**问题**：原有触觉样式（single/double/engage/triple/soft）对每次 marker crossing 使用固定序列。但真实的机械棘轮（以及 Apple Digital Crown）会随转动速度改变 detent：慢速时刻意深咬合，快速时变成细密轻齿，末端有硬挡块。固定多脉冲序列在 crossing 比序列长度更快时会被下一个 crossing 打断/重叠，Taptic Engine 在约 30 pulses/s 以上会饱和，导致触觉反馈变成模糊震动或直接丢失。

```typescript
// 问题代码：每个 crossing 只使用一个预合成静态序列
const hapticSequence = useMemo(() => {
    if (hapticPrefs?.enabled === false) return null;
    return composeHapticSequence(hapticPrefs?.style ?? HAPTIC_DEFAULTS.style, hapticPrefs?.strength ?? HAPTIC_DEFAULTS.strength);
}, [hapticPrefs]);

// mousemove 中每次都 fire 同一序列
if (lastHapticIndexRef.current !== idx) {
    lastHapticIndexRef.current = idx;
    if (hapticSequence) fireHaptic(hapticSequence);
}
```

**修复**：新增 `edc` 样式（默认），每次 crossing 根据毫秒级 `dtMs` 和是否端部 stop，动态合成触觉序列：

- 慢速（>150ms/crossing）：完整两段式咬合 `弱,25,强`
- 中速：单次干脆齿感
- 快速（<45ms）：自动降低一档强度
- 极快（<22ms）：直接丢弃该 detent，保障 Taptic Engine 不饱和
- 首尾 marker：端部 knock + 小回弹

```typescript
// 修复代码：EDC 根据 crossing 速度合成不同触觉序列
const hapticStyle = hapticPrefs?.style ?? HAPTIC_DEFAULTS.style;
const hapticSequence = useMemo(() => {
    if (!hapticsEnabled || hapticStyle === 'edc') return null;
    return composeHapticSequence(hapticStyle, hapticStrength);
}, [hapticsEnabled, hapticStyle, hapticStrength]);

const lastCrossAtRef = useRef(0);

if (lastHapticIndexRef.current !== idx) {
    lastHapticIndexRef.current = idx;
    if (hapticsEnabled && hapticStyle === 'edc') {
        const now = performance.now();
        const dtMs = lastCrossAtRef.current > 0 ? now - lastCrossAtRef.current : Infinity;
        lastCrossAtRef.current = now;
        const seq = composeEdcCrossing(hapticStrength, { dtMs, isEndStop: idx === 0 || idx === turns.length - 1 });
        if (seq) fireHaptic(seq);
    } else if (hapticSequence) {
        fireHaptic(hapticSequence);
    }
}
```

```typescript
// 新增 EDC 合成函数
const EDC_DROP_MS = 22;
const EDC_FAST_MS = 45;
const EDC_SLOW_MS = 150;

export interface EdcCrossing {
    dtMs: number;
    isEndStop: boolean;
}

export function composeEdcCrossing(strength: HapticStrength, crossing: EdcCrossing): string | null {
    if (crossing.isEndStop) {
        return `${strength},40,${stepDown(strength)}`;
    }
    if (crossing.dtMs < EDC_DROP_MS) return null;
    if (crossing.dtMs < EDC_FAST_MS) return stepDown(strength);
    if (crossing.dtMs < EDC_SLOW_MS) return strength;
    return `${stepDown(strength)},25,${strength}`;
}
```

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| v6 dwell 门控引入 | 视觉高亮与卡片重定位共用 `hoveredIndex`，未做交互需求分离 |
| `PrivateActuator` 初始实现 | 设备枚举只打开第一个成功设备 |
| 旧静态触觉序列 | 固定序列未考虑扫动速度与 Taptic Engine 饱和限制 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `24d940aa` | 修复时间线导航条高亮即时跟随指针，解耦视觉高亮与卡片重定位，marker 过渡 200ms → 150ms |
| `d5af351f` | 修复触觉执行器仅驱动第一个多点触控设备，改为枚举并驱动所有设备，新增 `raw:N` 调优命令 |
| `89cdc393` | 引入 EDC 机械棘轮，根据 crossing 速度自适应合成触觉序列，默认样式改为 `edc` |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **触觉反馈发错设备** | 高 | 多触控设备环境下，震动发到无人触碰的内置触控板，外接 Magic Trackpad 下用户完全无感 |
| **视觉反馈滞后** | 中 | 快速扫过 marker 时，高亮延迟 90ms，用户感觉导航条"死"了，无法及时定位 |
| **快速触觉反馈失真** | 中 | 固定序列在快速扫动下重叠、糊化；Taptic Engine 饱和导致 detent 丢失，失去机械棘轮手感 |
| **默认触觉风格变化** | 低 | 默认触觉 style 从 `single` 变为 `edc`，部分依赖旧默认行为的用户需要重新调整设置（但所有旧样式仍保留） |

## 经验教训

### 1. 不同响应需求的状态不应复用同一个门控

视觉高亮需要即时响应，而卡片重定位需要 dwell 防抖。把两者都挂在 `hoveredIndex` 上，导致一个交互需求的延迟策略污染了另一个。应该为不同响应需求建模为独立状态，并明确各自的更新和门控策略。

**行动项**: 对时间线交互状态进行一次设计评审，分离 `pointerIndex`、`hoveredIndex`、`activeIndex` 的职责，并添加交互测试验证快速扫动和停留两种场景。

### 2. 硬件枚举必须假设多设备环境

现代 Mac 经常同时连接内置触控板和 Magic Trackpad。最初的 `PrivateActuator` 用"第一个成功 open 的设备"作为唯一执行器，违反了"多设备共存"的基本假设。设备枚举和驱动逻辑必须面对多设备，并把设备清单输出到日志/ready 行，方便排查。

**行动项**: 为 `haptictool` 添加设备枚举与广播的测试；在 CI 中增加多设备模拟环境；在 ready 输出中保留设备产品名。

### 3. 触觉交互设计必须考虑硬件饱和与人类感知

Taptic Engine 有约 30 pulses/s 的饱和限制，多脉冲触觉序列并不是越复杂越好。连续交互（如扫过 marker）需要根据速度改变强度和密度，否则会出现反馈糊化。真实机械装置的触感体验可以作为设计基线。

**行动项**: 建立触觉反馈设计规范，明确不同速度/场景下的序列合成策略；为 `composeEdcCrossing` 添加单元测试覆盖阈值和端部场景。

## 预防措施

### 短期

- [ ] 为 `composeEdcCrossing` 增加单元测试，覆盖 `dtMs` 阈值（22ms、45ms、150ms）和 `isEndStop` 场景
- [ ] 为 `haptictool` 增加多设备枚举测试和 `raw:N` 命令测试
- [ ] 为 `ConversationTimeline` 增加交互测试，验证 25ms/step 扫动高亮逐格更新，且卡片不重定位
- [ ] 在 CI 中增加多触控设备模拟，确保所有设备都能收到触觉脉冲

### 长期

- [ ] 重构时间线状态管理，明确视觉反馈、卡片重定位、选择状态三者的状态机边界
- [ ] 建立触觉反馈模式库与设计评审流程，避免固定序列在连续交互中造成饱和
- [ ] 对 macOS Haptics 的底层方案进行统一抽象，支持私有 actuator 与 `NSHapticFeedbackManager` 的自动路由切换，兼顾设备路由和调优能力
- [ ] 增加 E2E 测试覆盖时间线扫动、停留、进出卡片、多设备触觉场景

## 相关文档

- `src/components/ConversationTimeline.tsx` - 时间线导航条，视觉高亮与卡片重定位解耦
- `src/lib/haptics.ts` - 触觉序列合成，新增 EDC 速度自适应棘轮
- `haptictool/src/main.swift` - macOS 私有触觉执行器，多设备枚举与广播
- `src/services/settingsApiService.ts` - 默认触觉样式从 `single` 改为 `edc`
- `src/types/index.ts` - 触觉样式类型定义更新
- `src/locales/en.json` / `ja.json` / `zh.json` - EDC 样式的本地化文案