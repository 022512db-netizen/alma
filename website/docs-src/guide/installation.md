---
description: Download and install Alma on macOS (Apple Silicon and Intel), Windows and Linux, plus the iPhone beta through TestFlight and the Android app.
---

# Installation

## Download

Visit the [Alma website](https://alma.now/#download) to download the latest version for your platform.

### macOS

1. Download the `.dmg` file for your processor:
   - **Apple Silicon** (M1/M2/M3): `Alma-x.x.x-arm64.dmg`
   - **Intel**: `Alma-x.x.x-x64.dmg`

2. Open the downloaded `.dmg` file

3. Drag Alma to your Applications folder

4. Launch Alma from Applications

::: tip First Launch on macOS
On first launch, macOS may show a security warning. Right-click (or Control-click) on Alma and select "Open" to bypass this.
:::

### Windows

1. Download the `.exe` installer from the [Download page](/#download)
2. Run the installer and follow the prompts
3. Launch Alma from your Start menu or desktop shortcut

### Linux

Download the package for your distribution from the [Download page](/#download):

- **AppImage** (any distribution): make it executable and run it

  ```bash
  chmod +x alma-x.x.x-linux-x86_64.AppImage
  ./alma-x.x.x-linux-x86_64.AppImage
  ```

- **Debian / Ubuntu** (`.deb`):

  ```bash
  sudo apt install ./alma-x.x.x-linux-amd64.deb
  ```

- **Fedora / RHEL / openSUSE** (`.rpm`):

  ```bash
  sudo dnf install ./alma-x.x.x-linux-x86_64.rpm
  # or on openSUSE:
  sudo zypper install ./alma-x.x.x-linux-x86_64.rpm
  ```

### iPhone (beta)

1. Join the beta on [TestFlight](https://testflight.apple.com/join/rSzrhtBH) and install Alma
2. On your computer, open Alma's **Settings › Remote Access** and show the pairing code
3. Scan it with the iPhone app

Once paired, the phone has your chats and your [herdr agents](/features/herdr), end-to-end encrypted.

### Android

Download the APK from the [download page](https://alma.now/#download), open it, and pair it the same way. See [iPhone and Android](/guide/mobile) for details.

### Linux server (no desktop)

To run Alma on a server and use it from your phone or a browser, see [Alma Server](/guide/server).

## Verify Installation

After launching Alma, you should see the main chat interface. The sidebar shows your chat threads, and the main area is where conversations happen.

## Next Steps

Now that Alma is installed, continue to [Quick Start](/guide/quick-start) to configure your first AI provider.

## Troubleshooting

### macOS: "Alma is damaged and can't be opened"

This happens due to macOS Gatekeeper. Run this command in Terminal:

```bash
xattr -cr /Applications/Alma.app
```

### macOS: App crashes on launch

Try these steps:
1. Delete `~/Library/Application Support/alma` to reset data
2. Reinstall from a fresh download
3. Check Console.app for crash logs

### Need Help?

Join our [Discord community](https://discord.gg/h5brCvjVDM) for support.
