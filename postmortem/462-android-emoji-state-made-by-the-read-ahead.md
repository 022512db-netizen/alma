# 462: Android 10.02 还是闪退——后台量字时，替 Compose 建了它自己的「表情字体」状态

日期：2026-12-24 · 平台：Android · 版本：9.79–10.03 有问题，10.04 修好 · 报告：fan（Discord，10.02，OnePlus，Android 17）

## 现象

打开聊天时闪退，连着两次后进入安全模式。异常和 452 一样：

```
java.lang.IllegalStateException: Reading a state that was created after the snapshot was taken
or in a snapshot that has not yet been applied
```

用 10.02 的符号表还原后，读状态的不是我们的代码：

```
AndroidParagraphIntrinsics.<init>   ← 读 EmojiCompatStatus.fontLoaded
ParagraphKt.Paragraph
TextFieldDelegateKt.computeSizeForDefaultText
HeightInLinesModifierKt             ← 输入框在算一行有多高
chat/ComposerView.kt
```

## 根因

- Compose 有一个全局的小状态，记着表情字体是否已载入。它在进程里**第一次量字**时才建，字体还没载入时是一个 `mutableStateOf`。
- 手指按到聊天行上时，`MarkdownAhead` 会在后台线程先把回复的文字量一遍（9.79 起）。冷启动后马上点开聊天，这可能就是进程里的第一次。
- 主线程这时正在排输入框那一帧。状态比这一帧新，读到就崩。
- 452 只换掉了我们自己的 `object` 里的状态，扫源码的测试也只看得见我们的源码，看不见库里的。

## 修复

`MarkdownAhead` 量字的那一步放进 `readableEverywhere { … }`：在自己的快照里做，做完提交。里面头一回建出来的状态，不管是谁的，都带着一条任何一帧都能读的初值。

## 测试

`ReadAheadStateTest`（在模拟器上跑）：让表情字体停在「正在载入」，并让 Compose 忘掉已经量过字。

- 后台直接量字，再从早先的快照里量：抛出用户报告里的那个异常。
- 改成让 `MarkdownAhead` 读一条回复，再从早先的快照里量：正常。

只看代码会以为第一条一定会抛，第一版测试其实没抛：重置时顺手就把状态建好了，没有落到后台线程上。先让「不修就崩」成立，第二条才算数。

## 教训

- 后台线程上凡是碰 Compose 的活（量字、建段落），都放进 `readableEverywhere`。库里也有谁先碰谁来建的状态。
- 同一句异常不等于同一处原因。修完一处后还有报告，先还原堆栈，看是谁在读。
