# belphegor

[![lines of code](https://img.shields.io/endpoint?url=https%3A%2F%2Fghloc.vercel.app%2Fapi%2Flabi-le%2Fbelphegor%2Fbadge%3Ffilter%3D.go)](https://github.com/labi-le/belphegor)

Belphegor is a clipboard manager that allows you to share your clipboard with other devices on the network\
<img src="logo.jpg" width="500">

<details>
<summary>Demo: two nodes, one copy per second, with trace logs</summary>

<img src="docs/demo.gif" width="100%" alt="Two machines syncing the clipboard, with belphegor trace logs from both">

Two independent Wayland compositors, one belphegor each, connected over QUIC. A UUID is copied every
second on the left and arrives on the right; the lower panes are the unfiltered `--verbose` output of
both instances.

</details>

___

### Features

- Encryption
- P2P
- Discovering local nodes
- Image sharing
- File sharing

___

### Dependencies

- linux:
  - wayland
    * composer implements `ext_data_control_v1` (sway, kde, etc)
    * wl-clipboard
  - X11
    * XFixes

- macos:
  * 12 or newer
- windows:
  * 10 or newer (may work on older versions)
- android:
  * 8.0 or newer
  * 10 or newer + root (magisk/kernelsu) & lsposed for the background clipboard module

### Installation

- [Prebuilt binaries](https://github.com/labi-le/belphegor/releases)
- [Android apk](https://github.com/labi-le/belphegor-mobile/releases)
  <details> <summary>which apk</summary>

  * `belphegor.apk` - phones/tablets (arm)
  * `belphegor-x86_64.apk` - emulators/waydroid (x86_64)
  * `belphegor-background-clipboard.apk` - optional lsposed module, keeps the sync working while the app is in the
    background (android 10+)
  </details>
- Nix flake
  <details> <summary>as profile</summary>

  ```sh
  nix profile install github:labi-le/belphegor
  ```
  </details>
  <details>
  <summary>import the module</summary>

  ```nix
  {
    # inputs
    belphegor.url = "github:labi-le/belphegor";
    # outputs
    overlay-belphegor = final: prev: {
      belphegor = belphegor.packages.${system}.default;
    };
  
    modules = [
      ({ config, pkgs, ... }: { nixpkgs.overlays = [ overlay-belphegor ]; })
    ];
  
    # add package
    environment.systemPackages = with pkgs; [
      belphegor
    ];
  }
  ```
  </details>
- <details> <summary>windows</summary>

  ```powershell
  irm https://raw.githubusercontent.com/labi-le/belphegor/refs/heads/main/install.ps1 | iex
  ```
  </details>

### Build from source

- Go 1.26
- git
- makefile

```sh
git clone https://github.com/labi-le/belphegor.git
cd belphegor
make build
```

### Usage

```
  -c, --connect string            Address in ip:port format to connect to the node
       --discover_delay duration   Delay between node discovery (default 5m0s)
       --file_save_path string     Folder where the files sent to us will be saved (default: Tmp dir)
   -h, --help                      Show help
       --hidden                    Hide console window (for windows user) (default true)
       --install_service           Install systemd-unit and start the service
       --keep_alive duration       Interval for checking connections between nodes (default 1m0s)
       --allow_copy_files          Allow to copy files (default true)
       --max_clipboard_files int   Maximum number of files that can be copied (and announced) in a single copy operation (default 10)
       --max_file_size string      Maximum file size to receive (default "500MiB")
       --max_peers int             Maximum number of discovered peers (default 5)
       --node_discover             Find local nodes on the network and connect to them (default true)
       --notify                    Enable notifications (default true)
   -p, --port int                  Port to use. Default: random
       --read_timeout duration     Write timeout (default 1m0s)
       --secret string             Key to connect between node (empty=all may connect)
       --transport string          Transport protocol: quic, tcp (default "quic")
       --verbose                   Verbose logs
   -v, --version                   Show version
       --write_timeout duration    Write timeout (default 1m0s)
```


### Autostart
  <details> <summary>sway</summary>

  ```conf
  exec belphegor
  ```
  </details>

  <details> <summary>systemd service</summary>
to install service, you need to have PATH in current ENV, otherwise the notifications will not work

  ```conf
  belphegor --install-service
  ```

#### uninstall

  ```conf
  systemctl --user disable --now belphegor
  ```

  </details>

### Troubleshooting

#### Idle QUIC connections drop on Intel Wi-Fi with power-save enabled

On Intel Wi-Fi 6 AX200 (`8086:2723`, `iwlwifi`) with Wi-Fi power-save enabled, idle Belphegor QUIC connections can drop and reconnect every 45 to 90 seconds while the Wi-Fi association stays up. `quic-go` defaults `MaxIdleTimeout` to 30 seconds, and while the station is in power-save, keep-alive UDP packets can be delayed or dropped long enough to hit that timeout.

Disable Wi-Fi power-save for the connection:

- NetworkManager: set `wifi.powersave = 2` in the NetworkManager config, or run `nmcli connection modify <connection> 802-11-wireless.powersave 2`, then restart NetworkManager.
- NixOS: set `networking.networkmanager.wifi.powersave = false`.

Disabling power-save increases idle Wi-Fi power use, but stops the repeated QUIC reconnects.

### Limitations

- [the app can't work properly on gnome](https://github.com/labi-le/belphegor/issues/119#issuecomment-3749681212)
- when files are copied to the windows clipboard, the file paths aren't copied; the files themselves are downloaded
  successfully, but they cannot be pasted

### Todo

[x] Create github actions for build binary and running tests

[x] Add flake

[x] Add x11 support

[] Upnp (?)

[x] [Android app](https://github.com/labi-le/belphegor-mobile) (+ lsposed module for the background clipboard)
