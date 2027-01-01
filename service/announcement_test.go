package service

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func useAnnouncementTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	previous := model.DB
	model.DB = db
	t.Cleanup(func() {
		model.DB = previous
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(
		&model.User{}, &model.Channel{}, &model.Ability{}, &model.Model{}, &model.Option{},
		&model.Announcement{}, &model.AnnouncementRecipient{}, &model.AnnouncementCatalogState{},
	))
	require.NoError(t, i18n.Init())
	return db
}

func announcementTestUser(t *testing.T, db *gorm.DB, name, group string, preferences dto.UserSetting) model.User {
	t.Helper()
	user := model.User{Username: name, AffCode: name, Email: name + "@fixture.invalid", Status: common.UserStatusEnabled, Group: group}
	user.SetSetting(preferences)
	require.NoError(t, db.Create(&user).Error)
	return user
}

func announcementTestRoute(t *testing.T, db *gorm.DB, name, group string) model.Channel {
	t.Helper()
	channel := model.Channel{Name: name, Models: name, Group: group, Status: common.ChannelStatusEnabled}
	require.NoError(t, db.Create(&channel).Error)
	require.NoError(t, db.Create(&model.Ability{Model: name, Group: group, ChannelId: channel.Id, Enabled: true}).Error)
	return channel
}

func TestAnnouncementCatalogPersistsDebouncedEffectiveChanges(t *testing.T) {
	db := useAnnouncementTestDB(t)
	ctx := t.Context()
	start := time.Unix(1800000000, 0)
	const name = "announcement-test-model"
	const premium = "announcement-private"
	savedUsable := setting.UserUsableGroups2JSONString()
	savedRatios := ratio_setting.GroupRatio2JSONString()
	savedOverrides := ratio_setting.GroupGroupRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(savedUsable))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(savedRatios))
		require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(savedOverrides))
	})
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"announcement-private":2}`))
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{"announcement-private":{"default":0.5}}`))
	normal := announcementTestUser(t, db, "regular", "default", dto.UserSetting{ModelPriceNotifyEnabled: true, ModelListedNotifyEnabled: true})
	private := announcementTestUser(t, db, "private", premium, dto.UserSetting{ModelPriceNotifyEnabled: true, ModelListedNotifyEnabled: true})
	original := announcementTestRoute(t, db, name, "default")
	other := announcementTestRoute(t, db, name, "default")
	price := func(value string) {
		t.Helper()
		require.NoError(t, db.Save(&model.Option{Key: "ModelPrice", Value: value}).Error)
	}
	scan := func(offset time.Duration, count int) {
		t.Helper()
		published, err := scanAnnouncementCatalog(ctx, start.Add(offset))
		require.NoError(t, err)
		assert.Equal(t, count, published)
	}
	price(`{"announcement-test-model":0.25,"placeholder-unused":0.8}`)
	scan(0, 0)

	require.NoError(t, db.Model(&original).Update("status", common.ChannelStatusAutoDisabled).Error)
	price(`{"placeholder-unused":0.8,"announcement-test-model":0.25}`)
	scan(time.Minute, 0)
	scan(3*time.Minute, 0)

	// A transient price is superseded, while a different model can stabilize
	// independently even when edits to this model are still in progress.
	announcementTestRoute(t, db, "members-only-model", premium)
	price(`{"announcement-test-model":0.75}`)
	scan(4*time.Minute, 0)
	price(`{"announcement-test-model":0.5}`)
	scan(5*time.Minute, 0)
	scan(6*time.Minute, 1)
	scan(7*time.Minute, 2)
	scan(10*time.Minute, 0)

	var rows []model.Announcement
	require.NoError(t, db.Order("id").Find(&rows).Error)
	require.Len(t, rows, 3)
	assert.Equal(t, model.AnnouncementListed, rows[0].Kind)
	assert.Equal(t, premium, rows[0].ViewerGroup)
	for _, row := range rows[1:] {
		assert.Equal(t, model.AnnouncementPrice, row.Kind)
		var changes []model.AnnouncementModelChange
		require.NoError(t, common.UnmarshalJsonStr(string(row.Changes), &changes))
		require.Len(t, changes, 1)
		require.Equal(t, name, changes[0].Model)
		before, after := "0.25", "0.5"
		if row.ViewerGroup == premium {
			before, after = "0.125", "0.25"
		}
		assert.Equal(t, model.AnnouncementRate{Unit: "USD/request", Amount: before}, changes[0].Before[0].Rates["Base price"])
		assert.Equal(t, after, changes[0].After[0].Rates["Base price"].Amount)
	}

	for range rows {
		require.NoError(t, expandAnnouncementAudience(ctx))
	}
	inbox, unread, err := model.ListAnnouncementInbox(ctx, normal.Id, AnnouncementInboxAccess(normal), 0, 20)
	require.NoError(t, err)
	require.Len(t, inbox, 1)
	assert.EqualValues(t, 1, unread)
	assert.Equal(t, model.AnnouncementPrice, inbox[0].Kind)
	assert.NotContains(t, string(inbox[0].Changes), "members-only-model")

	inbox, unread, err = model.ListAnnouncementInbox(ctx, private.Id, AnnouncementInboxAccess(private), 0, 20)
	require.NoError(t, err)
	require.Len(t, inbox, 2)
	assert.EqualValues(t, 2, unread)
	// The unique guard blocks old announcements after a membership change,
	// even if the user still has an indexed receipt for that model.
	private.Group = "default"
	inbox, unread, err = model.ListAnnouncementInbox(ctx, private.Id, AnnouncementInboxAccess(private), 0, 20)
	require.NoError(t, err)
	assert.Empty(t, inbox)
	assert.Zero(t, unread)
	require.ErrorIs(t, model.MarkAnnouncementRead(ctx, private.Id, rows[0].ID, AnnouncementInboxAccess(private)), gorm.ErrRecordNotFound)

	// A health-driven outage does not remove the last offer. A confirmed
	// administrative removal does, with one event for each authorized cohort.
	require.NoError(t, db.Model(&other).Update("status", common.ChannelStatusAutoDisabled).Error)
	scan(11*time.Minute, 0)
	scan(13*time.Minute, 0)
	require.NoError(t, db.Model(&model.Channel{}).Where("id IN ?", []int{original.Id, other.Id}).
		Update("status", common.ChannelStatusManuallyDisabled).Error)
	scan(14*time.Minute, 0)
	scan(16*time.Minute, 2)
	scan(17*time.Minute, 0)
}

