# Advanced Settings

Developer and power user options.

## Experimental Features

Enable features that are still in development.

::: warning
Experimental features may be unstable or change without notice.
:::

## Debug Mode

Show additional debug information:
- Console logs
- Network requests
- Performance metrics

Useful for troubleshooting issues.

## Developer Mode

Enable developer tools:
- DevTools access (Cmd+Option+I)
- Verbose logging
- Internal debugging

## Custom CSS

Inject custom CSS to modify the interface.

```css
/* Example: Increase chat font size */
.message-content {
  font-size: 16px !important;
}

/* Example: Hide sidebar */
.sidebar {
  display: none !important;
}
```

### Adding Custom CSS
1. Enter your CSS in the text area
2. Click **Apply**
3. Changes take effect immediately

### Resetting CSS
Clear the text area and click **Apply**.

## Custom JavaScript

Inject custom JavaScript for automation.

::: danger
Custom JavaScript can access all app data. Only use trusted code.
:::

```javascript
// Example: Log all messages
document.addEventListener('message-sent', (e) => {
  console.log('Message:', e.detail);
});
```

## Terminal Settings

Configure the built-in terminal.

### Font Family
Choose a monospace font:
- SF Mono (macOS)
- Consolas (Windows)
- Fira Code
- JetBrains Mono

### Font Size
Terminal font size (8-24px).

## Logging

### Enable Logging
Write logs to disk for debugging.

### Log Level
- **Error**: Only errors
- **Warn**: Errors and warnings
- **Info**: General information (default)
- **Debug**: Verbose debug output

### Log Location
```
~/Library/Logs/alma/  (macOS)
%APPDATA%/alma/logs/  (Windows)
~/.config/alma/logs/  (Linux)
```

## Security

### API Key Encryption
Encrypt stored API keys.

Enabled by default for security.

### Session Timeout
Automatically lock after inactivity (minutes).

Set to 0 to disable.

## Reset Options

### Reset Settings
Reset all settings to defaults.

Preserves:
- Chat history
- Providers
- Memories

### Clear All Data
Delete all data and reset to factory state.

::: danger
This deletes everything: history, providers, memories, settings.
This action cannot be undone.
:::

## About

View application information:
- Version number
- Build date
- License information
- Open source credits

### Check for Updates
Manually check for application updates.

### Release Notes
View changes in the current version.
