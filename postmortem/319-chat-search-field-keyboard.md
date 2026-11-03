# Postmortem: 聊天列表搜索栏位置与键盘收起

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-319 |
| **严重级别** | P3 - 一般（可用性问题） |
| **影响范围** | iOS/iPadOS 客户端“聊天线程列表搜索”功能；特别是 iPad 浮动键盘、分离键盘、部分第三方键盘、外接硬件键盘用户；所有 iOS 用户均受搜索栏底部视觉位置影响 |
| **发生时间** | 2026-11-04（修复提交时间；缺陷随此前版本发布） |
| **持续时间** | 约 4 分钟（两个修复提交间隔）；实际缺陷存续时间更早，无法仅从修复提交准确推算 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故发生在 iOS 原生聊天列表搜索栏 `ListSearch` 中。该搜索栏通过 `.safeAreaInset(edge: .bottom, spacing: 0)` 固定在聊天列表底部。

第一个问题是键盘无法主动收起。搜索输入框聚焦后，旧实现只提供了 `.submitLabel(.search)`、自动纠错和首字母大写设置，但没有提供任何明确的收起键盘路径。普通 iPhone 键盘可以依赖系统键盘自带的收起键，但在 iPad 浮动键盘、iPad 分离键盘以及部分第三方键盘上，系统并不提供隐藏键。此时搜索框一旦聚焦，键盘就会持续遮挡聊天列表，用户即使滚动列表、点击搜索结果、按搜索键或按硬件 Esc 键，也无法关闭键盘。

第二个问题是搜索栏底部视觉位置与系统底部安全区不协调。旧实现使用固定 `.padding(.bottom, 8)`，并且没有读取窗口级底部安全区。由于聊天列表会滚动到 home indicator band 底部，列表自身的几何信息无法正确反映窗口底部安全区。键盘未弹出时，搜索栏的位置与系统底部栏不一致，需要根据窗口底部安全区动态调整，使其在非编辑状态下略微沉入 home indicator band，从而与 iOS 系统底部控件视觉对齐。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-04 03:00:39 +0800 | 修复列表搜索栏键盘无法收起的问题 | `d525cf24` |
| 2026-11-04 03:04:54 +0800 | 修复聊天列表搜索栏位于 home indicator band 下方过低/视觉位置问题 | `c6454666` |

## 根因分析

### 问题 1: 搜索框聚焦后缺少键盘收起路径

**文件**: `ios-native/Alma/Threads/ThreadsView.swift`

**问题**：`ListSearch` 只关注输入内容本身，没有设计键盘的主动收起逻辑。搜索框使用了 `.focused($focused)`，但没有任何地方将 `focused` 设置为 `false`。旧实现没有 `.scrollDismissesKeyboard`、没有列表级点击手势、没有 `onSubmit`、没有 `onKeyPress(.escape)`，也没有独立的隐藏键盘按钮。对于没有系统隐藏键的 iPad 浮动/分离键盘和部分第三方键盘，用户无法通过正常交互释放焦点，键盘永久停留。

```swift
// 问题代码
content.safeAreaInset(edge: .bottom, spacing: 0) {
    HStack(spacing: 8) {
        Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
        TextField("Search", text: $query)
            .focused($focused)
            .submitLabel(.search)
            .autocorrectionDisabled()
            .textInputAutocapitalization(.never)
        if !query.isEmpty {
            Button {
                query = ""
            } label: {
                Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Clear Search")
        }
    }
    .padding(.horizontal, 14)
    .frame(height: 44)
    .contentShape(Capsule())
    .onTapGesture { focused = true }
    .floatingChrome(Capsule(), interactive: false)
    .padding(.horizontal, 16)
    .padding(.top, 8)
    .padding(.bottom, 8)
}
```

**修复**：通过多条路径确保键盘可以被收起：

- 添加 `.scrollDismissesKeyboard(.immediately)`，滚动列表立即收起键盘。
- 添加 `simultaneousGesture`，点击搜索结果或列表其他区域时设置 `focused = false`。
- 添加 `.onSubmit { focused = false }`，按搜索键后收起键盘。
- 添加 `.onKeyPress(.escape)`，支持硬件键盘 Esc 键。
- 当 `focused` 为真时，在搜索栏旁显示一个独立的“隐藏键盘”按钮，提升可发现性和无障碍性。

