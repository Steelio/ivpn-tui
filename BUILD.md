# Building ivpn-tui

ivpn-tui is a terminal UI and tray icon for the IVPN daemon on Linux (see
the [README](README.md) for what it does). It is an unofficial project and
is not affiliated with or endorsed by IVPN.

It talks to the IVPN service that the official IVPN package installs, so
**the IVPN app for Linux must be installed first**. ivpn-tui replaces only
the graphical front-end.

Prefer not to build it yourself? Each
[release](https://github.com/Steelio/ivpn-tui/releases) has verified .deb and
.rpm packages and static binaries for x86-64 and ARM64; see the
[README](README.md#install). With a static binary, skip to
[Install](#4-install).

- [Requirements](#requirements)
- [1. Install the build tools](#1-install-the-build-tools)
- [2. Get the source](#2-get-the-source)
- [3. Build](#3-build)
- [4. Install](#4-install)
- [5. First run](#5-first-run)
- [Optional runtime features](#optional-runtime-features)
- [Updating](#updating)
- [Uninstalling](#uninstalling)
- [Troubleshooting](#troubleshooting)

## Requirements

| | |
|---|---|
| OS | Linux, x86-64 or ARM64 |
| IVPN | Official IVPN app for Linux, v3.15 or newer (provides `ivpn-service` and the `ivpn` CLI) |
| Build tools | Go **1.26 or newer**, and git |
| C compiler | Not needed: the build is pure Go and produces one static binary |

Install IVPN from <https://www.ivpn.net> (Apps → Linux). It provides `.deb`
and `.rpm` packages, and there is a community package in the Arch User
Repository. Check that the service is running:

```sh
systemctl status ivpn-service
```

## 1. Install the build tools

Go 1.26 is recent and some distributions ship an older version. That is
usually fine: Go 1.21 and newer download the right toolchain on their own
the first time you build (see [Troubleshooting](#troubleshooting) if yours
refuses).

**Debian, Ubuntu, Linux Mint, Pop!_OS**
```sh
sudo apt update
sudo apt install golang-go git
```

**Fedora**
```sh
sudo dnf install golang git
```

**Arch Linux, Manjaro, EndeavourOS**
```sh
sudo pacman -S --needed go git
```

**openSUSE Tumbleweed / Leap**
```sh
sudo zypper install go git
```

**Void Linux**
```sh
sudo xbps-install -S go git
```

**Gentoo**
```sh
sudo emerge --ask dev-lang/go dev-vcs/git
```

**NixOS** (temporary shell)
```sh
nix-shell -p go git
```

**Any distribution: official Go release.** If your package manager has no
Go, or you prefer the upstream build, download the archive for your CPU
from <https://go.dev/dl/> and follow the install steps there, then make
sure `go version` prints 1.26 or newer.

Check the tools:
```sh
go version
git --version
```

## 2. Get the source

The IVPN client library is included as a git submodule (pinned to the
official IVPN `v3.15.15` release), so clone **with submodules**:

```sh
git clone --recurse-submodules --shallow-submodules https://github.com/Steelio/ivpn-tui.git
cd ivpn-tui
```

`--shallow-submodules` only downloads the pinned IVPN release instead of its
whole history. It is optional.

If you already cloned without submodules:
```sh
git submodule update --init --depth 1
```

## 3. Build

```sh
CGO_ENABLED=0 go build -trimpath \
  -ldflags "-s -w -X main.version=$(git describe --tags --always)" \
  -o ivpn-tui ./cmd/ivpn-tui
```

- `CGO_ENABLED=0` builds a static binary with no C dependencies.
- `-trimpath` keeps your local paths out of the binary.
- `-s -w` strips debug data, giving a binary of about 8 MB.
- `-X main.version=…` stamps the version shown by `ivpn-tui -version`.

A plain `go build -o ivpn-tui ./cmd/ivpn-tui` also works.

Optionally, run the tests (they don't need the IVPN service):
```sh
go test ./...
```

## 4. Install

Install it for your user only (no root needed):
```sh
install -Dm755 ivpn-tui ~/.local/bin/ivpn-tui
```

Or for all users:
```sh
sudo install -Dm755 ivpn-tui /usr/local/bin/ivpn-tui
```

Make sure the folder is on your `PATH`. Most distributions include
`~/.local/bin` once it exists; log out and back in if `ivpn-tui` is not found.

**Install before using the desktop options below.** The tray autostart and
app-menu entries point at the binary's location, so set them up from the
installed copy, not the build folder.

## 5. First run

```sh
ivpn-tui
```

- Log in on the **Account** screen (key `7`) if you haven't already done so
  with the official app.
- Press `?` for all keys.
- Optional: in **Settings → This app** (key `8`), turn on
  - **Tray icon at login**: a tray icon with status and quick actions,
    started now and at every login;
  - **App menu entry**: ivpn-tui in your application menu. Started that
    way, it opens a terminal window for itself.

You can also start the tray yourself with `ivpn-tui tray`.

To make the screen easier to read, open the **Appearance** screen (key `9`):

- **Theme**: Enter lists all themes with their colors, and moving through
  the list previews each one (`←→` on the row cycles them too):
  - for readability: Default, High contrast, Color-blind friendly, Low light
    (dim, for night), Terminal colors (follows your terminal's palette) and
    No color;
  - color schemes: Nord, Dracula, Gruvbox, Solarized, Catppuccin, Rosé Pine,
    Ocean, Amber and Green phosphor.

  Every theme has a light and a dark variant that follows your terminal's
  background. The named schemes look best with the matching terminal theme.
  Custom colors stay on top of whichever theme you pick.
- **Colors**: change any single color with the color picker (Enter on a
  color). Pick a swatch with the arrow keys, or move down to the hue,
  saturation and lightness sliders to fine-tune it (Shift for bigger steps).
  The whole screen previews the color as you go; Enter saves, Esc cancels.
  Press `#` to type `#RRGGBB`, `#RGB` or a terminal color number `0`–`255`,
  and `t` to go back to the theme's color.
- **Bold text**: draws all text in bold.
- **Font size**: used for the terminal window ivpn-tui opens itself (app
  menu, tray). In Konsole that window also changes size live. A terminal
  you started yourself keeps its own font, so use its zoom (usually
  `Ctrl +` / `Ctrl −`). GNOME Terminal, Ptyxis and Console take no font
  option.
- **Dashboard width**: *fit content* (default) widens the card so lines
  don't wrap. You can also pick a fixed width or the full window width.

These are saved in `~/.config/ivpn-tui/config.json` (`theme`, `colors`,
`bold_text`, `font_size`, `dashboard_width`).

If the official IVPN app also starts at login you will see two VPN icons.
Disable its autostart in your desktop's startup settings if you want only
this one.

## Optional runtime features

Everything works with just the IVPN service. These extras need some
programs, and ivpn-tui only runs them from fixed system paths (never from
your `PATH`):

| Feature | Needs |
|---|---|
| Tray icon | A desktop with a StatusNotifierItem / AppIndicator tray. **KDE Plasma**: built in. **GNOME**: the "AppIndicator and KStatusNotifierItem Support" extension (enabled by default on Ubuntu). **XFCE**: the Status Tray or Status Notifier panel plugin. **Sway, Hyprland**: a bar with a tray, e.g. waybar's `tray` module. |
| Opening a terminal (app menu, tray) | One of: konsole, ptyxis, gnome-terminal, kgx, xfce4-terminal, alacritty, kitty, foot, wezterm, xterm, x-terminal-emulator or xdg-terminal-exec, installed in `/usr/bin`. Flatpak or Snap terminals are not detected. |
| EAA password from the tray | `kdialog` (KDE) or `zenity` (GNOME and others) in `/usr/bin`. Without one, the tray asks you to open the TUI instead. |
| DNS part of the leak check | systemd-resolved. With other resolvers the check reports "can't verify". |
| Launching apps in the split tunnel | The `ivpn` CLI from the IVPN package, root-owned in `/usr/bin`, `/usr/local/bin` or `/opt/ivpn/cli`. |
| Notifications | Any freedesktop notification service (all major desktops have one). |

## Updating

```sh
cd ivpn-tui
git pull --recurse-submodules
git submodule update --init --depth 1
```

Then repeat [Build](#3-build) and [Install](#4-install). Quit the tray from its
menu and start it again (`ivpn-tui tray`) to run the new version.

## Uninstalling

Turn off **Tray icon at login** and **App menu entry** in Settings first, or
remove the files directly:

```sh
rm -f ~/.local/bin/ivpn-tui                          # or: sudo rm /usr/local/bin/ivpn-tui
# installed from a .deb/.rpm: sudo apt remove ivpn-tui  (or dnf/zypper remove)
rm -f ~/.config/autostart/ivpn-tui-tray.desktop      # tray autostart
rm -f ~/.local/share/applications/ivpn-tui.desktop   # app-menu entry
rm -rf ~/.config/ivpn-tui                            # favorites and preferences
```

VPN, firewall and account settings live in the IVPN service, not in ivpn-tui,
so uninstalling it changes none of them.

## Troubleshooting

**`go: go.mod requires go >= 1.26.0 (running go 1.2x; GOTOOLCHAIN=local)`**
Your Go is set not to download newer toolchains (some distributions do this).
Build with the toolchain download allowed:
```sh
GOTOOLCHAIN=auto CGO_ENABLED=0 go build -trimpath -o ivpn-tui ./cmd/ivpn-tui
```
Or install Go 1.26+ from <https://go.dev/dl/>.

**`replacement directory ./third_party/desktop-app/daemon does not exist`**
The IVPN submodule wasn't downloaded. Run `git submodule update --init --depth 1`.

**"Cannot reach the IVPN daemon"**
The IVPN service isn't running: `sudo systemctl enable --now ivpn-service`.

**"refusing to talk to port …: it is not owned by root"**
Something other than the IVPN service is listening on the service's port,
usually because the service stopped and another program took the port.
ivpn-tui refuses to talk to it on purpose. Restart the service
(`sudo systemctl restart ivpn-service`) and check what else is running.

**"ivpn-tui is already open in another window"**
Only one ivpn-tui window can be open at a time; switch to the existing one.

**"needs a terminal and could not open one"**
Started without a terminal (app menu, file manager, script), ivpn-tui opens
one for itself. This error means none of the terminals listed in
[Optional runtime features](#optional-runtime-features) is installed in
`/usr/bin`. Run `ivpn-tui` from a terminal you have instead.

**The tray icon doesn't appear**
Your desktop has no StatusNotifierItem tray. See the tray row in
[Optional runtime features](#optional-runtime-features).
