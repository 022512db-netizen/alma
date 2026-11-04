# Postmortem: Alma 形象显示异常

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-332 |
| **严重级别** | P3 - 一般 (视觉/UI 缺陷, 不涉及数据安全) |
| **影响范围** | iOS 原生端使用 Alma 聊天列表及 Mascot 形象页面的用户；浅色主题下聊天列表卡片视觉异常，以及 Alma 加载期间收到 mood 时形象消失 |
| **发生时间** | 2026-11-05 01:34:57 ~ 01:55:29 (+0800) |
| **持续时间** | 约 21 分钟（两个修复提交之间的窗口；实际问题可能自 `4085f8dc` 后已存在） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故包含两个独立的、同属 Alma 形象展示链路的视觉缺陷：

1. **聊天列表中的 Alma 卡片呈现“脏污”外观**。在 iOS 浅色主题下，Alma 聊天列表卡片使用近乎白色的毛玻璃材质，边缘在白色列表背景上几乎不可见；唯一能区分卡片边界的是紧密、浓重的灰色阴影。该阴影被列表 cell 裁切后形成灰色光晕，使卡片看起来像一块被抹脏的区域。

2. **Alma 加载期间收到 mood 时，形象完全消失**。此前某次修改（`4085f8dc`）使 App 在页面加载完成时会重复当前 mood。当 mood 在 Mascot 脚本尚未完成初始化时到达，页面顶部过早调用 `setMood`，触碰了尚未初始化的 `talk`/`LINES` 词法绑定，抛出 JavaScript `ReferenceError`，导致脚本整体停止执行，最终只绘制出一个空圆盘。

这两个问题均为视觉/UI 层缺陷，不影响消息发送、线程进入等核心功能，但会影响用户对 Alma 形象状态的感知和整体视觉质感。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-05 01:34:57 | 修复 Alma 加载期间收到 mood 时脚本抛错、形象消失的问题 | `e175d81b` |
| 2026-11-05 01:55:29 | 修复 Alma 聊天列表卡片毛玻璃+阴影导致的脏污外观 | `f3377db9` |

## 根因分析

### 问题 1: 聊天列表卡片误用悬浮毛玻璃材质与紧密阴影，被 cell 裁切成灰带

**文件**: `ios-native/Alma/Threads/ThreadsView.swift`, `ios-native/Alma/Design/Theme.swift`

**问题**：

`PersonalEntryRow` 使用了 `.personalGlass(shape, shadow: false)`。该毛玻璃材质原本用于在页面上悬浮的卡片，但在白色聊天列表背景上，毛玻璃接近纯白，边缘几乎不可见。代码随后又通过两层 `.shadow` 强行制造立体感，结果阴影成为唯一视觉边界，且阴影紧密、浓重，被 cell 裁切后形成灰色 halo/污渍。

```swift
// 问题代码
.personalGlass(shape, shadow: false)
.shadow(color: Theme.Personal.shadowNear, radius: 1, y: 1)
.shadow(color: Theme.Personal.shadow, radius: 5, y: 3)
```

**修复**：

引入专用于聊天列表入口卡片的 `entryCard` 设计 token：浅色模式为纯白实卡，深色模式为更亮一步的颜色；使用 0.5pt hairline 描边明确边缘，并用“近阴影 + 柔和阴影”的搭配控制层级。所有阴影都被限制在 row insets（6 over, 12 under）内，避免被 cell 裁切成灰带。

```swift
// 修复代码
.background {
    shape.fill(Theme.Personal.entryCard)
        .overlay { shape.strokeBorder(Theme.Personal.entryEdge, lineWidth: 0.5) }
        .shadow(color: Theme.Personal.entryShadowNear, radius: 1, y: 0.5)
        .shadow(color: Theme.Personal.entryShadow, radius: 6, y: 3)
}
```

同时新增 `Theme.Personal` 下的颜色 token：

```swift
static let entryCard = dynA(0xFFFFFF, 1, 0xFFFFFF, 0.06)
static let entryEdge = dynA(0x1F2D46, 0.09, 0xFFFFFF, 0.09)
static let entryShadowNear = dynA(0x1F2D46, 0.06, 0x000000, 0)
static let entryShadow = dynA(0x1F2D46, 0.07, 0x000000, 0.25)
```

### 问题 2: Mascot 页面在依赖声明前消费 `window.__mood`，触发 TDZ

**文件**: `ios-native/Mascot/index.html`

**问题**：

自 `4085f8dc` 后，App 会在页面加载完成时重放当前 mood。但 Mascot 脚本在顶部仍处于模块脚本初始化阶段时就执行：

```javascript
// 问题代码：位于依赖声明之前
if (window.__mood) setMood(window.__mood);
```

而 `setMood(m)` 在处理 `'speak'` mood 时会给 `talk` 赋值：

