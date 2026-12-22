# Postmortem: iOS 对话页、输入框、消息行每次计算界面都要从 UserDefaults 读两个效果开关

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-390（接 PM-388；389 是另一件事） |
| **严重级别** | P2：打开对话时，对话页、输入框、发送水波、每条可见消息的动效修饰都通过 `@PlainEffects` / `@StillWater` 读"视觉效果""对话水波"两个开关。它们底层是 `@AppStorage`，每次读取都去 UserDefaults 取值。打开对话会先写一次已读记录（`markReplySeen`），写完之后的读取很慢，这部分约占对话页首次计算的三分之一 |
| **影响范围** | iOS 对话页的打开、返回后再打开；Agent 页面、Lead、Mascot 等用到同一开关的视图也一样 |
| **来源** | 用户反馈："聊天页切换也还是有点卡，一起看看"，2026-12-22 |

## 根因

1. **`@AppStorage` 不缓存值。** 它的 `wrappedValue` 每次都经过 `UserDefaultLocation.getValue` → `ScalarUserDefaultsValueTransform.readValue`，即一次 `UserDefaults.object(forKey:)`。
2. **读的地方多，而且在 body 里。** 26 个视图用 `@PlainEffects` / `@StillWater`，包括 `ChatView`、`ComposerView`、`SendRippleHost`、`Shimmer`、`ActivityToolRow`、`RevealMarkdown`。打开对话时每个都要读一遍。
3. **刚写过 UserDefaults 后读取更慢。** 打开对话时 `markReplySeen` 先写已读记录，随后同一帧里的这些读取都落在 CFPreferences 的慢路径上（PM-386 也见过同样的现象）。

## 发现过程

用 `ThreadNavigationCostTests.testSampleChatOpens`（2000 个对话，连续打开 150 次）在 mac1 的 iOS 模拟器上用 `sample` 采样。`ChatView.body` 共 339 个样本，其中 `PlainEffects.wrappedValue` 101 个、`StillWater.wrappedValue` 102 个（两者大部分重叠），几乎全部在 `AppStorage.wrappedValue.getter` → `UserDefaults` 里。

## 修复

- 新增 `EffectsPrefs`（`@MainActor @Observable`）：启动时从 UserDefaults 读一次两个开关，之后保存在内存里。值变化时才写回 UserDefaults。
- `PlainEffects`、`StillWater` 改为读 `EffectsPrefs.shared`，不再用 `@AppStorage`。Observation 会记录 body 里的读取，开关一变，读过它的视图照常刷新。
- 设置页的两个开关改为绑定 `EffectsPrefs.shared`，写入经过它，所有视图立即生效。
- 读取用 `bool(forKey:)`，UI 测试用启动参数 `-chat.water NO` 关掉效果的写法照样有效。

## 验证

同一套采样，修复前后各一次（mac1 负载不同，主线程总样本 12973 → 8053，比较各函数的样本数和占比）：

| | 修复前 | 修复后 |
|------|------|------|
| `ChatView.body` | 339（2.6%） | 106（1.3%） |
| `PlainEffects` / `StillWater` | 101 / 102 | 0 / 0 |
| `AppStorage.wrappedValue` | 111 | 15 |
| `UserDefaults`（任何帧） | 165 | 42 |

- 新增 `EffectsPrefsTests`：未设置时取默认值；存的是字符串 "NO" 时读作关；改共享实例的开关会写回 UserDefaults。
- `ChatPageListUpdateTests`（4 个）、`ThreadNavigationCostTests.testOpeningAChatDoesNotRedoTheList` 通过。

剩下的 UserDefaults 读取主要是 `markReplySeen` 自身的写入，以及列表、路由提示里的个别 `@AppStorage`，样本很少。

## 教训

- `@AppStorage` 每次读取都会访问 UserDefaults。在很多视图的 body 里都要读的开关，应放进一个可观察的内存对象，由设置页写入。
- 写 UserDefaults 之后，同一帧里的读取会变慢。打开页面时如果先写了设置，页面构建里就不应再读 UserDefaults。
