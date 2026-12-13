//go:build linux

package tray

import (
	"embed"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ArturInspector/unburn/desktop/gnome"
	"github.com/ArturInspector/unburn/internal/server"
	"github.com/ArturInspector/unburn/internal/ui"
	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

//go:embed icons/*.png
var trayIconsFS embed.FS

type px struct {
	W, H int32
	Data []byte
}

type menuLayout struct {
	ID       int32
	Props    map[string]dbus.Variant
	Children []dbus.Variant
}

type sniItem struct {
	srv      *server.Server
	url      string
	conn     *dbus.Conn
	props    *prop.Properties
	mu       sync.Mutex
	revision uint32
}

func (s *sniItem) Activate(x, y int32) *dbus.Error {
	openMiniWindow(s.url + "/mini")
	return nil
}

func (s *sniItem) SecondaryActivate(x, y int32) *dbus.Error {
	openURL(s.url)
	return nil
}

func (s *sniItem) ContextMenu(x, y int32) *dbus.Error {
	return nil
}

func (s *sniItem) Scroll(delta int32, orientation string) *dbus.Error {
	return nil
}

type dbusMenu struct {
	item *sniItem
}

func providerKey(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "antigravity":
		return "antigravity"
	case "claude", "anthropic":
		return "claude"
	case "openai", "codex", "chatgpt":
		return "openai"
	case "gemini", "google":
		return "gemini"
	case "higgsfield":
		return "higgsfield"
	case "runway":
		return "runway"
	case "kling":
		return "kling"
	case "midjourney":
		return "midjourney"
	case "suno":
		return "suno"
	case "openrouter":
		return "openrouter"
	case "cursor":
		return "cursor"
	case "grok", "xai":
		return "grok"
	case "elevenlabs":
		return "elevenlabs"
	case "perplexity":
		return "perplexity"
	case "deepseek":
		return "deepseek"
	case "fal":
		return "fal"
	case "replicate":
		return "replicate"
	case "windsurf":
		return "windsurf"
	case "copilot", "github-copilot":
		return "copilot"
	default:
		return "unburn"
	}
}

func providerIconName(provider string) string {
	k := providerKey(provider)
	if k == "unburn" {
		return "unburn"
	}
	return "unburn-" + k
}

func providerIconPNG(provider string) []byte {
	k := providerKey(provider)
	if data, err := trayIconsFS.ReadFile("icons/" + k + ".png"); err == nil {
		return data
	}
	if data, err := trayIconsFS.ReadFile("icons/unburn.png"); err == nil {
		return data
	}
	return nil
}

func shortProviderTag(provider, name string) string {
	switch providerKey(provider) {
	case "antigravity":
		return "AGY"
	case "claude":
		return "CLAUDE"
	case "openai":
		return "CODEX"
	case "cursor":
		return "CURSOR"
	case "higgsfield":
		return "HIGGS"
	case "runway":
		return "RUNWAY"
	case "kling":
		return "KLING"
	case "suno":
		return "SUNO"
	case "openrouter":
		return "OR"
	case "grok":
		return "GROK"
	case "elevenlabs":
		return "11LABS"
	case "perplexity":
		return "PPLX"
	case "deepseek":
		return "DS"
	case "fal":
		return "FAL"
	case "replicate":
		return "REPL"
	case "windsurf":
		return "SURF"
	case "copilot":
		return "COPILOT"
	}
	clean := strings.ToUpper(strings.TrimSpace(strings.Split(name, "($")[0]))
	if fields := strings.Fields(clean); len(fields) > 0 {
		if len(fields[0]) > 6 {
			return fields[0][:6]
		}
		return fields[0]
	}
	return "AI"
}

func fmtResetMin(min int) string {
	if min <= 0 {
		return "SOON"
	}
	if min < 60 {
		return fmt.Sprintf("%dM", min)
	}
	h := min / 60
	m := min % 60
	if m == 0 {
		return fmt.Sprintf("%dH", h)
	}
	return fmt.Sprintf("%dH %dM", h, m)
}

