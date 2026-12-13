package discover

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type BrowserActivity struct {
	PresetID     string
	Provider     string
	Plan         string
	Domain       string
	Visits30d    int
	ActiveDays   int
	ActiveSec30d int64
	LastSeenUnix int64
}

const chromeEpochOffsetSec = int64(11644473600)

func firefoxProfileDBs(homeDir string) []string {
	var roots []string
	switch runtime.GOOS {
	case "darwin":
		roots = []string{filepath.Join(homeDir, "Library", "Application Support", "Firefox", "Profiles")}
	case "windows":
		if appData := os.Getenv("APPDATA"); appData != "" {
			roots = []string{filepath.Join(appData, "Mozilla", "Firefox", "Profiles")}
		}
	default:
		roots = []string{
			filepath.Join(homeDir, ".mozilla", "firefox"),
			filepath.Join(homeDir, "snap", "firefox", "common", ".mozilla", "firefox"),
		}
	}

	var dbs []string
	for _, r := range roots {
		entries, err := os.ReadDir(r)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			p := filepath.Join(r, e.Name(), "places.sqlite")
			if info, err := os.Stat(p); err == nil && info.Size() > 0 && info.Size() < 128*1024*1024 {
				dbs = append(dbs, p)
			}
		}
	}
	return dbs
}

func copyToTempReadOnly(src string) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()

	tmp, err := os.CreateTemp("", "unburn-hist-*.sqlite")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	_ = tmp.Close()
	return tmpPath, nil
}

func ScanBrowserHistoryTelemetry(homeDir string) []BrowserActivity {
	if homeDir == "" {
		var err error
		homeDir, err = os.UserHomeDir()
		if err != nil {
			return nil
		}
	}

	now := time.Now()
	cutoffUnix := now.Add(-30 * 24 * time.Hour).Unix()
	chromeCutoff := (cutoffUnix + chromeEpochOffsetSec) * 1_000_000
	firefoxCutoff := cutoffUnix * 1_000_000

	type agg struct {
		rule      browserRule
		visits    int
		durUs     int64
		lastUnix  int64
		days      int
	}
	byProv := map[string]*agg{}

	allRules := append([]browserRule{}, browserAIRules...)
	allRules = append(allRules,
		browserRule{presetID: "claude-pro", provider: "claude", plan: "Claude", domains: []string{"claude.ai"}, minHits: 3},
		browserRule{presetID: "chatgpt-plus", provider: "openai", plan: "ChatGPT", domains: []string{"chatgpt.com"}, minHits: 3},
	)

	for _, prof := range browserProfileRoots(homeDir) {
		histPath := filepath.Join(prof, "History")
		info, err := os.Stat(histPath)
		if err != nil || info.Size() == 0 || info.Size() > 128*1024*1024 {
			continue
		}
		tmp, err := copyToTempReadOnly(histPath)
		if err != nil {
			continue
		}
		db, err := sql.Open("sqlite", tmp+"?mode=ro")
		if err == nil {
			for _, rule := range allRules {
				conds := make([]string, len(rule.domains))
				args := make([]any, 0, len(rule.domains)+1)
				for i, d := range rule.domains {
					conds[i] = "u.url LIKE ?"
					args = append(args, "%"+d+"%")
				}
				args = append(args, chromeCutoff)
				q := "SELECT COUNT(*), COALESCE(SUM(v.visit_duration),0), COALESCE(MAX(v.visit_time),0), COUNT(DISTINCT (v.visit_time / 86400000000)) FROM visits v JOIN urls u ON v.url = u.id WHERE (" + strings.Join(conds, " OR ") + ") AND v.visit_time >= ?"
				var cnt, days int
				var durUs, lastChrome int64
				if err := db.QueryRow(q, args...).Scan(&cnt, &durUs, &lastChrome, &days); err == nil && cnt > 0 {
					lastU := (lastChrome / 1_000_000) - chromeEpochOffsetSec
					cur := byProv[rule.provider]
					if cur == nil {
						cur = &agg{rule: rule}
						byProv[rule.provider] = cur
					}
					cur.visits += cnt
					cur.durUs += durUs
					if days > cur.days {
						cur.days = days
					}
					if lastU > cur.lastUnix {
						cur.lastUnix = lastU
					}
				}
			}
			_ = db.Close()
		}
		_ = os.Remove(tmp)
	}

	for _, placesPath := range firefoxProfileDBs(homeDir) {
		tmp, err := copyToTempReadOnly(placesPath)
		if err != nil {
			continue
		}
		db, err := sql.Open("sqlite", tmp+"?mode=ro")
		if err == nil {
			for _, rule := range allRules {
				conds := make([]string, len(rule.domains))
				args := make([]any, 0, len(rule.domains)+1)
				for i, d := range rule.domains {
					conds[i] = "p.url LIKE ?"
					args = append(args, "%"+d+"%")
				}
				args = append(args, firefoxCutoff)
				q := "SELECT COUNT(*), COALESCE(MAX(h.visit_date),0), COUNT(DISTINCT (h.visit_date / 86400000000)) FROM moz_historyvisits h JOIN moz_places p ON h.place_id = p.id WHERE (" + strings.Join(conds, " OR ") + ") AND h.visit_date >= ?"
				var cnt, days int
				var lastFF int64
				if err := db.QueryRow(q, args...).Scan(&cnt, &lastFF, &days); err == nil && cnt > 0 {
					lastU := lastFF / 1_000_000
					cur := byProv[rule.provider]
					if cur == nil {
						cur = &agg{rule: rule}
						byProv[rule.provider] = cur
					}
					cur.visits += cnt
					if days > cur.days {
						cur.days = days
					}
					if lastU > cur.lastUnix {
						cur.lastUnix = lastU
					}
				}
			}
			_ = db.Close()
		}
		_ = os.Remove(tmp)
	}

	var out []BrowserActivity
	for _, a := range byProv {
		if a.visits < a.rule.minHits {
			continue
		}
		sec := a.durUs / 1_000_000
		maxReasonable := int64(a.visits) * 900
		if sec > maxReasonable {
			sec = maxReasonable
		}
		minEst := int64(a.visits) * 120
		if minEst > sec {
			sec = minEst
		}
		out = append(out, BrowserActivity{
			PresetID:     a.rule.presetID,
			Provider:     a.rule.provider,
			Plan:         a.rule.plan,
			Domain:       a.rule.domains[0],
			Visits30d:    a.visits,
			ActiveDays:   a.days,
			ActiveSec30d: sec,
			LastSeenUnix: a.lastUnix,
		})
	}
	return out
}