func TestAnnouncementCatalogWaitsForConfirmedEmptyAndSkipsFailedReads(t *testing.T) {
	db := useAnnouncementTestDB(t)
	ctx := t.Context()
	now := time.Unix(1800000000, 0)
	count, err := scanAnnouncementCatalog(ctx, now)
	require.NoError(t, err)
	assert.Zero(t, count)
	channel := announcementTestRoute(t, db, "first-visible-model", "default")
	count, err = scanAnnouncementCatalog(ctx, now.Add(time.Minute))
	require.NoError(t, err)
	assert.Zero(t, count)
	require.NoError(t, db.Delete(&channel).Error)
	count, err = scanAnnouncementCatalog(ctx, now.Add(2*time.Minute))
	require.NoError(t, err)
	assert.Zero(t, count)
	require.NoError(t, db.Create(&model.Option{Key: "ModelPrice", Value: "invalid JSON"}).Error)
	_, err = scanAnnouncementCatalog(ctx, now.Add(8*time.Minute))
	require.Error(t, err)
	require.NoError(t, db.Delete(&model.Option{Key: "ModelPrice"}).Error)
	count, err = scanAnnouncementCatalog(ctx, now.Add(9*time.Minute))
	require.NoError(t, err)
	assert.Positive(t, count)
	count, err = scanAnnouncementCatalog(ctx, now.Add(10*time.Minute))
	require.NoError(t, err)
	assert.Zero(t, count)
}