func (m *dbusMenu) GetLayout(parentId int32, recursionDepth int32, propertyNames []string) (uint32, menuLayout, *dbus.Error) {
	ov := m.item.srv.Overview()
	m.item.mu.Lock()
	rev := m.item.revision
	m.item.mu.Unlock()

	headerText := "UNBURN  LOCAL AI QUOTAS"
	for _, sub := range ov.Subscriptions {
		if sub.Window5hPct != nil && sub.Window5hRemainingMin != nil {
			nm := strings.ToUpper(strings.TrimSpace(strings.Split(sub.Name, "($")[0]))
			headerText = fmt.Sprintf("%s  %d%% USED  RESETS IN %s", nm, *sub.Window5hPct, fmtResetMin(*sub.Window5hRemainingMin))
			break
		}
	}

	children := []dbus.Variant{
		dbus.MakeVariant(menuLayout{
			ID: 1,
			Props: map[string]dbus.Variant{
				"label":   dbus.MakeVariant(headerText),
				"enabled": dbus.MakeVariant(false),
			},
		}),
		dbus.MakeVariant(menuLayout{
			ID:    2,
			Props: map[string]dbus.Variant{"type": dbus.MakeVariant("separator")},
		}),
	}

	nextID := int32(10)
	for i, sub := range ov.Subscriptions {
		if i >= 12 {
			break
		}
		name := strings.ToUpper(strings.TrimSpace(strings.Split(sub.Name, "($")[0]))
		status := fmt.Sprintf("%d%% USED (%dD LEFT)", sub.UtilizationPct, sub.DaysUntilRenewal)
		if sub.Window5hPct != nil {
			status = fmt.Sprintf("%d%% 5H USED | %d%% 7D", *sub.Window5hPct, sub.UtilizationPct)
		} else if sub.DetectedCreditsRaw != "" {
			status = strings.ToUpper(sub.DetectedCreditsRaw)
		} else if sub.CLISource != "" && sub.UtilizationPct >= 90 {
			status = fmt.Sprintf("%d%% LIMIT HIT", sub.UtilizationPct)
		} else if sub.MonthlyUSD == 0 && sub.CLISource == "" {
			if sub.WebSessions30d > 0 {
				if sub.IdleDays != nil && *sub.IdleDays >= 7 {
					status = fmt.Sprintf("%d VISITS | IDLE %dD", sub.WebSessions30d, *sub.IdleDays)
				} else {
					status = fmt.Sprintf("%d VISITS (30D)", sub.WebSessions30d)
				}
			} else {
				status = "NO PLAN SET"
			}
		} else if sub.IdleDays != nil && *sub.IdleDays >= 7 {
			status = fmt.Sprintf("%d%% USED | IDLE %dD", sub.UtilizationPct, *sub.IdleDays)
		}
		rowProps := map[string]dbus.Variant{
			"label": dbus.MakeVariant(fmt.Sprintf("%s  %s", name, status)),
		}
		if pngData := providerIconPNG(sub.Provider); len(pngData) > 0 {
			rowProps["icon-data"] = dbus.MakeVariant(pngData)
		}
		children = append(children, dbus.MakeVariant(menuLayout{
			ID:    nextID,
			Props: rowProps,
		}))
		nextID++
	}

	children = append(children,
		dbus.MakeVariant(menuLayout{
			ID:    50,
			Props: map[string]dbus.Variant{"type": dbus.MakeVariant("separator")},
		}),
		dbus.MakeVariant(menuLayout{
			ID:    98,
			Props: map[string]dbus.Variant{"label": dbus.MakeVariant("UNBURN MARKET ↗")},
		}),
		dbus.MakeVariant(menuLayout{
			ID:    99,
			Props: map[string]dbus.Variant{"label": dbus.MakeVariant("MINI WIDGET")},
		}),
		dbus.MakeVariant(menuLayout{
			ID:    100,
			Props: map[string]dbus.Variant{"label": dbus.MakeVariant("QUOTAS ↗")},
		}),
		dbus.MakeVariant(menuLayout{
			ID:    101,
			Props: map[string]dbus.Variant{"label": dbus.MakeVariant("RESCAN")},
		}),
	)

	root := menuLayout{
		ID:       0,
		Props:    map[string]dbus.Variant{"children-display": dbus.MakeVariant("submenu")},
		Children: children,
	}
	return rev, root, nil
}

func (m *dbusMenu) GetGroupProperties(ids []int32, propertyNames []string) ([]struct {
	ID    int32
	Props map[string]dbus.Variant
}, *dbus.Error) {
	return nil, nil
}

func (m *dbusMenu) GetProperty(id int32, name string) (dbus.Variant, *dbus.Error) {
	return dbus.MakeVariant(""), nil
}

