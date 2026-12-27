package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/sedyh/remna-traffic-drifter-bot/internal/check"
)

// A snapshot is produced by a trusted billing adapter, outside the bot.
// Reject the whole file on malformed or ambiguous input. Never fall back to tags.
type Snapshot struct {
	Version       int            `json:"version"`
	GeneratedAt   int64          `json:"generated_at"`
	Rejected      int            `json:"rejected"`
	Subscriptions []Subscription `json:"subscriptions"`
}

type Subscription struct {
	UserID         int64         `json:"user_id"`
	SubscriptionID int64         `json:"subscription_id"`
	BotID          int64         `json:"bot_id"`
	BotType        string        `json:"bot_type"`
	BotName        string        `json:"bot_name"`
	PlanID         int64         `json:"plan_id"`
	Tag            string        `json:"tag"`
	Rule           string        `json:"rule"`
	ExpiresAt      int64         `json:"expires_at"`
	Policy         check.TagRule `json:"-"`
}

type Catalog struct {
	Users    map[int64]Subscription
	Rejected int
}

var botNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_]{1,64}$`)

func (cfg Config) LoadCatalog(now time.Time) (Catalog, error) {
	raw, err := os.ReadFile(cfg.SubscriptionsPath)
	if err != nil {
		return Catalog{}, err
	}
	var file Snapshot
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil || dec.Decode(new(any)) != io.EOF ||
		file.Version != 1 || file.Subscriptions == nil || file.Rejected < 0 {
		return Catalog{}, fmt.Errorf("invalid subscription snapshot")
	}
	age := now.Sub(time.Unix(file.GeneratedAt, 0))
	if file.GeneratedAt <= 0 || age < -30*time.Second || age > cfg.SubscriptionsMaxAge {
		return Catalog{}, fmt.Errorf("subscription snapshot outside freshness window")
	}

	bots := make(map[int64][2]string)
	names := make(map[string]int64)
	subs := make(map[[2]int64]bool)
	users := make(map[int64]Subscription, len(file.Subscriptions))
	for i, sub := range file.Subscriptions {
		key := [2]int64{sub.BotID, sub.SubscriptionID}
		label := [2]string{sub.BotType, sub.BotName}
		bot, knownName := names[strings.ToLower(sub.BotName)]
		current, knownBot := bots[sub.BotID]
		_, knownUser := users[sub.UserID]
		validBot := sub.BotID == 0 && sub.BotType == "primary" ||
			sub.BotID > 0 && (sub.BotType == "partner" || sub.BotType == "separate_shop")
		policy, err := parseUntaggedRule(sub.Rule)
		if !validBot || !botNamePattern.MatchString(sub.BotName) || sub.UserID <= 0 ||
			sub.SubscriptionID <= 0 || sub.PlanID <= 0 || sub.ExpiresAt <= 0 || strings.TrimSpace(sub.Tag) == "" ||
			knownUser || subs[key] || knownBot && label != current || knownName && bot != sub.BotID ||
			err != nil || !check.HasScheduledReset(policy.Strategy) || policy.StaleAfter <= 0 {
			return Catalog{}, fmt.Errorf("invalid or ambiguous subscription at index %d", i)
		}
		sub.Policy = policy
		users[sub.UserID] = sub
		subs[key] = true
		bots[sub.BotID] = label
		names[strings.ToLower(sub.BotName)] = sub.BotID
	}
	return Catalog{Users: users, Rejected: file.Rejected}, nil
}
