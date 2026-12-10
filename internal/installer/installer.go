package installer

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/ArturInspector/unburn/desktop/gnome"
)

const gnomeUUID = "unburn@unburn.app"

// Install sets up background autostart and the native OS top-bar / menu-bar / tray integration.
func Install() error {
	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("cannot resolve executable path: %w", err)
	}
	exePath, _ = filepath.EvalSymlinks(exePath)

	switch runtime.GOOS {
	case "linux":
		return installLinux(exePath)
	case "darwin":
		return installMacOS(exePath)
	case "windows":
		return installWindows(exePath)
	default:
		return fmt.Errorf("unsupported OS: %s", runtime.GOOS)
	}
}

// Uninstall removes autostart entries and native top-bar integration.
func Uninstall() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	switch runtime.GOOS {
	case "linux":
		_ = exec.Command("systemctl", "--user", "disable", "--now", "unburn.service").Run()
		_ = os.Remove(filepath.Join(home, ".config", "systemd", "user", "unburn.service"))
		_ = exec.Command("gnome-extensions", "disable", gnomeUUID).Run()
		_ = os.RemoveAll(filepath.Join(home, ".local", "share", "gnome-shell", "extensions", gnomeUUID))
		fmt.Println("Unburn Linux daemon & GNOME Top Bar extension removed.")
		return nil
	case "darwin":
		plist := filepath.Join(home, "Library", "LaunchAgents", "app.unburn.daemon.plist")
		_ = exec.Command("launchctl", "unload", "-w", plist).Run()
		_ = os.Remove(plist)
		fmt.Println("Unburn macOS LaunchAgent removed.")
		return nil
	case "windows":
		_ = exec.Command("reg", "delete", `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, "/v", "Unburn", "/f").Run()
		_ = exec.Command("reg", "delete", `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, "/v", "UnburnTray", "/f").Run()
		fmt.Println("Unburn Windows startup entries removed.")
		return nil
	default:
		return nil
	}
}

func installLinux(exePath string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	// 1. Install binary to ~/.local/bin/unburn
	binDir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return err
	}
	targetBin := filepath.Join(binDir, "unburn")
	if exePath != targetBin {
		if err := copyFile(exePath, targetBin, 0o755); err != nil {
			return fmt.Errorf("copy binary to %s: %w", targetBin, err)
		}
	}

	// 2. Create systemd --user background service
	unitDir := filepath.Join(home, ".config", "systemd", "user")
	if err := os.MkdirAll(unitDir, 0o755); err != nil {
		return err
	}
	unitPath := filepath.Join(unitDir, "unburn.service")
	unitContent := fmt.Sprintf(`[Unit]
Description=Unburn local AI subscription & limit monitor
After=network.target

[Service]
ExecStart=%s start --no-open
Restart=on-failure
RestartSec=3

[Install]
WantedBy=default.target
`, targetBin)
	if err := os.WriteFile(unitPath, []byte(unitContent), 0o644); err != nil {
		return err
	}
	_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
	_ = exec.Command("systemctl", "--user", "enable", "--now", "unburn.service").Run()

	// 3. Extract embedded GNOME Shell 45-50+ Top Bar popover extension
	extDir := filepath.Join(home, ".local", "share", "gnome-shell", "extensions", gnomeUUID)
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		return err
	}
	entries, err := fs.ReadDir(gnome.ExtensionFS, gnomeUUID)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := gnome.ExtensionFS.ReadFile(gnomeUUID + "/" + e.Name())
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(extDir, e.Name()), data, 0o644); err != nil {
			return err
		}
	}

	iconDir := filepath.Join(home, ".local", "share", "icons", "hicolor", "scalable", "apps")
	_ = os.MkdirAll(iconDir, 0o755)
	if svg, err := gnome.ExtensionFS.ReadFile(gnomeUUID + "/unburn-flame.svg"); err == nil {
		_ = os.WriteFile(filepath.Join(iconDir, "unburn.svg"), svg, 0o644)
	}
	appsDir := filepath.Join(home, ".local", "share", "applications")
	_ = os.MkdirAll(appsDir, 0o755)
	desktopEntry := `[Desktop Entry]
Type=Application
Name=UNBURN
Comment=Local AI Subscription & P2P Swap Monitor
Exec=xdg-open http://127.0.0.1:4242
Icon=unburn
Terminal=false
Categories=Utility;Development;
`
	_ = os.WriteFile(filepath.Join(appsDir, "unburn.desktop"), []byte(desktopEntry), 0o644)

	enabledErr := exec.Command("gnome-extensions", "enable", gnomeUUID).Run()

	fmt.Println("Installed Unburn for Linux:")
	fmt.Printf("  - Daemon: %s (systemd user service active on 127.0.0.1:4242)\n", targetBin)
	fmt.Printf("  - GNOME Top Bar Popover: %s\n", extDir)
	if enabledErr != nil {
		fmt.Println("  - Note (GNOME Wayland): log out and back in once so GNOME Shell loads the new extension, then run:")
		fmt.Println("    gnome-extensions enable unburn@unburn.app")
	} else {
		fmt.Println("  - GNOME Top Bar indicator enabled.")
	}
	return nil
}

func installMacOS(exePath string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	agentsDir := filepath.Join(home, "Library", "LaunchAgents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		return err
	}
	plistPath := filepath.Join(agentsDir, "app.unburn.daemon.plist")
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>app.unburn.daemon</string>
  <key>ProgramArguments</key>
  <array>
    <string>%s</string>
    <string>start</string>
    <string>--no-open</string>
  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
</dict>
</plist>
`, exePath)
	if err := os.WriteFile(plistPath, []byte(plist), 0o644); err != nil {
		return err
	}
	_ = exec.Command("launchctl", "unload", plistPath).Run()
	_ = exec.Command("launchctl", "load", "-w", plistPath).Run()

	if _, err := os.Stat("/Applications/Unburn.app"); err == nil {
		_ = exec.Command("open", "/Applications/Unburn.app").Start()
	}

	fmt.Println("Installed Unburn for macOS:")
	fmt.Printf("  - LaunchAgent: %s\n", plistPath)
	fmt.Println("  - Launch Unburn.app to pin the native SwiftUI popover to your macOS Menu Bar.")
	return nil
}

func installWindows(exePath string) error {
	val := fmt.Sprintf(`"%s" start --no-open`, exePath)
	if err := exec.Command("reg", "add", `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, "/v", "Unburn", "/t", "REG_SZ", "/d", val, "/f").Run(); err != nil {
		return fmt.Errorf("register startup key: %w", err)
	}
	trayExe := filepath.Join(filepath.Dir(exePath), "UnburnTray.exe")
	if _, err := os.Stat(trayExe); err == nil {
		_ = exec.Command("reg", "add", `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, "/v", "UnburnTray", "/t", "REG_SZ", "/d", fmt.Sprintf(`"%s"`, trayExe), "/f").Run()
		_ = exec.Command(trayExe).Start()
	}
	fmt.Println("Installed Unburn for Windows:")
	fmt.Printf("  - Startup entry registered: %s\n", val)
	fmt.Println("  - Place UnburnTray.exe next to unburn.exe for the native Windows System Tray popover.")
	return nil
}

func copyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}