func (m *dbusMenu) Event(id int32, eventId string, data dbus.Variant, timestamp uint32) *dbus.Error {
	if eventId != "clicked" {
		return nil
	}
	switch {
	case id == 98:
		openURL("http://127.0.0.1:4243/")
	case id == 99:
		openMiniWindow(m.item.url + "/mini")
	case id == 100:
		openURL(m.item.url)
	case id == 101:
		go m.item.srv.RunLocalDiscovery()
	case id >= 10 && id < 50:
		openURL(m.item.url)
	}
	return nil
}

func (m *dbusMenu) EventGroup(events []struct {
	ID        int32
	EventID   string
	Data      dbus.Variant
	Timestamp uint32
}) ([]int32, *dbus.Error) {
	for _, ev := range events {
		_ = m.Event(ev.ID, ev.EventID, ev.Data, ev.Timestamp)
	}
	return nil, nil
}

func (m *dbusMenu) AboutToShow(id int32) (bool, *dbus.Error) {
	m.item.bumpMenu()
	return true, nil
}

func (m *dbusMenu) AboutToShowGroup(ids []int32) ([]int32, []int32, *dbus.Error) {
	return nil, nil, nil
}

func (s *sniItem) bumpMenu() {
	s.mu.Lock()
	s.revision++
	rev := s.revision
	s.mu.Unlock()
	_ = s.conn.Emit(dbus.ObjectPath("/MenuBar"), "com.canonical.dbusmenu.LayoutUpdated", rev, int32(0))
}

func ensureIconThemeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	dir := filepath.Join(home, ".unburn", "icons")
	_ = os.MkdirAll(dir, 0o755)
	if data, err := gnome.ExtensionFS.ReadFile("unburn@unburn.app/unburn-flame.svg"); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "unburn.svg"), data, 0o644)
	}
	if entries, err := ui.LogosFS.ReadDir("logos"); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			raw, err := ui.LogosFS.ReadFile("logos/" + e.Name())
			if err != nil {
				continue
			}
			if strings.HasSuffix(e.Name(), ".svg") {
				s := string(raw)
				s = strings.ReplaceAll(s, `height="1em"`, `height="24"`)
				s = strings.ReplaceAll(s, `width="1em"`, `width="24"`)
				raw = []byte(s)
			}
			_ = os.WriteFile(filepath.Join(dir, "unburn-"+e.Name()), raw, 0o644)
		}
	}
	return dir
}

func flamePixmap() []px {
	const sz = 24
	buf := make([]byte, sz*sz*4)
	cx, cy := 12.0, 13.5
	for y := 0; y < sz; y++ {
		for x := 0; x < sz; x++ {
			dx := (float64(x) + 0.5 - cx) / 7.5
			dy := (float64(y) + 0.5 - cy) / 9.5
			taper := 1.0 - math.Max(0, -dy)*0.72
			if taper < 0.15 {
				taper = 0.15
			}
			r := (dx*dx)/(taper*taper) + dy*dy
			inner := ((dx-0.12)*(dx-0.12))/0.22 + ((dy-0.28)*(dy-0.28))/0.30
			if r <= 1.0 && inner > 0.45 {
				off := (y*sz + x) * 4
				buf[off+0] = 0xFF
				buf[off+1] = 0xFF
				buf[off+2] = 0x6A
				buf[off+3] = 0x00
			}
		}
	}
	return []px{{W: sz, H: sz, Data: buf}}
}

