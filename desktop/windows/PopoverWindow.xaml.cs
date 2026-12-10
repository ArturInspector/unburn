using System;
using System.Collections.Generic;
using System.Net.Http;
using System.Text.Json;
using System.Text.Json.Serialization;
using System.Text.RegularExpressions;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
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
        try { await _http.PostAsync($"{ApiBase}/api/discover/rescan", null); } catch { }
        await RefreshAsync();
    }

    private void RenderOffline()
    {
        HeroValue.Text = "OFFLINE";
        HeroBurnPct.Text = "";
        SubsPanel.Children.Clear();
        SubsActionBtn.Content = "SUBSCRIPTIONS";
        TooltipUpdated?.Invoke("UNBURN — Daemon offline");
    }

    private void RenderOverview(OverviewPayload ov)
    {
        HeroValue.Text = $"${ov.Summary.TotalExtractedUsd:0.00}";
        HeroBurnPct.Text = $"{ov.Summary.WastePct}%";
        SubsActionBtn.Content = $"SUBSCRIPTIONS ({ov.Subscriptions.Count})";
        TooltipUpdated?.Invoke($"UNBURN: ${ov.Summary.TotalExtractedUsd:0} used · {ov.Summary.WastePct}% wasted");

        SubsPanel.Children.Clear();
        int count = Math.Min(3, ov.Subscriptions.Count);
        for (int i = 0; i < count; i++)
        {
            SubsPanel.Children.Add(BuildSubCard(ov.Subscriptions[i]));
        }
        if (IsVisible) PositionNearTray();
    }

    private UIElement BuildSubCard(SubPayload sub)
    {
        var cleanName = Regex.Replace(sub.Name ?? "PLAN", @"\s*\(\$\d+\)", "").ToUpperInvariant();
        var pct = Math.Clamp(sub.UtilizationPct, 0, 100);

        var card = new Border
        {
            Background = BrushFromHex("#141417"),
            BorderBrush = BrushFromHex("#2A2A31"),
            BorderThickness = new Thickness(1),
            CornerRadius = new CornerRadius(8),
            Padding = new Thickness(9, 8, 9, 8),
            Margin = new Thickness(0, 0, 0, 6),
            Cursor = System.Windows.Input.Cursors.Hand
        };
        card.MouseLeftButtonUp += (_, _) => App.OpenUrl(string.IsNullOrWhiteSpace(sub.ManageUrl) ? ApiBase : sub.ManageUrl);

        var stack = new StackPanel();
        var top = new Grid { Margin = new Thickness(0, 0, 0, 6) };
        top.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        top.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });

        var nameBlock = new TextBlock
        {
            Text = cleanName,
            Foreground = BrushFromHex("#F5F5F5"),
            FontSize = 11,
            FontWeight = FontWeights.Bold,
            TextTrimming = TextTrimming.CharacterEllipsis
        };
        Grid.SetColumn(nameBlock, 0);
        top.Children.Add(nameBlock);

        var pctBlock = new TextBlock
        {
            Text = $"{pct}%",
            Foreground = BrushFromHex("#8A8A94"),
            FontSize = 11,
            FontWeight = FontWeights.SemiBold
        };
        Grid.SetColumn(pctBlock, 1);
        top.Children.Add(pctBlock);
        stack.Children.Add(top);

        var track = new Border
        {
            Height = 3.5,
            CornerRadius = new CornerRadius(2),
            Background = BrushFromHex("#2A2A31")
        };
        track.Child = new Border
        {
            Height = 3.5,
            CornerRadius = new CornerRadius(2),
            Background = BrushFromHex("#FF6A00"),
            HorizontalAlignment = System.Windows.HorizontalAlignment.Left,
            Width = pct > 0 ? Math.Max(8, 218.0 * pct / 100.0) : 0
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
    private void Exit_Click(object sender, RoutedEventArgs e) => System.Windows.Application.Current.Shutdown();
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
