# Postmortem: Android 每次打开设置，都要把一张 1024 px 的应用图标 PNG 重新解码一遍

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-388（接 PM-386；387 是 herdr 的另一件事） |
| **严重级别** | P2：设置页"外观 → 应用图标"一行右侧有一个 24 dp 的图标缩略图。它用 `painterResource` 读取 `app_icon_display.png`，这是一张 1024×1024、421 KB 的 PNG。`painterResource` 解码出的位图只活到组合结束，所以每次打开设置，都要在主线程上整张解码一遍，和设置页滑入动画的第一帧挤在一起。聊天列表顶部的 Alma 切换按钮（16 dp）、配对页的大图标也用同一种读法 |
| **影响范围** | Android 设置页的打开；聊天列表顶部的 Alma/Desktop 切换按钮；配对页 |
| **来源** | 用户反馈："设置页和返回也会卡，一起看看"，2026-12-21 |

## 根因

1. **`painterResource` 不跨组合缓存位图。** 它对 PNG/WebP 这类位图资源调用 `ImageBitmap.imageResource`，结果只用 `remember` 保存。关掉设置后组合被丢弃，下次打开要从资源里重新读取、解压，整张解码。
2. **图标按原尺寸解码。** 资源放在 `drawable-nodpi/`，不会按屏幕密度缩小。1024×1024 的 ARGB 位图约 4 MB，只用来画一个 24 dp（约 63 px）的缩略图。

## 发现过程

用正式包（R8，`-Palma.devHooks=true`，只在采样用的副本里加 `-dontobfuscate`），在 mac1 的 Pixel 9 / API 35 模拟器上，用 simpleperf `-e cpu-clock -g` 采样：在聊天列表上反复打开设置、返回。主线程上：

- `SettingsRoot` 共 55 个样本，其中 `AppIconThumbnail` 31 个，几乎全是 `BitmapFactory` → libpng 解码（`png_read_*`）。
- 返回时最大的一块是 `WindowManagerGlobal.removeView`（移除设置所在的弹窗窗口），属于系统开销，不是 Alma 的代码。

iOS 也用 `sample` 采了同样的场景（`ThreadNavigationCostTests.testSampleSettingsOpens`）。打开设置的时间主要花在 UIKit 弹出 sheet 本身。iOS 上同样给图标缩略图加了缓存，但改后 CUICatalog 相关的样本数没有下降（80 → 85，在噪声范围内），所以撤回了 iOS 的改动，只保留采样用的测试。

## 修复

- 新增 `AppIconImages`：按（资源，像素尺寸）缓存解码好的 `ImageBitmap`。解码时先读尺寸，再用 `inSampleSize` 缩小到不小于显示尺寸的最小 2 的幂，24 dp 的缩略图解码成 128 px，而不是 1024 px。
- `appIconPainter(res, size)` 取代 `AppIconThumbnail`、`SideSwitch`、`PairingView` 里的 `painterResource`。
- 应用启动时，在一个最低优先级的后台线程里，预先解码当前图标的缩略图和切换按钮用的两张（亮色、暗色）。第一次打开设置也不用解码。

## 验证

同一套采样，修复前后各一次（只比较各函数的样本数，主线程总样本数随 mac1 负载变化）：

| | 修复前 | 修复后 |
|------|------|------|
| `AppIconThumbnail` | 31 | 0 |
| libpng 解码（`png_read_*`） | 12 | 0 |
| `LaunchPage.SettingsView` | 31 | 23 |

- `AppIconImagesTest`：同一资源、同一尺寸第二次取到同一个对象，解码宽度在显示尺寸的 1～2 倍之间；反复打开设置 4 次，解码次数不变。
- `ListTapCostTest` 通过。
- 设置页"应用图标"一行、聊天列表顶部的切换按钮，在亮色、暗色下截图都正常，图标清晰。

剩下的设置页开销是 `IosSection` / `IosRow` 的首次组合（约 40 个样本，分散在各行，没有单一热点），以及返回时系统移除弹窗窗口的开销。

## 教训

- `painterResource` 读位图时，缓存只活到组合结束。页面每打开一次就解码一次；大图更明显。反复出现的图片应在组合之外按尺寸缓存。
- `drawable-nodpi/` 里的大图不会按密度缩小，用在小尺寸上必须自己按显示尺寸采样解码。
- 改完要用同一套采样再测一次。iOS 的图标缓存看起来合理，但数字没有变化，就不应该发。
