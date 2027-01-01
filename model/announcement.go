package model

import (
	"context"
	"errors"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	gormlogger "gorm.io/gorm/logger"
)

const (
	AnnouncementManual   = "manual"
	AnnouncementListed   = "model_listed"
	AnnouncementDelisted = "model_delisted"
	AnnouncementPrice    = "model_price"

	AnnouncementAll     = "all"
	AnnouncementMembers = "members"
	AnnouncementGroup   = "group"

	DeliveryInApp       = "in_app"
	DeliveryPending     = "pending"
	DeliverySending     = "sending"
	DeliverySent        = "sent"
	DeliverySkipped     = "skipped"
	DeliveryFailed      = "failed"
	DeliveryUncertain   = "uncertain"
	DeliveryMaxAttempts = 3
)

var (
	ErrAnnouncementAudience        = errors.New("invalid announcement audience")
	ErrAnnouncementNoRecipients    = errors.New("no announcement recipients")
	ErrAnnouncementConflict        = errors.New("announcement request key already used")
	ErrAnnouncementSnapshotChanged = errors.New("announcement audience count changed")
)

type Announcement struct {
	ID                   int64    `json:"id" gorm:"primaryKey"`
	RequestKey           string   `json:"-" gorm:"size:128;not null;uniqueIndex"`
	RequestDigest        string   `json:"-" gorm:"size:64"`
	Kind                 string   `json:"kind" gorm:"size:24;not null"`
	Audience             string   `json:"audience" gorm:"size:16;not null;index"`
	ViewerGroup          string   `json:"viewer_group,omitempty" gorm:"size:64"`
	RouteGroup           string   `json:"route_group,omitempty" gorm:"size:64"`
	Guard                string   `json:"-" gorm:"size:64;index"`
	Title                string   `json:"title,omitempty" gorm:"size:512"`
	Body                 string   `json:"body,omitempty" gorm:"type:text"`
	Changes              LongText `json:"-"`
	External             bool     `json:"external"`
	AdminNotifyByDefault bool     `json:"-"`
	ActorID              int      `json:"actor_id,omitempty"`
	MaxUserID            int      `json:"-"`
	ScanCursor           int      `json:"-"`
	Expanded             bool     `json:"expanded" gorm:"not null;index"`
	AudienceCount        int64    `json:"audience_count"`
	CreatedAt            int64    `json:"created_at"`
}

type AnnouncementRecipient struct {
	AnnouncementID int64  `gorm:"primaryKey;autoIncrement:false"`
	UserID         int    `gorm:"primaryKey;autoIncrement:false;index"`
	State          string `gorm:"size:16;not null;index:idx_announcement_delivery_due,priority:1"`
	ReadyAt        int64  `gorm:"index:idx_announcement_delivery_due,priority:2"`
	Attempts       int
	Deferrals      int
	Channel        string `gorm:"size:16"`
	Reason         string `gorm:"size:32"`
	ReadAt         int64
}

type AnnouncementCatalogState struct {
	ID       int `gorm:"primaryKey;autoIncrement:false"`
	Revision int64
	Document LongText
}

// Announcement payloads and delivery queries stay out of SQL logs even when
// an operator turns on debug logging for the rest of the gateway.
func AnnouncementDB(ctx context.Context) *gorm.DB {
	return DB.WithContext(ctx).Session(&gorm.Session{Logger: DB.Logger.LogMode(gormlogger.Silent)})
}

func (announcement Announcement) Subscription(settings dto.UserSetting) (enabled bool, since int64) {
	switch announcement.Kind {
	case AnnouncementManual:
		if settings.AdminAnnouncementNotifyEnabled == nil {
			return announcement.AdminNotifyByDefault, 0
		}
		return *settings.AdminAnnouncementNotifyEnabled, settings.AdminAnnouncementNotifySince
	case AnnouncementListed:
		return settings.ModelListedNotifyEnabled, settings.ModelListedNotifySince
	case AnnouncementDelisted:
		return settings.ModelDelistedNotifyEnabled, settings.ModelDelistedNotifySince
	case AnnouncementPrice:
		return settings.ModelPriceNotifyEnabled, settings.ModelPriceNotifySince
	default:
		return false, 0
	}
}

