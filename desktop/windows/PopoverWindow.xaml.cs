using System;
using System.Collections.Generic;
using System.Net.Http;
using System.Text.Json;
using System.Text.Json.Serialization;
using System.Text.RegularExpressions;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Input;
using System.Windows.Media;
using System.Windows.Threading;

namespace UnburnTray;

public partial class PopoverWindow : Window
{
    private const string ApiBase = "http://127.0.0.1:4242";
    private readonly HttpClient _http = new() { Timeout = TimeSpan.FromSeconds(4) };
    private readonly DispatcherTimer _timer;

    public event Action<string>? TooltipUpdated;

    public PopoverWindow()
    {
        InitializeComponent();
        _timer = new DispatcherTimer { Interval = TimeSpan.FromSeconds(15) };
        _timer.Tick += async (_, _) => await RefreshAsync();
        _timer.Start();
    }

    public void PositionNearTray()
    {
        UpdateLayout();
        var work = SystemParameters.WorkArea;
        Left = work.Right - Width - 12;
        var h = ActualHeight > 0 ? ActualHeight : 320;
        Top = work.Bottom - h - 12;
    }

    public async Task RefreshAsync()
    {
        try
        {
            var json = await _http.GetStringAsync($"{ApiBase}/api/overview");
            var ov = JsonSerializer.Deserialize<OverviewPayload>(json);
            if (ov != null)
            {
                RenderOverview(ov);
                return;
            }
        }
        catch { }
        RenderOffline();
    }

    public async Task TriggerRescanAsync()
    {
        try
        {
            await _http.PostAsync($"{ApiBase}/api/discover/rescan", null);
        }
        catch { }
        await RefreshAsync();
    }

    private void RenderOffline()
    {
        StatusDot.Fill = BrushFromHex("#52525B");
        HeroValue.Text = "Offline";
        HeroBurnText.Text = "Run unburn.exe start --no-open";
        HeroBurnPct.Text = "";
        SubsPanel.Children.Clear();
        TooltipUpdated?.Invoke("Unburn — Daemon offline");
    }

    private void RenderOverview(OverviewPayload ov)
    {
        StatusDot.Fill = BrushFromHex("#4ADE80");
        HeroValue.Text = $"${ov.Summary.TotalExtractedUsd:0.00}";
        HeroBurnText.Text = $"Burn (30d) ${ov.Summary.TotalWastedUsd:0.00} · ";
        HeroBurnPct.Text = $"{ov.Summary.WastePct}%";
        TooltipUpdated?.Invoke($"Unburn: ${ov.Summary.TotalExtractedUsd:0} extracted · {ov.Summary.WastePct}% burn");

        SubsPanel.Children.Clear();
        if (ov.Subscriptions.Count == 0)
        {
            SubsPanel.Children.Add(new TextBlock
            {
                Text = "No AI tools detected yet. Click ↻ or visit an AI site.",
                Foreground = BrushFromHex("#8A8A93"),
                FontSize = 12,
                TextWrapping = TextWrapping.Wrap,
                Margin = new Thickness(2, 4, 2, 4)
            });
            return;
        }

        int count = Math.Min(5, ov.Subscriptions.Count);
        for (int i = 0; i < count; i++)
        {
            SubsPanel.Children.Add(BuildSubCard(ov.Subscriptions[i]));
        }
        if (IsVisible) PositionNearTray();
    }

