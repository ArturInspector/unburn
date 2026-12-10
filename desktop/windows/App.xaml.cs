using System;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Windows;
using Forms = System.Windows.Forms;

namespace UnburnTray;

public partial class App : System.Windows.Application
{
    private Forms.NotifyIcon? _trayIcon;
    private PopoverWindow? _popover;
    private Process? _daemonProcess;

    protected override void OnStartup(StartupEventArgs e)
    {
        base.OnStartup(e);
        StartBundledDaemonIfPresent();

        _popover = new PopoverWindow();
        _popover.TooltipUpdated += text =>
        {
            if (_trayIcon != null)
            {
                _trayIcon.Text = text.Length > 63 ? text[..63] : text;
            }
        };

        _trayIcon = new Forms.NotifyIcon
        {
            Icon = CreateMinimalIcon(),
            Visible = true,
            Text = "Unburn — Local AI Limit Monitor"
        };

        var menu = new Forms.ContextMenuStrip();
        menu.Items.Add("Rescan local AI tools", null, async (_, _) => await _popover.TriggerRescanAsync());
        menu.Items.Add("Open Dashboard", null, (_, _) => OpenUrl("http://127.0.0.1:4242"));
        menu.Items.Add(new Forms.ToolStripSeparator());
        menu.Items.Add("Quit", null, (_, _) => ShutdownApp());
        _trayIcon.ContextMenuStrip = menu;

        _trayIcon.MouseClick += (_, args) =>
        {
            if (args.Button == Forms.MouseButtons.Left)
            {
                TogglePopover();
            }
        };

        _ = _popover.RefreshAsync();
    }

    private void TogglePopover()
    {
        if (_popover == null) return;
        if (_popover.IsVisible)
        {
            _popover.Hide();
            return;
        }
        _popover.PositionNearTray();
        _popover.Show();
        _popover.Activate();
        _ = _popover.RefreshAsync();
    }

    private void StartBundledDaemonIfPresent()
    {
        try
        {
            var dir = AppContext.BaseDirectory;
            var candidate = Path.Combine(dir, "unburn.exe");
            if (!File.Exists(candidate)) return;

            _daemonProcess = Process.Start(new ProcessStartInfo
            {
                FileName = candidate,
                Arguments = "start --no-open",
                UseShellExecute = false,
                CreateNoWindow = true,
                WindowStyle = ProcessWindowStyle.Hidden
            });
        }
        catch
        {
            // Daemon may already be running on 127.0.0.1:4242
        }
    }

    internal static void OpenUrl(string url)
    {
        try
        {
            Process.Start(new ProcessStartInfo(url) { UseShellExecute = true });
        }
        catch { }
    }

    private static Icon CreateMinimalIcon()
    {
        using var bmp = new Bitmap(32, 32);
        using var g = Graphics.FromImage(bmp);
        g.SmoothingMode = System.Drawing.Drawing2D.SmoothingMode.AntiAlias;
        g.Clear(Color.Transparent);
        using var bg = new SolidBrush(Color.FromArgb(24, 24, 28));
        using var accent = new SolidBrush(Color.FromArgb(249, 115, 22));
        g.FillEllipse(bg, 2, 2, 28, 28);
        g.FillEllipse(accent, 9, 9, 14, 14);
        return Icon.FromHandle(bmp.GetHicon());
    }

    private void ShutdownApp()
    {
        if (_trayIcon != null)
        {
            _trayIcon.Visible = false;
            _trayIcon.Dispose();
        }
        try { _daemonProcess?.Kill(); } catch { }
        Shutdown();
    }
}
