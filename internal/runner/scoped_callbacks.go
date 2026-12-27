package runner

import (
	"context"
	"crypto/hmac"
	"fmt"
	"strings"
	"time"

	"github.com/sedyh/remna-traffic-drifter-bot/internal/check"
	"github.com/sedyh/remna-traffic-drifter-bot/internal/notify"
)

func (r *Runner) applyScoped(ctx context.Context, action string, id int64) (*check.Issue, error) {
	if !strings.HasPrefix(action, "v1.") {
		return nil, fmt.Errorf("obsolete button")
	}
	user, err := r.panel.GetUser(ctx, id)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	catalog, err := r.cfg.LoadCatalog(now)
	if err != nil {
		return nil, err
	}
	sub, ok := catalog.Users[id]
	if !ok || user.ID != id {
		return nil, fmt.Errorf("subscription unavailable")
	}
	issue := r.scopedIssue(user, sub, now, &coverage{})
	if issue == nil || !hmac.Equal([]byte(issue.Action), []byte(action)) || r.store.ShouldNotify(subject(*issue), issue.Kind) {
		return nil, fmt.Errorf("issue changed or closed")
	}

	// Consume this specific alert before writing. A failed operation is
	// reevaluated on the next poll rather than retried from an old button.
	r.store.ClearUser(subject(*issue))
	if err := r.store.Save(); err != nil {
		return nil, err
	}
	switch issue.Kind {
	case check.IssueWrongStrategy:
		err = r.panel.SetTrafficLimitStrategy(ctx, id, issue.ExpectedStrategy)
	case check.IssueStaleReset:
		err = r.panel.ResetTraffic(ctx, id)
	default:
		return nil, fmt.Errorf("unsupported action")
	}
	return issue, err
}

func (r *Runner) handleScopedCallback(ctx context.Context, cq notify.CallbackQuery, chatID, action string, id int64) {
	allowed := false
	for _, chat := range r.cfg.TelegramChats {
		if chat.ChatID == chatID && (chat.ThreadID == 0 || chat.ThreadID == cq.Message.ThreadID) {
			allowed = true
			break
		}
	}
	if !allowed {
		r.notify.AnswerCallback(ctx, cq.ID, "Topic not allowed")
		return
	}
	issue, err := r.applyScoped(ctx, action, id)
	if err != nil {
		r.log.Warn("scoped action could not be confirmed", "user_id", id)
		r.notify.AnswerCallback(ctx, cq.ID, "Action unavailable. Check the latest alert and panel.")
		return
	}
	user, err := r.panel.GetUser(ctx, id)
	if err != nil || user.ID != id {
		r.notify.AnswerCallback(ctx, cq.ID, "Action accepted. Could not refresh the panel.")
		return
	}
	html := notify.FormatMessageAfterFix(cq.Message.Text, user, issue.ExpectedStrategy, issue.StaleAfter, r.cfg.PanelURL)
	if err := r.notify.EditMessageAfterFix(ctx, chatID, cq.Message.MessageID, html); err != nil {
		r.notify.AnswerCallback(ctx, cq.ID, "Action accepted. Could not edit the alert.")
		return
	}
	r.notify.AnswerCallback(ctx, cq.ID, "Action accepted")
}