```swift
// 修复代码
content
    .scrollDismissesKeyboard(.immediately)
    .simultaneousGesture(TapGesture().onEnded { if focused { focused = false } })
    .safeAreaInset(edge: .bottom, spacing: 0) {
        HStack(spacing: 10) {
            field
            if focused {
                Button {
                    focused = false
                } label: {
                    Image(systemName: "keyboard.chevron.compact.down")
                        .font(.system(size: 17, weight: .medium))
                        .foregroundStyle(.primary)
                        .frame(width: 44, height: 44)
                        .contentShape(Circle())
                }
                .buttonStyle(.plain)
                .floatingChrome(Circle())
                .accessibilityLabel("Hide Keyboard")
                .transition(.scale(scale: 0.6).combined(with: .opacity))
            }
        }
        .animation(Motion.snappy, value: focused)
        .padding(.horizontal, 16)
        .padding(.top, 8)
        .padding(.bottom, 8)
    }

// field
TextField("Search", text: $query)
    .focused($focused)
    .submitLabel(.search)
    .autocorrectionDisabled()
    .textInputAutocapitalization(.never)
    .onSubmit { focused = false }
    .onKeyPress(.escape) {
        focused = false
        return .handled
    }
```

### 问题 2: 底部定位未感知窗口底部安全区，导致搜索栏视觉位置不协调

**文件**: `ios-native/Alma/Threads/ThreadsView.swift`

**问题**：`ListSearch` 底部使用固定 `.padding(.bottom, 8)`，未读取窗口级底部安全区。由于列表内容会滚动到 home indicator band 下方，列表自身的几何信息无法正确反映窗口安全区。键盘未弹出时，搜索栏会完整地浮在安全区加固定间距上方，与 iOS 系统底部栏视觉位置不一致。

```swift
// 问题代码（第二个提交前）
...
.animation(Motion.snappy, value: focused)
.padding(.horizontal, 16)
.padding(.top, 8)
.padding(.bottom, 8)
// 未获取窗口安全区，底部位置固定
```

**修复**：新增 `@State bottomSafe` 和计算量 `sink`，通过 `WindowBottomInset` 这个 `UIViewRepresentable` 从窗口实际读取底部安全区。键盘弹出时 `sink` 为 0，键盘收起时根据 home indicator band 高度最多下沉 18pt，从而使搜索栏与系统底部栏视觉对齐。

```swift
// 修复代码
@State private var bottomSafe: CGFloat = 0

private var sink: CGFloat { focused ? 0 : min(18, max(0, bottomSafe - 8)) }

...
.animation(Motion.snappy, value: focused)
.padding(.horizontal, 16)
.padding(.top, 8)
.padding(.bottom, 8 - sink)
.animation(Motion.snappy, value: sink)
...
.background { WindowBottomInset(inset: $bottomSafe) }

private struct WindowBottomInset: UIViewRepresentable {
    @Binding var inset: CGFloat

    func makeUIView(context: Context) -> Probe {
        let probe = Probe()
        probe.isUserInteractionEnabled = false
        updateUIView(probe, context: context)
        return probe
    }

    func updateUIView(_ probe: Probe, context: Context) {
        probe.report = { value in if inset != value { inset = value } }
    }

    final class Probe: UIView {
        var report: ((CGFloat) -> Void)?
        override func didMoveToWindow() { super.didMoveToWindow(); send() }
        override func safeAreaInsetsDidChange() { super.safeAreaInsetsDidChange(); send() }
        override func layoutSubviews() { super.layoutSubviews(); send() }
        private func send() {
            guard let value = window?.safeAreaInsets.bottom else { return }
            DispatchQueue.main.async { [weak self] in self?.report?(value) }
        }
    }
}
```

## 复现步骤