```javascript
function setMood(m) {
  // ...
  if (m === 'speak' && !embed) {
    talk = { text: LINES[Math.floor(Math.random() * LINES.length)], i: 0, t: now() };
  }
}
```

在 JavaScript 的词法绑定顺序中，`talk` 和 `LINES` 尚未初始化时就访问会落入暂时性死区（Temporal Dead Zone），抛出 `Cannot access 'talk' before initialization`。该异常直接终止脚本执行，导致 Alma 只绘制空圆盘。

**修复**：

将 `window.__mood` 的消费逻辑移动到 `setMood` 函数声明和 moods 点击监听器之后，确保 `setMood` 触碰到的所有依赖（`talk`、`LINES`）已经完成声明和初始化后再执行。

```javascript
function setMood(m) {
  // ...
  if (m === 'speak' && !embed) {
    talk = { text: LINES[Math.floor(Math.random() * LINES.length)], i: 0, t: now() };
  }
}

document.getElementById('moods').addEventListener('click', e => {
  const m = e.target.closest('button')?.dataset.mood;
  if (m) setMood(m);
});

// A mood the app sent while her art was loading; only now is everything
// setMood touches (talk, LINES) declared.
if (window.__mood) setMood(window.__mood);
```

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 初始聊天列表卡片实现 | 复用页面级毛玻璃+阴影组合，未考虑列表 cell 的裁切上下文 |
| 关联 `4085f8dc` 后的 mood 重放逻辑 | 在 Mascot 脚本依赖声明前过早消费 `window.__mood`，触发 TDZ |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `e175d81b` | fix(ios): Alma's face no longer vanishes when a mood arrives while she loads |
| `f3377db9` | fix(ios): Alma's card on the chat list is clean instead of smudged |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉质量** | 中 | Alma 聊天列表卡片在浅色模式下出现灰脏光晕，边缘模糊，像一块污渍 |
| **形象不可用** | 高 | Alma 加载期间收到 mood 时，Mascot 脚本崩溃，脸部/身体不显示，只剩空圆盘 |
| **用户困惑** | 中 | 用户无法通过 Alma 形象获得状态/情绪反馈，聊天列表卡片视觉层级差 |
| **品牌体验** | 低 | Alma 卡片视觉质感不够精细，影响整体 UI 精致度 |

## 经验教训

### 1. 列表内卡片不能直接复用悬浮毛玻璃材质

不同容器对材质、阴影和裁切约束不同。面向页面悬浮的物品与嵌在 cell 中的卡片的视觉需求不同：毛玻璃在白色列表上丢失边缘，阴影也会被 cell 裁成灰带。应为特定上下文建立专门 design token，而不是复用全局材质。

**行动项**: 为列表内卡片建立独立 design token；在浅色/深色模式下增加视觉回归快照。

### 2. 脚本初始化的副作用必须放在依赖声明之后

JavaScript 的 `let`/`const` 词法绑定存在暂时性死区。如果在声明前调用依赖这些绑定的函数，会导致运行时报错并中断整个脚本执行。尤其要避免在模块顶层过早消费外部传入状态。

**行动项**: 引入 no-use-before-define 等 lint 规则；梳理所有 `window.__*` 状态消费位置，确保在依赖声明后执行。

### 3. WebView 与原生交互需要 ready 信号或消息队列

App 在页面加载时发送 `window.__mood`，但 Mascot 脚本可能尚未准备好接收。这类跨端异步消息如果缺乏 ready 协商，很容易触发初始化竞态。

**行动项**: 为 Mascot 页面增加显式 ready 信号；在 ready 前收到的 mood 先入队，ready 后再消费。

## 预防措施

### 短期

- [ ] 为 iOS 聊天列表卡片增加浅色/深色模式的视觉回归测试
- [ ] 增加 WebKit 自动化测试，覆盖“Alma 加载期间设置 mood”的场景，确保不抛 TDZ 错误
- [ ] 在 Mascot 脚本初始化失败时增加错误上报，避免静默空白

### 长期

- [ ] 建立列表内卡片、悬浮卡片等不同容器下的 design token 与 shadow 规范
- [ ] 在 Mascot 页面实现 mood 消息队列，等待脚本 ready 后消费
- [ ] 将 iOS UI 视觉测试集成到 CI，覆盖聊天列表、Mascot 加载竞态等场景

## 相关文档

- `ios-native/Alma/Design/Theme.swift` - 新增 `entryCard`、`entryEdge`、`entryShadowNear`、`entryShadow` 设计 token
- `ios-native/Alma/Threads/ThreadsView.swift` - 修改 `PersonalEntryRow` 卡片背景、描边与阴影渲染
- `ios-native/Mascot/index.html` - 调整 `window.__mood` 的消费时机，避免暂时性死区错误