func TestAnnouncementDeliveryRetriesOnlyConfirmedFailuresAndRechecksMembers(t *testing.T) {
	db := useAnnouncementTestDB(t)
	ctx := t.Context()
	now := time.Unix(1800000000, 0)
	clock := func() time.Time { return now }
	on, off := true, false
	enabled := dto.UserSetting{NotifyType: dto.NotifyTypeEmail, AdminAnnouncementNotifyEnabled: &on}
	declined := announcementTestUser(t, db, "declined", "default", enabled)
	inactive := announcementTestUser(t, db, "inactive", "default", enabled)
	rejected := announcementTestUser(t, db, "rejected", "default", enabled)
	unknown := announcementTestUser(t, db, "unknown", "default", enabled)
	joinedLate := announcementTestUser(t, db, "late", "default",
		dto.UserSetting{AdminAnnouncementNotifyEnabled: &on, AdminAnnouncementNotifySince: now.Unix() + 1})
	publication, err := model.CreateManualAnnouncement(ctx, model.Announcement{
		RequestKey: "dispatch-fixture", RequestDigest: "digest", Kind: model.AnnouncementManual, Audience: model.AnnouncementAll,
		Title: "Planned maintenance", Body: "<script>fixture</script>", External: true, CreatedAt: now.Unix(),
	}, nil, 5)
	require.NoError(t, err)
	require.NoError(t, expandAnnouncementAudience(ctx))
	declined.SetSetting(dto.UserSetting{AdminAnnouncementNotifyEnabled: &off})
	require.NoError(t, db.Model(&declined).Update("setting", declined.Setting).Error)
	require.NoError(t, db.Model(&inactive).Update("status", common.UserStatusDisabled).Error)
	calls := make(map[int]int)
	send := func(id int, address string, _ dto.UserSetting, message dto.Notify) error {
		calls[id]++
		assert.Contains(t, address, "@fixture.invalid")
		assert.Contains(t, message.Content, "&lt;script&gt;")
		assert.Contains(t, message.Content, "/profile")
		assert.Contains(t, message.Content, now.UTC().Format(time.RFC3339))
		if id == unknown.Id {
			return errors.New("private-provider-error fixture.invalid")
		}
		if id == rejected.Id && calls[id] == 1 {
			return notificationHTTPError{transport: "fixture", status: http.StatusForbidden}
		}
		return nil
	}
	processed, err := deliverAnnouncementBatch(ctx, clock, send)
	require.NoError(t, err)
	assert.Equal(t, 5, processed)
	assert.Equal(t, map[int]int{rejected.Id: 1, unknown.Id: 1}, calls)
	for id, want := range map[int]string{
		inactive.Id: model.DeliverySkipped, declined.Id: model.DeliverySkipped, joinedLate.Id: model.DeliverySkipped,
		rejected.Id: model.DeliveryFailed, unknown.Id: model.DeliveryUncertain,
	} {
		var row model.AnnouncementRecipient
		require.NoError(t, db.Where("user_id = ?", id).Take(&row).Error)
		assert.Equal(t, want, row.State)
		assert.NotContains(t, row.Reason, "fixture.invalid")
	}
	history, err := model.ListAnnouncementHistory(ctx, 0, 1)
	require.NoError(t, err)
	require.Len(t, history, 1)
	assert.EqualValues(t, 1, history[0].FailureReasons["admin_announcements_off"])
	assert.EqualValues(t, 1, history[0].FailureReasons["enabled_after_publication"])
	queued, err := model.RetryAnnouncementDeliveries(ctx, publication.ID)
	require.NoError(t, err)
	assert.EqualValues(t, 1, queued)
	processed, err = deliverAnnouncementBatch(ctx, clock, send)
	require.NoError(t, err)
	assert.Equal(t, 1, processed)
	assert.Equal(t, map[int]int{rejected.Id: 2, unknown.Id: 1}, calls)
	queued, err = model.RetryAnnouncementDeliveries(ctx, publication.ID)
	require.NoError(t, err)
	assert.Zero(t, queued)
}