    private UIElement BuildSubCard(SubPayload sub)
    {
        var cleanName = Regex.Replace(sub.Name ?? "Plan", @"\s*\(\$\d+\)", "");
        var pct = Math.Clamp(sub.UtilizationPct, 0, 100);

        var barBrush = pct >= 55 ? BrushFromHex("#4ADE80")
            : (pct > 0 && pct < 35 ? BrushFromHex("#E05252") : BrushFromHex("#52525B"));
        var pctBrush = pct >= 55 ? BrushFromHex("#4ADE80")
            : (pct > 0 && pct < 35 ? BrushFromHex("#F87171") : BrushFromHex("#8A8A93"));

        var card = new Border
        {
            Background = BrushFromHex("#131317"),
            BorderBrush = BrushFromHex("#232329"),
            BorderThickness = new Thickness(1),
            CornerRadius = new CornerRadius(9),
            Padding = new Thickness(10, 9, 10, 9),
            Margin = new Thickness(0, 0, 0, 7),
            Cursor = System.Windows.Input.Cursors.Hand
        };
        card.MouseLeftButtonUp += (_, _) => App.OpenUrl(string.IsNullOrWhiteSpace(sub.ManageUrl) ? ApiBase : sub.ManageUrl);

        var stack = new StackPanel();
        var top = new Grid { Margin = new Thickness(0, 0, 0, 7) };
        top.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        top.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        top.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });

        var badge = new Border
        {
            Width = 22,
            Height = 22,
            CornerRadius = new CornerRadius(5),
            Background = BrushFromHex("#1C1C22"),
            BorderBrush = BrushFromHex("#282830"),
            BorderThickness = new Thickness(1),
            Margin = new Thickness(0, 0, 8, 0),
            Child = new TextBlock
            {
                Text = cleanName.Length > 0 ? cleanName[..1].ToUpperInvariant() : "A",
                Foreground = BrushFromHex("#F4F4F5"),
                FontSize = 11,
                FontWeight = FontWeights.Bold,
                HorizontalAlignment = System.Windows.HorizontalAlignment.Center,
                VerticalAlignment = VerticalAlignment.Center
            }
        };
        Grid.SetColumn(badge, 0);
        top.Children.Add(badge);

        var nameBlock = new TextBlock
        {
            Text = cleanName,
            Foreground = BrushFromHex("#F4F4F5"),
            FontSize = 13,
            FontWeight = FontWeights.Medium,
            VerticalAlignment = VerticalAlignment.Center,
            TextTrimming = TextTrimming.CharacterEllipsis
        };
        Grid.SetColumn(nameBlock, 1);
        top.Children.Add(nameBlock);

        var meta = new StackPanel { Orientation = System.Windows.Controls.Orientation.Horizontal, VerticalAlignment = VerticalAlignment.Center };
        meta.Children.Add(new TextBlock { Text = $"${Math.Round(sub.MonthlyUsd):0} ", Foreground = BrushFromHex("#F4F4F5"), FontSize = 12 });
        meta.Children.Add(new TextBlock { Text = $"{pct}%", Foreground = pctBrush, FontSize = 12, FontWeight = FontWeights.SemiBold });
        Grid.SetColumn(meta, 2);
        top.Children.Add(meta);
        stack.Children.Add(top);

        var track = new Border
        {
            Height = 3.5,
            CornerRadius = new CornerRadius(2),
            Background = BrushFromHex("#23232A"),
            HorizontalAlignment = System.Windows.HorizontalAlignment.Stretch
        };
        track.Child = new Border
        {
            Height = 3.5,
            CornerRadius = new CornerRadius(2),
            Background = barBrush,
            HorizontalAlignment = System.Windows.HorizontalAlignment.Left,
            Width = pct > 0 ? Math.Max(8, 244.0 * pct / 100.0) : 0
        };
        stack.Children.Add(track);

        card.Child = stack;
        return card;
    }

    private static SolidColorBrush BrushFromHex(string hex) =>
        (SolidColorBrush)new BrushConverter().ConvertFromString(hex)!;

    private void Window_Deactivated(object sender, EventArgs e) => Hide();
    private async void Rescan_Click(object sender, RoutedEventArgs e) => await TriggerRescanAsync();
    private void OpenDash_Click(object sender, RoutedEventArgs e)
    {
        App.OpenUrl(ApiBase);
        Hide();
    }
}

public sealed class OverviewPayload
{
    [JsonPropertyName("summary")] public SummaryPayload Summary { get; set; } = new();
    [JsonPropertyName("subscriptions")] public List<SubPayload> Subscriptions { get; set; } = new();
}

public sealed class SummaryPayload
{
    [JsonPropertyName("total_monthly_usd")] public double TotalMonthlyUsd { get; set; }
    [JsonPropertyName("total_extracted_usd")] public double TotalExtractedUsd { get; set; }
    [JsonPropertyName("total_wasted_usd")] public double TotalWastedUsd { get; set; }
    [JsonPropertyName("waste_pct")] public int WastePct { get; set; }
}

public sealed class SubPayload
{
    [JsonPropertyName("name")] public string? Name { get; set; }
    [JsonPropertyName("monthly_usd")] public double MonthlyUsd { get; set; }
    [JsonPropertyName("utilization_pct")] public int UtilizationPct { get; set; }
    [JsonPropertyName("manage_url")] public string? ManageUrl { get; set; }
}
