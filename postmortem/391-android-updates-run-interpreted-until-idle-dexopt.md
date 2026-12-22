# Postmortem: Android 每次更新后 Alma 自己的代码都以解释方式运行，直到手机闲置充电时才编译；iOS 输入框每次计算都读系统语言

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-391（接 PM-390） |
| **严重级别** | P2：Android 上页面切换、打开和返回对话每次都卡一下。原因是更新后 Alma 自己的代码没有编译，全靠解释器和 JIT 运行，主线程和 JIT 线程在每次切换时一起忙。iOS 上输入框占位文字和消息行的工具摘要每次计算都要读一次系统语言设置 |
| **影响范围** | 所有从 alma.now 或 App 内更新安装 APK 的 Android 用户，每次更新之后都会遇到。iOS 对话页的打开 |
| **来源** | 用户反馈："聊天页切换也还是有点卡，一起看看"，2026-12-22 |

## 根因

### Android

1. **侧载或更新的 APK 装好后是 `status=verify`。** 系统只做校验，不编译。Alma 的代码要等系统后台 dexopt 才会编译，而后台 dexopt 要求手机闲置并在充电。Alma 几乎每天都有更新，很多手机一直跑在未编译的代码上。
2. **APK 里的 baseline profile 只有依赖库的规则。** 项目里没有 `app/src/main/baseline-prof.txt`，AGP 只合并了 Compose 等库自带的规则，Alma 自己的界面代码（对话页、消息行、输入框）一条都没有。
3. **APK 里的 profile 在侧载时不起作用。** `assets/dexopt/baseline.prof` 要等 profileinstaller 在 App 启动后写入，之后仍要等后台 dexopt。Google Play 会在安装时附带编译所需的 profile（dex metadata，`.dm`），侧载安装没有这一步。

### iOS

`HoldToTalkWords.zh` 和 `ToolGroupSummaryText.localized()` 每次被调用都读 `Locale.preferredLanguages`，它会去读 CFPreferences。前者在输入框的 body 里调用，后者在消息行的 body 里调用。打开对话时 `markReplySeen` 刚写过 UserDefaults，这时读取更慢（同 PM-390）。

## 发现过程

在 mac1 的 Android 模拟器（API 35）上，用 simpleperf 记录 5 次打开和返回对话。当前 main 打开对话时主线程每次忙 25–42 ms，664 个主线程叶子样本里有 393 个落在 base.apk 的解释执行里。

再用同一个 APK 对比两种安装方式：不带 `.dm`（A2），以及用 `adb install-multiple` 带上同一次构建产出的 `baselineProfiles/0/app-release.dm`（D）。带 `.dm` 安装后状态是 `speed-profile, reason=install-dm`。

| | 不带 .dm（A2） | 带 .dm（D） |
|------|------|------|
| 主线程样本 | 709 | 506（−29%） |
| JIT 线程样本 | 1696 | 223（−87%） |
| 每次打开对话的忙碌时长 | 33.5、24.5+41.5、25、30、35+9.5 ms | 36（第一次）、17.5、13.5、12、15 ms |

第一次以后的打开快了 2–3 倍。

iOS 用 PM-390 的同一套采样：`HoldToTalkWords.zh` 有 37 个样本，全部在 `Locale.preferredLanguages` 里。

## 修复

### Android

- 新增 `app/src/main/baseline-prof.txt`，规则覆盖 `me/yetone/alma/**` 的全部类和方法。R8 之后合并的 profile 约 2.9 万行。
- App 内更新器在 Android 12 及以上额外下载与 APK 同名的 `.dm`（`Alma-X.apk` → `Alma-X.dm`），写进同一个 PackageInstaller session 作为 `base.dm`。装好就是编译过的状态，不用等后台 dexopt。
  - 这一步是可选的：下载失败、404、不是 zip（不以 `PK\3\4` 开头）、超过 4 MB，或写入 session 失败，都只记一条日志，照常安装 APK。
  - 只在 API 31+ 使用：发布的 `.dm` 是 Android 12+ 的 profile 格式（`baselineProfiles/0`）。`baselineProfiles/1` 是 API 28–30 的格式，在 API 35 上会被拒绝，并报 "wrong format"。
- 发布流程：每个 Android 版本在 `Alma-X.apk` 旁边一起上传同一次构建的 `baselineProfiles/0/app-release.dm`，改名为 `Alma-X.dm`。`.dm` 必须和 APK 来自同一次构建。

### iOS

`HoldToTalkWords.zh` 和 `ToolGroupSummaryText.preferredLanguages` 改为 `static let`，只读一次。改系统语言会重启 App，所以缓存不会过期。

## 验证

- Android：新增 `ReleaseTagsTest.profileIsTheApkWithDm` 和 `onlyAZipCountsAsAProfile`；`ReleaseTagsTest`、`InstallFlowTest` 在 mac2 上通过，`assembleRelease` 成功。
- 用 release 签名的 APK 加 `.dm`，在模拟器上通过 install-multiple 安装，结果是 `[status=speed-profile] [reason=install-dm]`。adb 用的也是 PackageInstaller session，文件名同样是 `base.dm`，和更新器的写法一致。
- iOS：`EffectsPrefsTests`（3 个）和 `ToolGroupSummariesTests`（4 个）在 mac2 的 iOS 27.3 模拟器上通过。

## 遗留

- 9.50 及以前的版本没有这段代码，从它们更新到新版本时仍然不带 `.dm`。从下一个版本起，更新都会带上。
- 从 alma.now 手动下载 APK、用系统安装器安装的用户拿不到 `.dm`，只能靠新加的 App 规则在后台 dexopt 后生效。

## 教训

- 侧载分发的 Android App，安装时不会编译。要想更新后立刻流畅，需要自己在安装 session 里带上 `.dm`，不能指望 Play 那一套。
- 只有依赖库的 baseline profile 是不够的，App 自己的代码也要写规则。
- `Locale.preferredLanguages` 和 `@AppStorage` 一样，每次都读偏好设置，不要在 body 里调用。