func (announcement Announcement) Subscribed(settings dto.UserSetting) bool {
	enabled, since := announcement.Subscription(settings)
	return enabled && announcement.CreatedAt >= since
}

type AnnouncementAudienceSize struct {
	Count int64 `json:"count"`
	MaxID int   `json:"-"`
}

func MeasureAnnouncementAudience(db *gorm.DB, audience string, ids []int) (AnnouncementAudienceSize, error) {
	var size AnnouncementAudienceSize
	query := db.Model(&User{}).Where("status = ?", common.UserStatusEnabled)
	switch audience {
	case AnnouncementMembers:
		if len(ids) == 0 {
			return size, ErrAnnouncementAudience
		}
		query = query.Where("id IN ?", ids)
	case AnnouncementAll:
		if len(ids) != 0 {
			return size, ErrAnnouncementAudience
		}
	default:
		return size, ErrAnnouncementAudience
	}
	err := query.Select("COUNT(*) AS count, COALESCE(MAX(id), 0) AS max_id").Scan(&size).Error
	if err == nil {
		if size.Count == 0 {
			err = ErrAnnouncementNoRecipients
		} else if audience == AnnouncementMembers && size.Count != int64(len(ids)) {
			err = ErrAnnouncementAudience
		}
	}
	return size, err
}

func CreateManualAnnouncement(ctx context.Context, publication Announcement, memberIDs []int, expectedCount int64) (Announcement, error) {
	db := AnnouncementDB(ctx)
	var saved Announcement
	err := db.Transaction(func(tx *gorm.DB) error {
		err := tx.Where("request_key = ?", publication.RequestKey).Take(&saved).Error
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		size, err := MeasureAnnouncementAudience(tx, publication.Audience, memberIDs)
		if err != nil {
			return err
		}
		if size.Count != expectedCount {
			return ErrAnnouncementSnapshotChanged
		}
		publication.AudienceCount = size.Count
		publication.MaxUserID = size.MaxID
		publication.Expanded = publication.Audience == AnnouncementMembers
		// Publications already in the database keep the earlier opt-in rule.
		publication.AdminNotifyByDefault = publication.External
		if err := tx.Create(&publication).Error; err != nil {
			return err
		}
		if publication.Audience == AnnouncementMembers {
			recipients := make([]AnnouncementRecipient, 0, len(memberIDs))
			for _, id := range memberIDs {
				recipients = append(recipients, publication.Recipient(id))
			}
			if err := tx.CreateInBatches(recipients, 100).Error; err != nil {
				return err
			}
		}
		saved = publication
		return nil
	})
	if err != nil {
		// A concurrent submit may have won the unique-key race. Recover the
		// committed result outside the transaction, including on PostgreSQL.
		saved = Announcement{}
		if db.Where("request_key = ?", publication.RequestKey).Take(&saved).Error != nil {
			return Announcement{}, err
		}
	}
	if saved.RequestDigest != publication.RequestDigest {
		return Announcement{}, ErrAnnouncementConflict
	}
	return saved, nil
}

func (announcement Announcement) Recipient(userID int) AnnouncementRecipient {
	state := DeliveryInApp
	if announcement.External {
		state = DeliveryPending
	}
	return AnnouncementRecipient{AnnouncementID: announcement.ID, UserID: userID, State: state}
}

func AnnouncementUser(ctx context.Context, id int) (User, error) {
	var user User
	err := AnnouncementDB(ctx).Select("id", "status", "email", "setting", "group").Where("id = ?", id).Take(&user).Error
	return user, err
}

type AnnouncementInboxRow struct {
	Announcement
	ReadAt int64 `json:"read_at"`
}

