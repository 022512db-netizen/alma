# 489: 空值也要转类型，而旧手机上没有那个类型

日期：2026-12-25 · 平台：Android 9–12 · 版本：Android 10.12 修复

## 现象

Android 9–12 的手机上，打开“聊天水波”（Chat water）后，一进聊天 App 就退出：

```
java.lang.NoClassDefFoundError: Failed resolution of: Landroid/graphics/RuntimeShader;
```

普通聊天和 Agent 聊天都一样。报告来自 GitHub PR #10（RiverFlowsInUUU，Android 10 的 Pixel）。

- 从加入水波（12 月 2 日）到 8.67：水波默认是开的，没关过它的人都会碰到。
- 8.68 起：水波默认是关的，只有自己打开过的人会碰到。

## 根因

发送消息时的水波用 `RuntimeShader` 画，这个类 Android 13 才有。代码里写了版本判断：

```kotlin
val shader = remember { if (Build.VERSION.SDK_INT >= 33) RuntimeShader(SendRipple.SHADER) else null }
```

判断只管住了“创建”。`remember` 交回来的值是 `Any?`，编译器接着会把它转成 `RuntimeShader`，这一步在判断外面，每次都执行。值是空的也一样要先找到这个类，旧手机上找不到，就抛错退出。

`TouchRipple.kt` 也存了一个 `RuntimeShader`，但它在存之前就已经按版本返回了，所以没事。

## 修复

把 `RuntimeShader` 收进我们自己的类 `SendWave`，`remember` 存的是 `SendWave`。转类型时要找的是自己的类，哪个版本的手机上都有。

## 防止再犯

`RememberedTypesTest` 读编译出来的类，凡是用了 `remember` 的函数里，出现“转成最低支持版本（API 28）之后才有的系统类”，就算失败。系统类从哪个版本开始有，取自 SDK 自带的 `api-versions.xml`。旧代码上这个测试会失败，指出的正是 `sendRipple`。

## 验证

- Android 10 模拟器，正式版同样的打包方式（R8），水波打开：旧代码一进聊天就崩，堆栈和报告一致；新代码两种聊天都能打开，打字、滚动、发送都正常。
- Android 15 模拟器，动画放慢 10 倍：新旧两版的水波画面一致。

## 教训

- 版本判断要包住用到新类型的**每一处**，包括看不见的类型转换。只在新系统上才有的类型，不要直接放进 `remember`、字段或泛型里，用自己的类包一层。
- 开关默认是关的功能，也要在最老的系统上打开试一遍。第一次在模拟器上没有复现，就是因为没有打开它。