1. 在 iPad 上打开应用，进入聊天线程列表。
2. 将 iPad 键盘切换为“浮动键盘”或“分离键盘”。
3. 点击底部搜索栏并聚焦。
4. 尝试滚动聊天列表、点击搜索结果、按搜索键或按硬件 Esc 键。
5. 修复前：键盘保持显示，无法收起；修复后：以上任一方式均可收起键盘。
6. 键盘收起后，观察搜索栏底部与 home indicator band 区域之间的视觉距离。修复前位置不协调，修复后根据设备安全区动态靠近系统底部栏。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `d525cf24` | fix(ios): the list's search field can let go of the keyboard |
| `c6454666` | fix(ios): the chats list's search field sits lower, part way into the home indicator's band |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **键盘无法收起** | 高 | iPad 浮动/分离键盘及部分第三方键盘无系统隐藏键，搜索后键盘持续遮挡列表 |
| **交互中断** | 中 | 点击搜索结果或滚动列表后焦点不释放，用户需要额外操作才能继续浏览 |
| **硬件 Esc / 搜索键不可用** | 中 | 外接键盘用户无法通过 Esc 或搜索键关闭键盘 |
| **视觉位置问题** | 低 | 搜索栏底部位置未与 home indicator band 协调，视觉上与系统底部控件不一致 |
| **无障碍可发现性不足** | 中 | 没有显式“隐藏键盘”按钮，VoiceOver 和键盘收起操作难以发现 |

## 经验教训

### 1. 文本输入焦点必须提供主动收起路径

键盘收起不能只依赖系统键盘自带收起键。对于 iPad 浮动/分离键盘、第三方键盘或外接键盘，必须提供多个明确、可发现的收起路径。`TextField` 聚焦后需要配置 `onSubmit`、`onKeyPress(.escape)`、滚动收起、点击外部收起，必要时提供专用收起按钮。

**行动项**：代码审查时对所有 `TextField.focused` 做检查，确保至少存在滚动、提交、硬件键或按钮中的一种焦点释放路径；将键盘收起行为纳入 SwiftUI 搜索框组件规范。

### 2. 安全区不能通过固定值或滚动视图几何推断

带有 home indicator 的设备底部 safe area 会因设备、窗口状态变化而不同。搜索栏作为 `safeAreaInset` 的底部内容，如果依赖固定 padding，会与系统底部栏产生视觉偏差。应从窗口级别读取安全区，动态计算偏移。

**行动项**：抽取通用的窗口级 safe area 探针（如 `WindowBottomInset`），复用到底部悬浮栏、输入栏、底部工具条等场景；避免在 UI 代码中直接硬编码底部距离。

### 3. iOS 测试需要覆盖键盘配置矩阵

普通 iPhone 键盘测试无法发现 iPad 浮动/分离键盘的问题。搜索、输入和键盘分支是 iOS 中高复杂度交互，需要覆盖不同设备与键盘配置。

**行动项**：在 iPad 手动回归中加入浮动键盘、分离键盘、外接键盘 Esc/搜索键；对第三方键盘的重要场景建立测试用例。

## 预防措施

### 短期

- [ ] 增加 iPad 聊天列表搜索键盘收起的回归用例，覆盖浮动键盘、分离键盘、外接键盘 Esc/搜索键、滚动列表、点击结果、隐藏按钮
- [ ] 审查当前所有 `TextField` 焦点释放路径，补齐缺失的 `onSubmit`、`onKeyPress`、滚动收起和点击外部收起
- [ ] 将窗口底部安全区探针抽取为可复用组件，替换现有硬编码 `bottom` padding

### 长期

- [ ] 封装统一的搜索栏/底栏组件，内建键盘收起与窗口安全区适配逻辑
- [ ] 将窗口级 safe area 读取组件纳入设计系统，禁止在底部定位中硬编码具体数值
- [ ] 建立 iOS 键盘/输入类 UI 回归测试矩阵，覆盖不同键盘配置与无障碍路径

## 相关文档

- `ios-native/Alma/Threads/ThreadsView.swift` - 聊天线程列表搜索 UI，包含 `ListSearch` 和 `WindowBottomInset` 实现