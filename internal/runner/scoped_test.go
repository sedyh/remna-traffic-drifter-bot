package runner

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sedyh/remna-traffic-drifter-bot/internal/check"
	"github.com/sedyh/remna-traffic-drifter-bot/internal/config"
	"github.com/sedyh/remna-traffic-drifter-bot/internal/panel"
)

func example(t *testing.T, url string) (*Runner, config.Snapshot, []panel.User) {
	t.Helper()
	now := time.Now().UTC()
	root := t.TempDir()
	r, err := New(config.Config{
		PanelURL: url, PageSize: 50, TelegramToken: "test-key",
		StatePath:         filepath.Join(root, "state.json"),
		SubscriptionsPath: filepath.Join(root, "subscriptions.json"), SubscriptionsMaxAge: 2 * time.Minute,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	data := config.Snapshot{Version: 1, GeneratedAt: now.Unix()}
	var users []panel.User
	end := now.Add(8 * time.Hour)
	last := now.Add(-3 * 24 * time.Hour)
	for i, typ := range []string{"primary", "partner", "separate_shop"} {
		id := int64(10 + i)
		rule := []string{"DAY:26h", "MONTH:33d", "MONTH_ROLLING:33d"}[i]
		data.Subscriptions = append(data.Subscriptions, config.Subscription{
			UserID: id, SubscriptionID: 7, BotID: int64(i), BotType: typ, BotName: typ + "_bot", PlanID: 1,
			Tag: "STANDARD", Rule: rule, ExpiresAt: end.Unix(),
		})
		users = append(users, panel.User{ID: id, Status: "ACTIVE", Username: "customer", Tag: "STANDARD",
			TrafficLimitBytes: 1000, TrafficLimitStrategy: "MONTH", ExpireAt: &end, LastTrafficResetAt: &last,
			UserTraffic: &panel.UserTraffic{UsedTrafficBytes: 5}})
	}
	writeCatalog(t, r, data)
	return r, data, users
}

func writeCatalog(t *testing.T, r *Runner, file config.Snapshot) {
	t.Helper()
	b, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.cfg.SubscriptionsPath, b, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestSharedTagAcrossBots(t *testing.T) {
	r, _, users := example(t, "")
	users[0].TrafficLimitStrategy = "DAY"
	issues, stats, err := r.evaluate(users, time.Now())
	if err != nil || stats != (coverage{Primary: 1, Partners: 1, Shops: 1}) || len(issues) != 2 {
		t.Fatal(stats, issues, err)
	}
	if issues[0].Kind != check.IssueStaleReset || issues[1].ExpectedStrategy != "MONTH_ROLLING" ||
		!strings.Contains(issues[1].Source, "@separate_shop_bot") || subject(issues[0]) == subject(issues[1]) {
		t.Fatal(issues)
	}
	if _, _, err := r.evaluate(append(users, users[1]), time.Now()); err == nil {
		t.Fatal("ambiguous response")
	}
}

func TestScopedExclusions(t *testing.T) {
	r, file, users := example(t, "")
	now := time.Now().UTC()
	expired := now.Add(-time.Hour)
	for _, change := range []func(*panel.User){
		func(u *panel.User) { u.TrafficLimitStrategy = "DAY"; u.LastTrafficResetAt = nil; u.CreatedAt = nil },
		func(u *panel.User) { u.ExpireAt = &expired }, func(u *panel.User) { u.ExpireAt = nil },
		func(u *panel.User) { u.Status = "DISABLED" }, func(u *panel.User) { u.TrafficLimitBytes = 0 },
		func(u *panel.User) { u.Tag = "" }, func(u *panel.User) { u.Tag = "UNKNOWN" }, func(u *panel.User) { u.ID = 90 },
	} {
		user := users[0]
		change(&user)
		issues, s, err := r.evaluate([]panel.User{user}, now)
		if err != nil || len(issues) != 0 || s.Primary != 0 {
			t.Fatal(s, issues, err)
		}
	}
	file.Subscriptions[0].ExpiresAt = now.Unix()
	file.Rejected = 1
	writeCatalog(t, r, file)
	issues, stats, err := r.evaluate(users[:1], now)
	if err != nil || len(issues) != 0 || !stats.incomplete() || stats.Missing != 2 || stats.Ineligible != 1 || stats.Rejected != 1 {
		t.Fatal(stats, issues, err)
	}
}

func TestScopedActions(t *testing.T) {
	for _, stale := range []bool{false, true} {
		var user panel.User
		var writes []string
		h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			if q.Method == "GET" {
				if q.URL.Path != "/api/users/10" {
					t.Error("wrong user")
				}
				json.NewEncoder(w).Encode(map[string]any{"response": user})
				return
			}
			writes = append(writes, q.Method+" "+q.URL.Path)
			if q.Method == "PATCH" {
				var patch map[string]any
				if err := json.NewDecoder(q.Body).Decode(&patch); err != nil || !reflect.DeepEqual(patch, map[string]any{"id": float64(10), "trafficLimitStrategy": "DAY"}) {
					t.Error(patch, err)
				}
			}
		}))
		defer h.Close()
		r, file, users := example(t, h.URL)
		user = users[0]
		want := "PATCH /api/users"
		if stale {
			user.TrafficLimitStrategy = "DAY"
			want = "POST /api/users/10/actions/reset-traffic"
		}
		issues, _, err := r.evaluate([]panel.User{user}, time.Now())
		if err != nil || len(issues) != 1 {
			t.Fatal(issues, err)
		}
		issue := issues[0]
		r.store.MarkNotified(subject(issue), issue.Kind)
		reject := func(action string) {
			t.Helper()
			if _, err := r.applyScoped(context.Background(), action, 10); err == nil {
				t.Fatal("unsafe button accepted")
			}
		}
		reject("f")
		reject("v1.invalid")
		renewed := user.ExpireAt.Add(time.Hour)
		user.ExpireAt = &renewed
		reject(issue.Action)
		user.ExpireAt = users[0].ExpireAt
		orig := file.Subscriptions[0]
		file.Subscriptions[0].PlanID++
		writeCatalog(t, r, file)
		reject(issue.Action)
		file.Subscriptions[0] = orig
		file.GeneratedAt -= 3600
		writeCatalog(t, r, file)
		reject(issue.Action)
		file.GeneratedAt += 3600
		writeCatalog(t, r, file)
		if _, err := r.applyScoped(context.Background(), issue.Action, 10); err != nil {
			t.Fatal(err)
		}
		reject(issue.Action)
		if !reflect.DeepEqual(writes, []string{want}) {
			t.Fatal(writes)
		}
	}
}

func TestCheckOnly(t *testing.T) {
	var users []panel.User
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Method != "GET" || q.URL.Path != "/api/users" {
			t.Error("unexpected request")
		}
		json.NewEncoder(w).Encode(map[string]any{"response": map[string]any{"users": users, "total": len(users)}})
	}))
	defer h.Close()
	r, _, rows := example(t, h.URL)
	users = rows
	if err := r.CheckOnly(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(r.cfg.StatePath); !os.IsNotExist(err) {
		t.Fatal("state written")
	}
}
