# 高级设置

开发者和高级用户选项。

## 实验功能

启用仍在开发中的功能。

::: warning
实验功能可能不稳定或随时更改。
:::

## 调试模式

显示额外的调试信息：
- 控制台日志
- 网络请求
- 性能指标

用于排查问题。

## 开发者模式

启用开发者工具：
- DevTools 访问（Cmd+Option+I）
- 详细日志
- 内部调试

## 自定义 CSS

注入自定义 CSS 修改界面。

```css
/* 示例：增加聊天字体大小 */
.message-content {
  font-size: 16px !important;
}

/* 示例：隐藏侧边栏 */
.sidebar {
  display: none !important;
}
```

### 添加自定义 CSS
1. 在文本区域输入 CSS
2. 点击 **应用**
3. 更改立即生效

### 重置 CSS
清空文本区域并点击 **应用**。

## 自定义 JavaScript

注入自定义 JavaScript 用于自动化。

::: danger
自定义 JavaScript 可以访问所有应用数据。只使用可信代码。
:::

```javascript
// 示例：记录所有消息
document.addEventListener('message-sent', (e) => {
  console.log('消息：', e.detail);
});
```

## 终端设置

配置内置终端。

### 字体系列
选择等宽字体：
- SF Mono（macOS）
- Consolas（Windows）
- Fira Code
- JetBrains Mono

### 字体大小
终端字体大小（8-24px）。

## 日志

### 启用日志
将日志写入磁盘用于调试。

### 日志级别
- **错误**：仅错误
- **警告**：错误和警告
- **信息**：一般信息（默认）
- **调试**：详细调试输出

### 日志位置
```
~/Library/Logs/alma/  (macOS)
%APPDATA%/alma/logs/  (Windows)
~/.config/alma/logs/  (Linux)
```

## 安全

### API 密钥加密
加密存储的 API 密钥。

默认启用以保证安全。

### 会话超时
不活动后自动锁定（分钟）。

设为 0 禁用。

## 重置选项

### 重置设置
将所有设置重置为默认值。

保留：
- 聊天历史
- 服务商
- 记忆

### 清除所有数据
删除所有数据并重置为出厂状态。

::: danger
这将删除所有内容：历史、服务商、记忆、设置。
此操作无法撤销。
:::

## 关于

查看应用信息：
- 版本号
- 构建日期
- 许可证信息
- 开源致谢

### 检查更新
手动检查应用更新。

### 发行说明
查看当前版本的更改。
