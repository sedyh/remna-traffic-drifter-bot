package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadCatalog(t *testing.T) {
	now := time.Unix(2000, 0)
	cfg := Config{SubscriptionsPath: filepath.Join(t.TempDir(), "catalog.json"), SubscriptionsMaxAge: time.Minute}
	const row = `{"user_id":1,"subscription_id":17,"bot_id":2,"bot_type":"partner","bot_name":"example_bot","plan_id":9,"tag":"STANDARD","rule":"MONTH:34d","expires_at":3000}`
	const valid = `{"version":1,"generated_at":1999,"subscriptions":[` + row + `]}`
	other := strings.Replace(row, `"user_id":1`, `"user_id":2`, 1)
	otherSub := strings.Replace(other, `"subscription_id":17`, `"subscription_id":18`, 1)
	for name, input := range map[string]string{
		"valid":                  valid,
		"empty":                  strings.Replace(valid, row, "", 1),
		"truncated":              valid[:len(valid)-1],
		"trailing":               valid + "{}",
		"stale":                  strings.Replace(valid, "1999", "1800", 1),
		"future":                 strings.Replace(valid, "1999", "2050", 1),
		"version":                strings.Replace(valid, "version\":1", "version\":2", 1),
		"missing array":          strings.Replace(valid, "["+row+"]", "null", 1),
		"wrong bot":              strings.Replace(valid, "partner", "primary", 1),
		"duplicate user":         strings.Replace(valid, row, row+","+row, 1),
		"duplicate subscription": strings.Replace(valid, row, row+","+other, 1),
		"inconsistent bot":       strings.Replace(valid, row, row+","+strings.Replace(otherSub, "example_bot", "different_bot", 1), 1),
		"no rule":                strings.Replace(valid, "MONTH:34d", "", 1),
		"missing threshold":      strings.Replace(valid, "MONTH:34d", "MONTH", 1),
		"bad threshold":          strings.Replace(valid, "MONTH:34d", "MONTH:-1h", 1),
		"no reset":               strings.Replace(valid, "MONTH:34d", "NO_RESET:34d", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(cfg.SubscriptionsPath, []byte(input), 0600); err != nil {
				t.Fatal(err)
			}
			catalog, err := cfg.LoadCatalog(now)
			switch name {
			case "valid":
				if err != nil || catalog.Users[1].Policy.StaleAfter != 34*24*time.Hour {
					t.Fatal(catalog, err)
				}
			case "empty":
				if err != nil || len(catalog.Users) != 0 {
					t.Fatal(catalog, err)
				}
			default:
				if err == nil {
					t.Fatal("accepted invalid snapshot")
				}
			}
		})
	}
}

func TestExclusiveCatalog(t *testing.T) {
	for k, v := range map[string]string{"PANEL_URL": "https://panel.example.org", "PANEL_TOKEN": "fake", "TELEGRAM_BOT_TOKEN": "fake",
		"TELEGRAM_CHAT_IDS": "123", "TAG_RULES": "", "SUBSCRIPTIONS_PATH": "/catalog/current.json", "SUBSCRIPTIONS_MAX_AGE": "2m"} {
		t.Setenv(k, v)
	}
	cfg, err := Load()
	if err != nil || cfg.WatchUntaggedLimited || cfg.SubscriptionsMaxAge != 2*time.Minute {
		t.Fatal(err)
	}
	t.Setenv("TAG_RULES", "EXAMPLE:DAY")
	if _, err := Load(); err == nil {
		t.Fatal("accepted ambiguous configuration")
	}
	t.Setenv("TAG_RULES", "")
	t.Setenv("SUBSCRIPTIONS_MAX_AGE", "0s")
	if _, err := Load(); err == nil {
		t.Fatal("accepted invalid freshness window")
	}
}