// Build both reads and mutations from the same object-level authorization.
// Groups are represented by exact-match guard hashes to avoid differences in
// how supported database collations compare group names.
func visibleAnnouncements(db *gorm.DB, userID int, guards []string) *gorm.DB {
	publications := db.NamingStrategy.TableName("Announcement")
	recipients := db.NamingStrategy.TableName("AnnouncementRecipient")
	broadcasts := db.Table(publications+" AS a").
		Select("a.id, COALESCE(r.read_at, 0) AS read_at").
		Joins("LEFT JOIN "+recipients+" AS r ON r.announcement_id = a.id AND r.user_id = ?", userID).
		Where("a.audience = ? AND a.max_user_id >= ?", AnnouncementAll, userID)
	scope := db.Where("a.audience = ?", AnnouncementMembers)
	if len(guards) > 0 {
		scope = scope.Or("(a.audience = ? AND a.guard IN ?)", AnnouncementGroup, guards)
	}
	personal := db.Table(recipients+" AS r").
		Select("a.id, r.read_at").
		Joins("JOIN "+publications+" AS a ON a.id = r.announcement_id").
		Where("r.user_id = ?", userID).Where(scope)
	// The personal branch starts from this member's indexed receipts. Its
	// only counterpart is the indexed all-member audience, so neither branch
	// needs to scan other members' private announcement history.
	visible := db.Raw("? UNION ALL ?", broadcasts, personal)
	return db.Table("(?) AS visible", visible)
}

func ListAnnouncementInbox(ctx context.Context, userID int, guards []string, before int64, limit int) ([]AnnouncementInboxRow, int64, error) {
	db := AnnouncementDB(ctx)
	var unread int64
	if before == 0 {
		if err := visibleAnnouncements(db, userID, guards).
			Where("visible.read_at = 0").Count(&unread).Error; err != nil {
			return nil, 0, err
		}
	}
	query := visibleAnnouncements(db, userID, guards)
	query = query.Joins("JOIN " + db.NamingStrategy.TableName("Announcement") + " AS a ON a.id = visible.id")
	if before > 0 {
		query = query.Where("a.id < ?", before)
	}
	rows := make([]AnnouncementInboxRow, 0)
	err := query.Select("a.*, visible.read_at").Order("a.id DESC").Limit(limit).Scan(&rows).Error
	return rows, unread, err
}

func MarkAnnouncementRead(ctx context.Context, userID int, id int64, guards []string) error {
	db := AnnouncementDB(ctx)
	var announcement Announcement
	if err := visibleAnnouncements(db, userID, guards).
		Joins("JOIN "+db.NamingStrategy.TableName("Announcement")+" AS a ON a.id = visible.id").
		Select("a.id, a.external").Where("a.id = ?", id).Take(&announcement).Error; err != nil {
		return err
	}
	recipient := announcement.Recipient(userID)
	recipient.ReadAt = common.GetTimestamp()
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "announcement_id"}, {Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"read_at"}),
	}).Create(&recipient).Error
}

