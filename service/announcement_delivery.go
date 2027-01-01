package service

import (
	"context"
	"errors"
	"fmt"
	"html"
	"maps"
	"net/http"
	"net/mail"
	"net/textproto"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	announcementCatalogTaskType  = "announcement_catalog"
	announcementDeliveryTaskType = "announcement_delivery"
	announcementExpansionBatch   = 200
	announcementSendBatch        = 12
	announcementMaxDeferrals     = 12
	announcementSendBudget       = 10 * time.Second
	announcementUncertainAfter   = 5 * time.Minute
)

type announcementCatalogTask struct{}

func (announcementCatalogTask) Type() string            { return announcementCatalogTaskType }
func (announcementCatalogTask) Enabled() bool           { return true }
func (announcementCatalogTask) Interval() time.Duration { return announcementCatalogInterval }
func (announcementCatalogTask) NewPayload() any         { return nil }
func (announcementCatalogTask) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	count, err := scanAnnouncementCatalog(ctx, time.Now())
	if err != nil {
		failSystemTask(task, runnerID, errors.New("announcement catalog scan failed"))
		return
	}
	if count != 0 {
		WakeAnnouncementDelivery()
	}
	if err := model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, map[string]int{"publications": count}, ""); err != nil {
		logSystemTaskLockError(ctx, task, err)
	}
}

type announcementDeliveryTask struct{}

func (announcementDeliveryTask) Type() string            { return announcementDeliveryTaskType }
func (announcementDeliveryTask) Interval() time.Duration { return systemTaskRunnerIdleInterval }
func (announcementDeliveryTask) NewPayload() any         { return nil }
func (announcementDeliveryTask) Enabled() bool {
	db := model.AnnouncementDB(context.Background())
	var publication model.Announcement
	if result := db.Select("id").Where("expanded = ?", false).Limit(1).Find(&publication); result.Error == nil && result.RowsAffected != 0 {
		return true
	}
	var recipient model.AnnouncementRecipient
	result := db.Select("announcement_id").Where("state IN ? AND ready_at <= ?",
		[]string{model.DeliveryPending, model.DeliverySending}, common.GetTimestamp()).Limit(1).Find(&recipient)
	return result.Error == nil && result.RowsAffected != 0
}

func (announcementDeliveryTask) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	count, err := deliverAnnouncementBatch(ctx, time.Now, NotifyUser)
	if err != nil {
		failSystemTask(task, runnerID, errors.New("announcement delivery batch failed"))
		return
	}
	if err := model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, map[string]int{"processed": count}, ""); err != nil {
		logSystemTaskLockError(ctx, task, err)
	}
}

func init() {
	RegisterSystemTaskHandler(announcementCatalogTask{})
	RegisterSystemTaskHandler(announcementDeliveryTask{})
}

func WakeAnnouncementDelivery() {
	if _, _, err := EnqueueSystemTask(announcementDeliveryTaskType, nil); err != nil {
		// The runner's scheduler can also find queued work after a restart
		// or if the immediate wakeup failed.
		logger.LogWarn(context.Background(), common.LogText("Could not wake announcement delivery"))
	}
}

