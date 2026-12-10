package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"time"

	"github.com/ArturInspector/unburn/internal/discover"
	"github.com/ArturInspector/unburn/internal/installer"
	"github.com/ArturInspector/unburn/internal/scanner"
	"github.com/ArturInspector/unburn/internal/server"
	"github.com/ArturInspector/unburn/internal/store"
	"github.com/ArturInspector/unburn/internal/tray"
)

func main() {
	cmd := "start"
	if len(os.Args) > 1 && os.Args[1][0] != '-' {
		cmd = os.Args[1]
	}

	switch cmd {
	case "install", "install-tray":
		if err := installer.Install(); err != nil {
			log.Fatalf("install failed: %v", err)
		}
		return
	case "uninstall":
		if err := installer.Uninstall(); err != nil {
			log.Fatalf("uninstall failed: %v", err)
		}
		return
	case "version", "-v", "--version":
		fmt.Println("unburn v0.5.0")
		return
	}

	st, err := store.Open("")
	if err != nil {
		log.Fatalf("failed to open local state: %v", err)
	}

	switch cmd {
	case "audit":
		runAudit(st)
	case "start", "serve":
		runServer(st)
	default:
		fmt.Println("Usage: unburn [start|audit|install|uninstall|version] [--no-open]")
	}
}

func runAudit(st *store.Store) {
	scan := scanner.ScanLocalLogs(scanner.Options{})
	for _, d := range discover.LocalDisk("", scan) {
		_, _, _ = st.UpsertDiscovered(store.DiscoverInput{
			PresetID:        d.PresetID,
			Provider:        d.Provider,
			DetectedPlan:    d.DetectedPlan,
			DetectionSource: "disk",
		})
	}
	eval := st.Evaluate(scan, time.Now())

	fmt.Println("\n🔥 UNBURN — Local AI Subscription Audit (Windows / macOS / Linux)")
	fmt.Println("──────────────────────────────────────────────────────────────────")
	fmt.Printf("Monthly plans:    $%.2f/mo\n", eval.Summary.TotalMonthlyUSD)
	fmt.Printf("Extracted (30d):  $%.2f\n", eval.Summary.TotalExtractedUSD)
	fmt.Printf("Burned / unused:  $%.2f (%d%%)\n\n", eval.Summary.TotalWastedUSD, eval.Summary.WastePct)

	for _, s := range eval.Subscriptions {
		extra := ""
		if s.Window5hRemainingMin != nil {
			extra = fmt.Sprintf(" | 5h reset in %dm", *s.Window5hRemainingMin)
		} else if s.DetectedCreditsRaw != "" {
			extra = fmt.Sprintf(" | live: %s", s.DetectedCreditsRaw)
		}
		fmt.Printf("• %-24s | $%3.0f/mo | %3d%% (~$%.2f) | %-10s%s\n",
			s.Name, s.MonthlyUSD, s.UtilizationPct, s.ExtractedUSD, s.Verdict, extra)
		fmt.Printf("  ↳ %s\n", s.Recommendation)
	}

	if len(eval.Alerts) > 0 {
		fmt.Println("\n⚠️  PRE-RENEWAL ALERTS:")
		for _, a := range eval.Alerts {
			fmt.Printf("  - %s\n", a.Message)
		}
	}
	fmt.Println("\nRun `unburn start` to launch the local dashboard & Chrome/Edge/Brave extension bridge.")
}

func runServer(st *store.Store) {
	port := os.Getenv("UNBURN_PORT")
	if port == "" {
		port = "4242"
	}
	addr := "127.0.0.1:" + port

	srv := server.New(st, scanner.Options{})
	stop := make(chan struct{})
	defer close(stop)
	srv.StartScheduler(stop)

	url := "http://" + addr
	tray.Start(srv, url, stop)
	fmt.Printf("\n🔥 Unburn running at %s (%s/%s)\n", url, runtime.GOOS, runtime.GOARCH)
	fmt.Printf("   • 100%% local — zero cloud tracking, zero credential custody\n")
	fmt.Printf("   • Browser extension bridge ready at %s/api/telemetry/ping\n", url)
	fmt.Printf("   • P2P Swap & OpenAI router ready at %s/v1/chat/completions\n", url)
	fmt.Printf("   • Press Ctrl+C to stop\n\n")

	if !slices.Contains(os.Args, "--no-open") {
		openBrowser(url)
	}

	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Fatal(httpSrv.ListenAndServe())
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
