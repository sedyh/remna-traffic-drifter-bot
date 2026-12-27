package runner

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/sedyh/remna-traffic-drifter-bot/internal/check"
	"github.com/sedyh/remna-traffic-drifter-bot/internal/config"
	"github.com/sedyh/remna-traffic-drifter-bot/internal/notify"
	"github.com/sedyh/remna-traffic-drifter-bot/internal/panel"
)

type coverage struct {
	Primary, Partners, Shops                   int
	Missing, Ineligible, TagMismatch, Rejected int
}

func (c coverage) incomplete() bool {
	return c.Missing+c.TagMismatch+c.Rejected > 0
}

// Scope the button and deduplication to this issue, including the last reset.
// Changed bindings invalidate the button even when the new plan uses the same tag.
func (r *Runner) action(sub config.Subscription, u panel.User, kind string) string {
	mac := hmac.New(sha256.New, []byte(r.cfg.TelegramToken))
	json.NewEncoder(mac).Encode([]any{sub, kind, u.CreatedAt, u.ExpireAt, u.LastTrafficResetAt, u.TrafficLimitStrategy, u.TrafficLimitBytes})
	return "v1." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:16])
}

func (r *Runner) scopedIssue(u panel.User, sub config.Subscription, now time.Time, counts *coverage) *check.Issue {
	if u.ID != sub.UserID || u.TrafficLimitBytes <= 0 || now.Unix() >= sub.ExpiresAt ||
		(u.Status != "ACTIVE" && u.Status != "LIMITED") || u.ExpireAt == nil || !now.Before(*u.ExpireAt) {
		counts.Ineligible++
		return nil
	}
	if !strings.EqualFold(strings.TrimSpace(u.Tag), strings.TrimSpace(sub.Tag)) {
		counts.TagMismatch++
		return nil
	}
	// Usage alone does not establish that a reset is overdue.
	if u.TrafficLimitStrategy == sub.Policy.Strategy && u.HasUsedTraffic() && u.LastTrafficResetAt == nil && u.CreatedAt == nil {
		counts.Ineligible++
		return nil
	}
	switch sub.BotType {
	case "primary":
		counts.Primary++
	case "partner":
		counts.Partners++
	case "separate_shop":
		counts.Shops++
	}
	opts := check.Options{
		Now: now, TagRules: map[string]check.TagRule{strings.ToUpper(strings.TrimSpace(u.Tag)): sub.Policy},
	}
	issues := check.Run([]panel.User{u}, opts)
	if len(issues) == 0 {
		return nil
	}
	issue := issues[0]
	issue.Source = fmt.Sprintf("%s @%s · plan %d", sub.BotType, sub.BotName, sub.PlanID)
	issue.Action = r.action(sub, u, issue.Kind)
	return &issue
}

func (r *Runner) evaluate(users []panel.User, now time.Time) ([]check.Issue, coverage, error) {
	if r.cfg.SubscriptionsPath == "" {
		return check.Run(users, r.checkOptions(now)), coverage{}, nil
	}
	catalog, err := r.cfg.LoadCatalog(now)
	if err != nil {
		return nil, coverage{}, err
	}
	counts := coverage{Rejected: catalog.Rejected, Missing: len(catalog.Users)}
	var issues []check.Issue
	seen := make(map[int64]bool)
	for _, user := range users {
		sub, ok := catalog.Users[user.ID]
		if !ok {
			continue
		}
		if seen[user.ID] {
			return nil, coverage{}, fmt.Errorf("duplicate user in panel response")
		}
		seen[user.ID] = true
		counts.Missing--
		if issue := r.scopedIssue(user, sub, now, &counts); issue != nil {
			issues = append(issues, *issue)
		}
	}
	return issues, counts, nil
}

func subject(issue check.Issue) string {
	if issue.Action != "" {
		return notify.EncodeCallback(issue.Action, issue.UserID)
	}
	return issue.Username
}