func TestAnnouncementDeliveryDefaultsToTheMembersNotificationMethod(t *testing.T) {
	for _, audience := range []string{model.AnnouncementMembers, model.AnnouncementAll} {
		t.Run(audience, func(t *testing.T) {
			db := useAnnouncementTestDB(t)
			now := time.Unix(1800000000, 0)
			ctx := t.Context()
			users := []struct {
				name, setting, address, method, reason string
			}{
				{name: "new", address: "new@fixture.invalid"},
				{name: "legacy", setting: `{"language":"zh-CN","sidebar_modules":"{}","gotify_priority":5}`, address: "legacy@fixture.invalid"},
				{name: "old-timestamp", setting: `{"admin_announcement_notify_since":1900000000}`, address: "old-timestamp@fixture.invalid"},
				{name: "off", setting: `{"admin_announcement_notify_enabled":false}`, reason: "admin_announcements_off"},
				{name: "gotify", setting: `{"notify_type":"gotify","gotify_url":"https://push.fixture.invalid","gotify_token":"test"}`, method: "gotify"},
				{name: "email", setting: `{"admin_announcement_notify_enabled":true,"notify_type":"email","notification_email":"override@fixture.invalid"}`, address: "override@fixture.invalid", method: "email"},
			}
			members := make([]int, 0, len(users))
			for _, tc := range users {
				member := model.User{Username: tc.name, AffCode: tc.name, Status: common.UserStatusEnabled,
					Email: tc.name + "@fixture.invalid", Setting: tc.setting}
				require.NoError(t, db.Create(&member).Error)
				members = append(members, member.Id)
			}
			var selected []int
			if audience == model.AnnouncementMembers {
				selected = members
			}
			publication, err := model.CreateManualAnnouncement(ctx, model.Announcement{
				RequestKey: "default-reminder", RequestDigest: "digest", Kind: model.AnnouncementManual,
				Audience: audience, Title: "Example", External: true, CreatedAt: now.Unix(),
			}, selected, int64(len(users)))
			require.NoError(t, err)
			assert.True(t, publication.AdminNotifyByDefault)
			sent := map[int]int{}
			processed, err := deliverAnnouncementBatch(ctx, func() time.Time { return now }, func(id int, address string, settings dto.UserSetting, _ dto.Notify) error {
				index := slices.Index(members, id)
				require.NotEqual(t, -1, index)
				tc := users[index]
				assert.Empty(t, tc.reason)
				assert.Equal(t, tc.address, address)
				assert.Equal(t, tc.method, settings.NotifyType)
				sent[id]++
				return nil
			})
			require.NoError(t, err)
			assert.Equal(t, len(users), processed)
			for i, tc := range users {
				var receipt model.AnnouncementRecipient
				require.NoError(t, db.Where("announcement_id = ? AND user_id = ?", publication.ID, members[i]).Take(&receipt).Error)
				assert.Equal(t, tc.reason, receipt.Reason)
				if tc.reason == "" {
					method := tc.method
					if method == "" {
						method = dto.NotifyTypeEmail
					}
					assert.Equal(t, method, receipt.Channel)
					assert.Equal(t, 1, sent[members[i]], tc.name)
					assert.Equal(t, model.DeliverySent, receipt.State)
					assert.Zero(t, receipt.ReadAt)
				} else {
					assert.Zero(t, sent[members[i]], tc.name)
					assert.Equal(t, model.DeliverySkipped, receipt.State)
				}
			}
		})
	}
}

func TestAnnouncementHistoryKeepsReadAndReminderStatusSeparate(t *testing.T) {
	db := useAnnouncementTestDB(t)
	ctx := t.Context()
	now := time.Now()
	for i := 1; i <= 6; i++ {
		name := fmt.Sprintf("member%d", i)
		user := model.User{Id: i, Username: name, AffCode: name, Status: common.UserStatusEnabled}
		if i != 6 {
			user.Email = name + "@fixture.invalid"
		}
		require.NoError(t, db.Create(&user).Error)
	}
	publication, err := model.CreateManualAnnouncement(ctx, model.Announcement{RequestKey: "six", Kind: model.AnnouncementManual, Audience: model.AnnouncementAll, ActorID: 1, External: true, Title: "Example", CreatedAt: now.Unix()}, nil, 6)
	require.NoError(t, err)
	sent := 0
	_, err = deliverAnnouncementBatch(ctx, func() time.Time { return now }, func(int, string, dto.UserSetting, dto.Notify) error { sent++; return nil })
	require.NoError(t, err)
	require.Equal(t, 5, sent)
	require.NoError(t, model.MarkAnnouncementRead(ctx, 6, publication.ID, nil))
	items, err := model.ListAnnouncementHistory(ctx, 0, 20)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.NotNil(t, items[0].Actor)
	assert.Equal(t, "member1", items[0].Actor.Username)
	assert.EqualValues(t, 5, items[0].Delivery[model.DeliverySent])
	assert.EqualValues(t, 1, items[0].Delivery[model.DeliverySkipped])
	skipped, err := model.ListAnnouncementReceipts(ctx, publication.ID, 0, model.DeliverySkipped, 20)
	require.NoError(t, err)
	require.Len(t, skipped, 1)
	assert.True(t, skipped[0].Read)
	assert.Equal(t, dto.NotifyTypeEmail, skipped[0].Channel)
	assert.Equal(t, "no_email_address", skipped[0].Reason)
}

