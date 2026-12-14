# openlinkhub-tray-gondor (Fork of openlinkhub-tray)
> **Personal fork** of [jurkovic-nikola/openlinkhub-tray](https://github.com/jurkovic-nikola/openlinkhub-tray) (GPL-3.0), preserving all upstream attribution and commit history. Designed to pair with [OpenLinkHub-Gondor](https://github.com/nerogaram/OpenLinkHub-Gondor).
>
> **Gondor Fork Enhancements:**
> - Live mouse DPI menu display alongside battery status
> - Battery threshold icon/status alerts (`NeedsAttention` / `battery-low` / `battery-empty`) and rich hover tooltips
> - Custom `-icon` flag and XDG icon installation (`corsair-3.svg`)
> - Persistent keep-alive HTTP client + Go `-race` unit tests

Linux system tray application for OpenLinkHub.
- This was tested on KDE and GNOME. 
- Cinnamon does not work due to incomplete `com.canonical.dbusmenu` implementation. 

### 1. Build & install
```bash
$ git clone https://github.com/jurkovic-nikola/openlinkhub-tray.git
$ cd openlinkhub-tray/
$ go build .
```

### 2. Running it
```bash
$ ./openlinkhub_tray
```

### 3. If OpenLinkHub listen on different address / port
```bash
$ ./openlinkhub_tray -ip 127.0.0.1 -port 27003
```

This app needs to run under your desktop session to display the menu. You can place this binary anywhere and have it auto-start when you log in. 