func expandAnnouncementAudience(ctx context.Context) error {
	db := model.AnnouncementDB(ctx)
	var a model.Announcement
	if result := db.Select("id", "kind", "audience", "viewer_group", "route_group", "external", "scan_cursor", "max_user_id", "created_at").
		Where("expanded = ?", false).Order("id").Limit(1).Find(&a); result.Error != nil || result.RowsAffected == 0 {
		return result.Error
	}
	query := db.Model(&model.User{}).Select("id").Where("id > ? AND id <= ? AND status = ?",
		a.ScanCursor, a.MaxUserID, common.UserStatusEnabled)
	if a.Audience == model.AnnouncementGroup {
		query = query.Select("id", "group", "setting").Where(map[string]any{"group": a.ViewerGroup})
	} else if a.Audience != model.AnnouncementAll {
		return errors.New("cannot expand announcement audience")
	}
	var users []model.User
	if err := query.Order("id").Limit(announcementExpansionBatch).Find(&users).Error; err != nil {
		return err
	}
	recipients := make([]model.AnnouncementRecipient, 0, len(users))
	for _, user := range users {
		if a.Audience == model.AnnouncementGroup && !receivesCatalogAnnouncement(a, user) {
			continue
		}
		recipients = append(recipients, a.Recipient(user.Id))
	}
	cursor := a.MaxUserID
	if len(users) == announcementExpansionBatch {
		cursor = users[len(users)-1].Id
	}
	return db.Transaction(func(tx *gorm.DB) error {
		updates := map[string]any{"scan_cursor": cursor, "expanded": cursor >= a.MaxUserID}
		if a.Audience == model.AnnouncementGroup {
			updates["audience_count"] = gorm.Expr("audience_count + ?", len(recipients))
		}
		result := tx.Model(&model.Announcement{}).
			Where("id = ? AND expanded = ? AND scan_cursor = ?", a.ID, false, a.ScanCursor).Updates(updates)
		if result.Error != nil || result.RowsAffected != 1 || len(recipients) == 0 {
			return result.Error
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(recipients, 100).Error
	})
}

func receivesCatalogAnnouncement(announcement model.Announcement, user model.User) bool {
	return catalogAnnouncementGroupSkipReason(announcement, user) == "" &&
		announcement.Subscribed(user.GetSetting())
}

func catalogAnnouncementGroupSkipReason(announcement model.Announcement, user model.User) string {
	if user.Group != announcement.ViewerGroup {
		return "member_group_changed"
	}
	if !IsUserSelectableGroup(user.Group, announcement.RouteGroup) {
		return "model_group_unavailable"
	}
	return ""
}

type announcementSender func(int, string, dto.UserSetting, dto.Notify) error

type deliveryResult struct {
	channel        string
	state          string
	reason         string
	readyAt        int64
	restoreAttempt bool
}

func deliverAnnouncementBatch(ctx context.Context, clock func() time.Time, send announcementSender) (int, error) {
	db := model.AnnouncementDB(ctx)
	start := clock()
	// A process can stop between the external side effect and its DB write.
	// Treat a stale claim as uncertain. Only confirmed failures can be retried.
	if err := db.Model(&model.AnnouncementRecipient{}).
		Where("state = ? AND ready_at <= ?", model.DeliverySending, start.Unix()).
		Updates(map[string]any{"state": model.DeliveryUncertain, "reason": "interrupted"}).Error; err != nil {
		return 0, err
	}
	if err := expandAnnouncementAudience(ctx); err != nil {
		return 0, err
	}
	var due []model.AnnouncementRecipient
	if err := db.Where("state = ? AND ready_at <= ?", model.DeliveryPending, start.Unix()).
		Order("ready_at, announcement_id, user_id").Limit(announcementSendBatch).Find(&due).Error; err != nil {
		return 0, err
	}
	processed := 0
	for _, recipient := range due {
		if ctx.Err() != nil || clock().Sub(start) >= announcementSendBudget {
			break
		}
		var publication model.Announcement
		if err := db.Take(&publication, recipient.AnnouncementID).Error; err != nil {
			return processed, err
		}
		now := clock()
		claim := db.Model(&model.AnnouncementRecipient{}).
			Where("announcement_id = ? AND user_id = ? AND state = ? AND ready_at = ? AND attempts = ? AND attempts < ?",
				recipient.AnnouncementID, recipient.UserID, model.DeliveryPending, recipient.ReadyAt, recipient.Attempts, model.DeliveryMaxAttempts).
			Updates(map[string]any{
				"state": model.DeliverySending, "reason": "", "channel": "", "ready_at": now.Add(announcementUncertainAfter).Unix(),
				"attempts": gorm.Expr("attempts + 1"),
			})
		if claim.Error != nil {
			return processed, claim.Error
		}
		if claim.RowsAffected != 1 {
			continue
		}
		outcome := sendAnnouncementToMember(ctx, publication, recipient.UserID, clock(), send)
		if outcome.restoreAttempt && recipient.Deferrals+1 >= announcementMaxDeferrals {
			outcome = deliveryResult{state: model.DeliveryFailed, reason: outcome.reason, channel: outcome.channel}
		}
		updates := map[string]any{"state": outcome.state, "channel": outcome.channel, "reason": outcome.reason, "ready_at": outcome.readyAt}
		if outcome.restoreAttempt {
			updates["attempts"] = gorm.Expr("attempts - 1")
			updates["deferrals"] = gorm.Expr("deferrals + 1")
		}
		// Finish a claimed delivery even if the runner was stopped during the
		// provider call. If the result cannot be saved, recovery is uncertain.
		settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		err := model.AnnouncementDB(settleCtx).Model(&model.AnnouncementRecipient{}).
			Where("announcement_id = ? AND user_id = ? AND state = ? AND attempts = ?",
				recipient.AnnouncementID, recipient.UserID, model.DeliverySending, recipient.Attempts+1).Updates(updates).Error
		cancel()
		if err != nil {
			return processed, err
		}
		processed++
	}
	return processed, nil
}

func sendAnnouncementToMember(ctx context.Context, publication model.Announcement, userID int, now time.Time, send announcementSender) (result deliveryResult) {
	deferUntil := func(reason string, delay time.Duration) deliveryResult {
		return deliveryResult{state: model.DeliveryPending, reason: reason, readyAt: now.Add(delay).Unix(), restoreAttempt: true}
	}
	if ctx.Err() != nil {
		return deferUntil("", time.Minute)
	}
	user, err := model.AnnouncementUser(ctx, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && user.Status != common.UserStatusEnabled {
		return deliveryResult{state: model.DeliverySkipped, reason: "inactive"}
	}
	if err != nil {
		return deferUntil("account_lookup", time.Minute)
	}
	preferences := user.GetSetting()
	if !publication.External {
		return deliveryResult{state: model.DeliverySkipped, reason: "site_only"}
	}
	if publication.Audience == model.AnnouncementGroup {
		if reason := catalogAnnouncementGroupSkipReason(publication, user); reason != "" {
			return deliveryResult{state: model.DeliverySkipped, reason: reason}
		}
	}
	enabled, since := publication.Subscription(preferences)
	if !enabled {
		reason := "model_updates_off"
		if publication.Kind == model.AnnouncementManual {
			reason = "admin_announcements_off"
		}
		return deliveryResult{state: model.DeliverySkipped, reason: reason}
	}
	if publication.CreatedAt < since {
		return deliveryResult{state: model.DeliverySkipped, reason: "enabled_after_publication"}
	}
	// Preserve only the method selected for this attempt, never the address.
	defer func() {
		switch preferences.NotifyType {
		case "", dto.NotifyTypeEmail:
			result.channel = dto.NotifyTypeEmail
		case dto.NotifyTypeBark, dto.NotifyTypeWebhook, dto.NotifyTypeGotify:
			result.channel = preferences.NotifyType
		}
	}()
	email, destination := announcementDestination(preferences, user.Email)
	if destination == "missing" {
		reason := "no_reminder_address"
		if preferences.NotifyType == "" || preferences.NotifyType == dto.NotifyTypeEmail {
			reason = "no_email_address"
		}
		return deliveryResult{state: model.DeliverySkipped, reason: reason}
	}
	if destination != "" {
		return deliveryResult{state: model.DeliveryFailed, reason: destination}
	}
	message, err := renderAnnouncement(publication, preferences)
	if err != nil {
		return deliveryResult{state: model.DeliveryFailed, reason: "invalid_content"}
	}
	if ctx.Err() != nil {
		return deferUntil("", time.Minute)
	}
	err = send(userID, email, preferences, message)
	switch {
	case err == nil:
		return deliveryResult{state: model.DeliverySent}
	case errors.Is(err, errNotificationLimitExceeded):
		return deferUntil("rate_limited", max(time.Minute, getDuration()))
	case errors.Is(err, errNotificationLimitUnavailable):
		return deferUntil("rate_limit_unavailable", time.Minute)
	case errors.Is(err, errNotificationInvalidDestination):
		return deliveryResult{state: model.DeliveryFailed, reason: "invalid_destination"}
	}
	if response, ok := errors.AsType[notificationHTTPError](err); ok && definiteNotificationRejection(response.status) {
		return deliveryResult{state: model.DeliveryFailed, reason: "provider_rejected"}
	}
	if response, ok := errors.AsType[*textproto.Error](err); ok && response.Code >= 400 && response.Code < 600 {
		return deliveryResult{state: model.DeliveryFailed, reason: "provider_rejected"}
	}
	if response, ok := errors.AsType[*common.Message](err); ok {
		switch response.Key {
		case "SMTP server is not configured", "Resend API key is not configured or invalid", "Resend sender address is not configured or invalid",
			"Email sending method must be SMTP or Resend":
			return deliveryResult{state: model.DeliveryFailed, reason: "email_configuration"}
		case "Resend email delivery failed (HTTP {{status}})":
			if status, ok := response.Params["status"].(int); ok && definiteNotificationRejection(status) {
				return deliveryResult{state: model.DeliveryFailed, reason: "provider_rejected"}
			}
		}
	}
	return deliveryResult{state: model.DeliveryUncertain, reason: "unconfirmed"}
}

func definiteNotificationRejection(status int) bool {
	return status >= 400 && status < 500 && status != http.StatusRequestTimeout
}

func announcementDestination(settings dto.UserSetting, accountEmail string) (email string, problem string) {
	switch settings.NotifyType {
	case "", dto.NotifyTypeEmail:
		email := strings.TrimSpace(settings.NotificationEmail)
		if email == "" {
			email = strings.TrimSpace(accountEmail)
		}
		if email == "" {
			return "", "missing"
		}
		address, err := mail.ParseAddress(email)
		if err != nil || address.Address != email || strings.ContainsAny(email, ";\r\n\x00") {
			return "", "invalid_email"
		}
		return email, ""
	case dto.NotifyTypeWebhook:
		if settings.WebhookUrl != "" {
			return "", ""
		}
	case dto.NotifyTypeBark:
		if settings.BarkUrl != "" {
			return "", ""
		}
	case dto.NotifyTypeGotify:
		if settings.GotifyUrl != "" && settings.GotifyToken != "" {
			return "", ""
		}
	}
	return "", "missing"
}

func renderAnnouncement(publication model.Announcement, settings dto.UserSetting) (dto.Notify, error) {
	lang := settings.Language
	title, body := publication.Title, publication.Body
	if publication.Kind != model.AnnouncementManual {
		var changes []model.AnnouncementModelChange
		if err := common.UnmarshalJsonStr(string(publication.Changes), &changes); err != nil {
			return dto.Notify{}, err
		}
		switch publication.Kind {
		case model.AnnouncementListed:
			title = i18n.Translate(lang, i18n.MsgAnnouncementModelsListed)
		case model.AnnouncementDelisted:
			title = i18n.Translate(lang, i18n.MsgAnnouncementModelsDelisted)
		case model.AnnouncementPrice:
			title = i18n.Translate(lang, i18n.MsgAnnouncementPricesChanged)
		}
		var lines []string
		var size int
		for _, change := range changes {
			line := change.Model
			if publication.Kind == model.AnnouncementPrice {
				line += "\n" + i18n.Translate(lang, i18n.MsgAnnouncementBefore) + " " + renderAnnouncementPrices(change.Before, lang) +
					"\n" + i18n.Translate(lang, i18n.MsgAnnouncementAfter) + " " + renderAnnouncementPrices(change.After, lang)
			}
			lines = append(lines, line)
			size += len(line)
			if size >= 1800 || len(lines) >= 8 {
				break
			}
		}
		body = i18n.Translate(lang, i18n.MsgAnnouncementRoutingGroup) + " " + publication.RouteGroup + "\n\n" + strings.Join(lines, "\n\n")
		if len(lines) != len(changes) {
			body += "\n\n" + i18n.Translate(lang, i18n.MsgAnnouncementAllChanges)
		}
	}
	body += "\n\n" + i18n.Translate(lang, i18n.MsgAnnouncementPublished) + " " + time.Unix(publication.CreatedAt, 0).UTC().Format(time.RFC3339)
	inboxLabel := i18n.Translate(lang, i18n.MsgAnnouncementInbox)
	preferencesLabel := i18n.Translate(lang, i18n.MsgAnnouncementPreferences)
	if settings.NotifyType == "" || settings.NotifyType == dto.NotifyTypeEmail {
		body = strings.ReplaceAll(html.EscapeString(body), "\n", "<br>\n")
		for _, link := range [][2]string{{inboxLabel, announcementLink("announcements")}, {preferencesLabel, announcementLink("profile")}} {
			body += fmt.Sprintf("<br>\n<a href=\"%s\">%s</a>", html.EscapeString(link[1]), html.EscapeString(link[0]))
		}
	} else {
		body += "\n" + inboxLabel + " " + announcementLink("announcements")
		body += "\n" + preferencesLabel + " " + announcementLink("profile")
	}
	// A distinct bucket from balance and admin channel-health notices.
	return dto.NewNotify("announcement_"+publication.Kind, title, body, nil), nil
}

func renderAnnouncementPrices(cards []model.AnnouncementPriceCard, lang string) string {
	var parts []string
	for _, card := range cards {
		var values []string
		for _, label := range slices.Sorted(maps.Keys(card.Rates)) {
			rate := card.Rates[label]
			key := "announcement.rate_" + strings.ReplaceAll(strings.ToLower(label), " ", "_")
			text := i18n.Translate(lang, key)
			if text == key {
				text = label
			}
			values = append(values, fmt.Sprintf("%s %s %s", text, rate.Amount, rate.Unit))
		}
		if card.Expression != "" {
			unit := i18n.Translate(lang, i18n.MsgAnnouncementExpressionUnit)
			if card.Task {
				unit = i18n.Translate(lang, i18n.MsgAnnouncementTaskExpressionUnit)
			}
			values = append(values, fmt.Sprintf("%s (%s) × %s", card.Expression, unit, card.Multiplier))
			for _, field := range slices.Sorted(maps.Keys(card.UsageUnits)) {
				values = append(values, fmt.Sprintf("%s (%s)", field, card.UsageUnits[field]))
			}
		}
		if len(values) == 0 {
			values = append(values, i18n.Translate(lang, i18n.MsgAnnouncementUnpriced))
		}
		part := strings.Join(values, " · ")
		if card.Variant != "" {
			part = card.Variant + " " + part
		}
		parts = append(parts, part)
	}
	prices := strings.Join(parts, " | ")
	if runes := []rune(prices); len(runes) > 800 {
		return string(runes[:800]) + "…"
	}
	return prices
}

func announcementLink(path string) string {
	common.OptionMapRWMutex.RLock()
	address := system_setting.ServerAddress
	common.OptionMapRWMutex.RUnlock()
	base, err := url.Parse(address)
	if err != nil || base.Host == "" || base.User != nil || base.Scheme != "https" && base.Scheme != "http" {
		return "/" + path
	}
	base.RawQuery, base.Fragment, base.ForceQuery = "", "", false
	return base.JoinPath(path).String()
}