func Start(srv *server.Server, dashURL string, stop <-chan struct{}) {
	go func() {
		conn, err := dbus.SessionBus()
		if err != nil {
			return
		}
		defer conn.Close()

		busName := fmt.Sprintf("org.kde.StatusNotifierItem-%d-1", os.Getpid())
		if _, err := conn.RequestName(busName, dbus.NameFlagDoNotQueue); err != nil {
			return
		}

		item := &sniItem{srv: srv, url: dashURL, conn: conn, revision: 1}
		menu := &dbusMenu{item: item}

		iconDir := ensureIconThemeDir()
		fallbackPixmap := flamePixmap()
		if iconDir != "" {
			fallbackPixmap = []px{}
		}
		propsSpec := map[string]map[string]*prop.Prop{
			"org.kde.StatusNotifierItem": {
				"Category":           {Value: "ApplicationStatus"},
				"Id":                 {Value: "unburn"},
				"Title":              {Value: "UNBURN"},
				"Status":             {Value: "Active"},
				"IconName":           {Value: "unburn"},
				"IconThemePath":      {Value: iconDir},
				"IconPixmap":         {Value: fallbackPixmap},
				"ItemIsMenu":         {Value: true},
				"Menu":               {Value: dbus.ObjectPath("/MenuBar")},
				"XAyatanaLabel":      {Value: "UNBURN"},
				"XAyatanaLabelGuide": {Value: "100% used"},
			},
		}
		p, err := prop.Export(conn, dbus.ObjectPath("/StatusNotifierItem"), propsSpec)
		if err != nil {
			return
		}
		item.props = p

		menuPropsSpec := map[string]map[string]*prop.Prop{
			"com.canonical.dbusmenu": {
				"Version":       {Value: uint32(3)},
				"TextDirection": {Value: "ltr"},
				"Status":        {Value: "normal"},
				"IconThemePath": {Value: []string{iconDir}},
			},
		}
		_, _ = prop.Export(conn, dbus.ObjectPath("/MenuBar"), menuPropsSpec)

		_ = conn.Export(item, dbus.ObjectPath("/StatusNotifierItem"), "org.kde.StatusNotifierItem")
		_ = conn.Export(menu, dbus.ObjectPath("/MenuBar"), "com.canonical.dbusmenu")
		_ = conn.Export(introspect.NewIntrospectable(&introspect.Node{
			Name: "/StatusNotifierItem",
			Interfaces: []introspect.Interface{
				introspect.IntrospectData,
				prop.IntrospectData,
				{
					Name:    "org.kde.StatusNotifierItem",
					Methods: introspect.Methods(item),
				},
			},
		}), dbus.ObjectPath("/StatusNotifierItem"), "org.freedesktop.DBus.Introspectable")
		_ = conn.Export(introspect.NewIntrospectable(&introspect.Node{
			Name: "/MenuBar",
			Interfaces: []introspect.Interface{
				introspect.IntrospectData,
				prop.IntrospectData,
				{
					Name:    "com.canonical.dbusmenu",
					Methods: introspect.Methods(menu),
				},
			},
		}), dbus.ObjectPath("/MenuBar"), "org.freedesktop.DBus.Introspectable")

		watcher := conn.Object("org.kde.StatusNotifierWatcher", dbus.ObjectPath("/StatusNotifierWatcher"))
		_ = watcher.Call("org.kde.StatusNotifierWatcher.RegisterStatusNotifierItem", 0, busName).Err

		rotIdx := 0
		tickCount := 0
		updateIndicator := func() {
			ov := srv.Overview()
			icon := "unburn"
			lbl := "UNBURN"
			var measured []int
			for i, sub := range ov.Subscriptions {
				if sub.Window5hPct != nil || sub.DetectedCreditsRaw != "" || sub.CLISource != "" {
					measured = append(measured, i)
				}
			}
			if len(measured) > 0 {
				sub := ov.Subscriptions[measured[rotIdx%len(measured)]]
				rotIdx++
				icon = providerIconName(sub.Provider)
				pct := sub.UtilizationPct
				if sub.Window5hPct != nil {
					pct = *sub.Window5hPct
				}
				var readout string
				if sub.Window5hPct != nil {
					readout = fmt.Sprintf("%d%% used", pct)
				} else if sub.DetectedCreditsRaw != "" {
					readout = strings.ToLower(sub.DetectedCreditsRaw)
				} else {
					readout = fmt.Sprintf("%d%% used", pct)
				}
				if icon == "unburn" {
					lbl = fmt.Sprintf("%s %s", shortProviderTag(sub.Provider, sub.Name), readout)
				} else {
					lbl = readout
				}
			}
			p.SetMust("org.kde.StatusNotifierItem", "IconName", icon)
			_ = conn.Emit(dbus.ObjectPath("/StatusNotifierItem"), "org.kde.StatusNotifierItem.NewIcon")
			p.SetMust("org.kde.StatusNotifierItem", "XAyatanaLabel", lbl)
			_ = conn.Emit(dbus.ObjectPath("/StatusNotifierItem"), "org.kde.StatusNotifierItem.XAyatanaNewLabel", lbl, "100% used")
			if tickCount%5 == 0 {
				item.bumpMenu()
			}
			tickCount++
		}
		updateIndicator()

		ticker := time.NewTicker(4 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				updateIndicator()
			}
		}
	}()
}

func openURL(u string) {
	_ = exec.Command("xdg-open", u).Start()
}

func openMiniWindow(u string) {
	for _, bin := range []string{"google-chrome", "chromium", "chromium-browser", "brave-browser"} {
		if path, err := exec.LookPath(bin); err == nil {
			_ = exec.Command(path, "--app="+u, "--window-size=316,470", "--new-window").Start()
			return
		}
	}
	openURL(u)
}