type AnnouncementIdentity struct {
	ID          int    `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

func announcementIdentities(db *gorm.DB, ids []int) (map[int]*AnnouncementIdentity, error) {
	identities := make(map[int]*AnnouncementIdentity)
	if len(ids) == 0 {
		return identities, nil
	}
	var users []AnnouncementIdentity
	if err := db.Model(&User{}).Select("id", "username", "display_name").Where("id IN ?", ids).Find(&users).Error; err != nil {
		return nil, err
	}
	for i := range users {
		identities[users[i].ID] = &users[i]
	}
	return identities, nil
}

type AnnouncementReceipt struct {
	UserID  int                   `json:"user_id"`
	Member  *AnnouncementIdentity `json:"member"`
	State   string                `json:"state"`
	Reason  string                `json:"reason"`
	Channel string                `json:"channel"`
	Read    bool                  `json:"read"`
}

// Only persisted receipts are evidence. Older site-only broadcasts can have
// just the read markers. Current membership cannot reconstruct their audience.
func ListAnnouncementReceipts(ctx context.Context, id, before int64, state string, limit int) ([]AnnouncementReceipt, error) {
	db := AnnouncementDB(ctx)
	var publication Announcement
	if err := db.Select("id").Take(&publication, id).Error; err != nil {
		return nil, err
	}
	q := db.Model(&AnnouncementRecipient{}).Where("announcement_id = ?", id)
	if before > 0 {
		q = q.Where("user_id < ?", before)
	}
	if state == DeliveryPending {
		q = q.Where("state IN ?", []string{DeliveryPending, DeliverySending})
	} else if state != "" {
		q = q.Where("state = ?", state)
	}
	var rows []AnnouncementRecipient
	if err := q.Select("user_id", "state", "reason", "channel", "read_at").Order("user_id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := make([]int, len(rows))
	for i, r := range rows {
		ids[i] = r.UserID
	}
	users, err := announcementIdentities(db, ids)
	if err != nil {
		return nil, err
	}
	items := make([]AnnouncementReceipt, len(rows))
	for i, r := range rows {
		items[i] = AnnouncementReceipt{UserID: r.UserID, Member: users[r.UserID], State: r.State, Reason: r.Reason, Channel: r.Channel, Read: r.ReadAt > 0}
	}
	return items, nil
}

type AnnouncementProgress struct {
	Actor *AnnouncementIdentity `json:"actor"`
	Announcement
	Delivery       map[string]int64 `json:"delivery"`
	FailureReasons map[string]int64 `json:"failure_reasons"`
	Retryable      int64            `json:"retryable"`
}

func ListAnnouncementHistory(ctx context.Context, before int64, limit int) ([]AnnouncementProgress, error) {
	db := AnnouncementDB(ctx)
	query := db.Model(&Announcement{})
	if before > 0 {
		query = query.Where("id < ?", before)
	}
	announcements := make([]Announcement, 0)
	if err := query.Order("id DESC").Limit(limit).Find(&announcements).Error; err != nil {
		return nil, err
	}
	items := make([]AnnouncementProgress, len(announcements))
	if len(announcements) == 0 {
		return items, nil
	}
	actors := make([]int, 0, len(announcements))
	for _, a := range announcements {
		if a.ActorID > 0 {
			actors = append(actors, a.ActorID)
		}
	}
	users, err := announcementIdentities(db, actors)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(announcements))
	for i, announcement := range announcements {
		items[i] = AnnouncementProgress{
			Actor: users[announcement.ActorID], Announcement: announcement, Delivery: make(map[string]int64), FailureReasons: make(map[string]int64),
		}
		ids = append(ids, announcement.ID)
	}
	var counts []struct {
		AnnouncementID int64
		State          string
		Reason         string
		Total          int64
		Retryable      int64
	}
	err = db.Model(&AnnouncementRecipient{}).
		Select("announcement_id, state, reason, COUNT(*) AS total, SUM(CASE WHEN state = ? AND attempts < ? THEN 1 ELSE 0 END) AS retryable",
			DeliveryFailed, DeliveryMaxAttempts).
		Where("announcement_id IN ?", ids).Group("announcement_id, state, reason").Scan(&counts).Error
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]*AnnouncementProgress, len(items))
	for i := range items {
		byID[items[i].ID] = &items[i]
	}
	for _, count := range counts {
		item := byID[count.AnnouncementID]
		item.Delivery[count.State] += count.Total
		if count.Reason != "" {
			item.FailureReasons[count.Reason] += count.Total
		}
		item.Retryable += count.Retryable
	}
	return items, nil
}

func RetryAnnouncementDeliveries(ctx context.Context, announcementID int64) (int64, error) {
	result := AnnouncementDB(ctx).Model(&AnnouncementRecipient{}).
		Where("announcement_id = ? AND state = ? AND attempts < ?", announcementID, DeliveryFailed, DeliveryMaxAttempts).
		Updates(map[string]any{"state": DeliveryPending, "ready_at": 0, "channel": "", "reason": "", "deferrals": 0})
	return result.RowsAffected, result.Error
}

func AnnouncementRequestKey(actorID int, key string) string {
	return "manual:" + strconv.Itoa(actorID) + ":" + key
}