func TestAnnouncementDeliveryDoesNotSendSiteOnlyOrReopenOldReminders(t *testing.T) {
	db := useAnnouncementTestDB(t)
	ctx := t.Context()
	now := time.Unix(1800000000, 0)
	member := announcementTestUser(t, db, "member", "default", dto.UserSetting{})
	legacy := model.Announcement{RequestKey: "old", Kind: model.AnnouncementManual, Audience: model.AnnouncementMembers,
		External: true, Expanded: true, CreatedAt: now.Add(-time.Hour).Unix()}
	require.NoError(t, db.Create(&legacy).Error)
	oldReceipt := legacy.Recipient(member.Id)
	oldReceipt.State, oldReceipt.Reason = model.DeliverySkipped, "preference_or_access"
	require.NoError(t, db.Create(&oldReceipt).Error)
	legacy.RequestKey, legacy.ID = "old-pending", 0
	require.NoError(t, db.Create(&legacy).Error)
	pending := legacy.Recipient(member.Id)
	require.NoError(t, db.Create(&pending).Error)
	inApp, err := model.CreateManualAnnouncement(ctx, model.Announcement{
		RequestKey: "site-only", RequestDigest: "digest", Kind: model.AnnouncementManual,
		Audience: model.AnnouncementMembers, Title: "Example", CreatedAt: now.Unix(),
	}, []int{member.Id}, 1)
	require.NoError(t, err)
	assert.False(t, inApp.AdminNotifyByDefault)
	queued, err := model.RetryAnnouncementDeliveries(ctx, oldReceipt.AnnouncementID)
	require.NoError(t, err)
	assert.Zero(t, queued)
	count, err := deliverAnnouncementBatch(ctx, func() time.Time { return now }, func(int, string, dto.UserSetting, dto.Notify) error {
		t.Fatal("these announcements must stay on the site")
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, 1, count)
	var receipts []model.AnnouncementRecipient
	require.NoError(t, db.Order("announcement_id").Find(&receipts).Error)
	require.Len(t, receipts, 3)
	assert.Equal(t, oldReceipt, receipts[0])
	assert.Equal(t, model.DeliverySkipped, receipts[1].State)
	assert.Equal(t, "admin_announcements_off", receipts[1].Reason)
	assert.Equal(t, model.DeliveryInApp, receipts[2].State)
	broadcast, err := model.CreateManualAnnouncement(ctx, model.Announcement{RequestKey: "site-all", Kind: model.AnnouncementManual, Audience: model.AnnouncementAll}, nil, 1)
	require.NoError(t, err)
	require.NoError(t, expandAnnouncementAudience(ctx))
	rows, err := model.ListAnnouncementReceipts(ctx, broadcast.ID, 0, "", 20)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, model.DeliveryInApp, rows[0].State)
	assert.Empty(t, rows[0].Channel)
}

func TestAnnouncementDeliveryDoesNotReclaimInFlightOrInterruptedSends(t *testing.T) {
	db := useAnnouncementTestDB(t)
	now := time.Unix(1800000000, 0)
	member := announcementTestUser(t, db, "recipient", "default", dto.UserSetting{})
	publication, err := model.CreateManualAnnouncement(t.Context(), model.Announcement{
		RequestKey: "concurrency-fixture", RequestDigest: "digest", Kind: model.AnnouncementManual,
		Audience: model.AnnouncementMembers, External: true, Title: "Update",
	}, []int{member.Id}, 1)
	require.NoError(t, err)
	clock := func() time.Time { return now }
	noSend := func(int, string, dto.UserSetting, dto.Notify) error {
		t.Fatal("a claimed notification must not send again")
		return nil
	}
	_, err = deliverAnnouncementBatch(t.Context(), clock, func(int, string, dto.UserSetting, dto.Notify) error {
		count, err := deliverAnnouncementBatch(t.Context(), clock, noSend)
		require.NoError(t, err)
		assert.Zero(t, count)
		return nil
	})
	require.NoError(t, err)
	// Simulate a runner stopping after claiming and before saving the result.
	require.NoError(t, db.Model(&model.AnnouncementRecipient{}).Where("announcement_id = ?", publication.ID).
		Updates(map[string]any{"state": model.DeliverySending, "ready_at": now.Unix()}).Error)
	count, err := deliverAnnouncementBatch(t.Context(), clock, noSend)
	require.NoError(t, err)
	assert.Zero(t, count)
	history, err := model.ListAnnouncementHistory(t.Context(), 0, 10)
	require.NoError(t, err)
	require.Len(t, history, 1)
	assert.EqualValues(t, 1, history[0].Delivery[model.DeliveryUncertain])
	assert.Zero(t, history[0].Retryable)
}
