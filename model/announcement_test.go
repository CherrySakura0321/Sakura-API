package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAnnouncementMigrationSQLite(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "fresh"
		if existing {
			name = "existing-v1.3-tables"
		}
		t.Run(name, func(t *testing.T) {
			db, err := openDatabase(sqliteDialector{sqlite.Dialector{DSN: ":memory:"}}, true)
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			previous, previousDialect := DB, common.MainDatabaseType()
			DB = db
			common.SetMainDatabaseType(common.DatabaseTypeSQLite)
			initCol()
			t.Cleanup(func() {
				DB = previous
				common.SetMainDatabaseType(previousDialect)
				initCol()
				require.NoError(t, sqlDB.Close())
			})

			const legacyAnnouncement = `[{"id":42,"content":"Legacy fixture","publishDate":"2026-12-01"}]`
			if existing {
				require.NoError(t, db.AutoMigrate(&User{}, &Option{}, &SystemTask{}, &SystemTaskLock{}))
				require.NoError(t, db.Create(&Option{Key: "console_setting.announcements", Value: legacyAnnouncement}).Error)
				require.NoError(t, db.Create(&User{Username: "legacy-member", AffCode: "legacy-aff", Setting: `{"notify_type":"email"}`}).Error)
			}
			require.NoError(t, migrateDB())
			var version string
			require.NoError(t, db.Raw("SELECT sqlite_version()").Scan(&version).Error)
			t.Log("SQLite", version)

			original := Announcement{RequestKey: "migration-fixture", Kind: AnnouncementManual, Audience: AnnouncementAll, External: true}
			require.NoError(t, db.Create(&original).Error)
			require.NoError(t, db.Exec("ALTER TABLE announcements DROP COLUMN admin_notify_by_default").Error)
			require.NoError(t, migrateDB())
			require.NoError(t, migrateDB())
			var upgraded Announcement
			require.NoError(t, db.Take(&upgraded, original.ID).Error)
			assert.False(t, upgraded.AdminNotifyByDefault)
			assert.False(t, upgraded.Subscribed(dto.UserSetting{}))
			require.True(t, db.Migrator().HasTable(&AnnouncementCatalogState{}))
			require.True(t, db.Migrator().HasIndex(&AnnouncementRecipient{}, "idx_announcement_delivery_due"))
			assert.Error(t, db.Create(&Announcement{RequestKey: original.RequestKey, Kind: original.Kind, Audience: original.Audience}).Error)
			var rows int64
			require.NoError(t, db.Model(&Announcement{}).Count(&rows).Error)
			assert.EqualValues(t, 1, rows)
			require.NoError(t, db.Model(&AnnouncementRecipient{}).Count(&rows).Error)
			assert.Zero(t, rows)

			if existing {
				var option Option
				require.NoError(t, db.Where(map[string]any{"key": "console_setting.announcements"}).Take(&option).Error)
				assert.Equal(t, legacyAnnouncement, option.Value)
				var member User
				require.NoError(t, db.Where("username = ?", "legacy-member").Take(&member).Error)
				assert.False(t, member.GetSetting().ModelListedNotifyEnabled)
				assert.Nil(t, member.GetSetting().AdminAnnouncementNotifyEnabled)
			}
		})
	}
}

func TestModelAnnouncementStillRequiresItsOwnSubscription(t *testing.T) {
	on := true
	settings := dto.UserSetting{AdminAnnouncementNotifyEnabled: &on}
	for _, kind := range []string{AnnouncementListed, AnnouncementDelisted, AnnouncementPrice} {
		publication := Announcement{Kind: kind, CreatedAt: 100}
		assert.False(t, publication.Subscribed(settings), kind)
	}
}
