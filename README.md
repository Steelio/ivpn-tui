# ivpn-tui

A terminal UI and tray icon for the [IVPN](https://www.ivpn.net) daemon on
Linux, as an alternative to the official Electron app. One static binary of
about 8 MB, no runtime dependencies beyond the IVPN service itself.

> Unofficial project, not affiliated with or endorsed by IVPN.

![Dashboard: connected to Zurich over WireGuard, with public IP, DNS and firewall status](docs/screenshots/dashboard.png)

<table>
  <tr>
    <td><img src="docs/screenshots/servers.png" alt="Server picker with countries, cities and servers, showing load and ping"></td>
    <td><img src="docs/screenshots/themes.png" alt="Theme list previewing the Gruvbox theme"></td>
    <td><img src="docs/screenshots/color-picker.png" alt="Color picker with swatches and hue, saturation and lightness sliders"></td>
  </tr>
  <tr>
    <td align="center">Server picker</td>
    <td align="center">Themes</td>
    <td align="center">Color picker</td>
  </tr>
</table>

Screenshots use made-up demo data.

## Features

- **Dashboard** with connection state, location, tunnel and public IPs, and an
  exposure banner when traffic could leave outside the tunnel.
- **Connection, Firewall, Privacy, Split tunnel, Account and Settings** screens
  covering the daemon's options, including WireGuard/OpenVPN, multi-hop,
  always-on firewall, AntiTracker and split-tunnel apps.
- **Server picker** with search and favorites.
- **Leak check** (routing and, with systemd-resolved, DNS).
- **Hide mode** to blank sensitive details, and support for IVPN's
  Enhanced App Authentication (EAA).
- **Tray icon** (`ivpn-tui tray`) with status and quick actions, optionally
  started at login.
- **Appearance**: 15 themes (high contrast, color-blind friendly, low light,
  Nord, Dracula, Gruvbox, Solarized, Catppuccin and more), a color picker
  with swatches, HSL sliders and live preview for any single color, bold text
  and font size.
- Hardened against terminal-escape injection and daemon impostors on the
  service port.

Quitting ivpn-tui never disconnects the VPN: settings and connections live in
the IVPN service.

## Install

The official [IVPN app for Linux](https://www.ivpn.net/apps-linux/) must be
installed first; ivpn-tui replaces only its graphical front-end.

### Debian, Ubuntu, Fedora, openSUSE (.deb / .rpm)

Download the package for your CPU and `SHA256SUMS` from the
[latest release](https://github.com/Steelio/ivpn-tui/releases/latest), then
verify and install it:

```sh
sha256sum --check --ignore-missing SHA256SUMS
sudo apt install ./ivpn-tui_*_amd64.deb      # Debian, Ubuntu, Mint
sudo dnf install ./ivpn-tui-*.x86_64.rpm     # Fedora, RHEL
sudo zypper install ./ivpn-tui-*.x86_64.rpm  # openSUSE
```

On ARM64 use the `arm64` .deb or `aarch64` .rpm. The package installs
`/usr/bin/ivpn-tui`; to upgrade, install the newer package the same way.

### Prebuilt binary

Download the binary for your CPU (`amd64` or `arm64`) and `SHA256SUMS` from
the [latest release](https://github.com/Steelio/ivpn-tui/releases/latest),
then verify and install it:

```sh
sha256sum --check --ignore-missing SHA256SUMS
install -Dm755 ivpn-tui_*_linux_amd64 ~/.local/bin/ivpn-tui
```

Every release file is built by GitHub Actions from the tagged source and
carries a signed build attestation. With the [GitHub CLI](https://cli.github.com)
you can confirm a binary came from this repository:

```sh
gh attestation verify ivpn-tui_*_linux_amd64 --repo Steelio/ivpn-tui
```

### From source

See [BUILD.md](BUILD.md) for build instructions on all major distributions,
optional runtime features, updating, uninstalling and troubleshooting.

## Usage

```sh
ivpn-tui        # full UI in the terminal; press ? for keys
ivpn-tui tray   # tray icon
```

## License

ivpn-tui is free software under the [GNU General Public License v3.0 or
later](LICENSE). It includes IVPN's client library from
[ivpn/desktop-app](https://github.com/ivpn/desktop-app), which is also
GPL-3.0-or-later. Each release includes a complete source archive
(`ivpn-tui-<version>-src.tar.gz`) with that code and all Go dependencies.
