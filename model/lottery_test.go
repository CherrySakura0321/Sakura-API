package model

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func setupLotteryTest(t *testing.T, dialect common.DatabaseType) {
	t.Helper()
	var driver gorm.Dialector
	switch dialect {
	case common.DatabaseTypeMySQL:
		dsn := os.Getenv("TEST_MYSQL_DSN")
		if dsn == "" {
			t.Skip("TEST_MYSQL_DSN is not configured")
		}
		driver = mysql.Open(dsn)
	case common.DatabaseTypePostgreSQL:
		dsn := os.Getenv("TEST_POSTGRES_DSN")
		if dsn == "" {
			t.Skip("TEST_POSTGRES_DSN is not configured")
		}
		driver = postgres.Open(dsn)
	default:
		driver = sqlite.Open("file:" + filepath.ToSlash(filepath.Join(t.TempDir(), "lottery.sqlite")) + "?_pragma=busy_timeout(5000)")
	}
	prefix := "lot_" + strconv.FormatInt(time.Now().UnixNano(), 36) + "_"
	db, err := gorm.Open(driver, &gorm.Config{NamingStrategy: schema.NamingStrategy{TablePrefix: prefix}})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(4)
	oldDB, oldLogDB := DB, LOG_DB
	oldMain, oldLog := common.MainDatabaseType(), common.LogDatabaseType()
	DB, LOG_DB = db, db
	common.SetDatabaseTypes(dialect, dialect)
	initCol()
	t.Cleanup(func() {
		if dialect != common.DatabaseTypeSQLite {
			assert.NoError(t, db.Migrator().DropTable(&LotteryDraw{}, &LotteryVersion{}, &LotteryState{}, &UserSubscription{}, &SubscriptionPlan{}, &User{}))
		}
		assert.NoError(t, conn.Close())
		DB, LOG_DB = oldDB, oldLogDB
		common.SetDatabaseTypes(oldMain, oldLog)
		initCol()
	})
	require.NoError(t, db.AutoMigrate(&User{}, &SubscriptionPlan{}, &UserSubscription{}))
	versionSQL := "SELECT VERSION()"
	if dialect == common.DatabaseTypeSQLite {
		versionSQL = "SELECT sqlite_version()"
	}
	var version string
	require.NoError(t, db.Raw(versionSQL).Scan(&version).Error)
	t.Logf("database version: %s", version)
	legacy := User{Username: "legacy", AffCode: "legacy", Group: "default", Status: common.UserStatusEnabled, Quota: 42}
	require.NoError(t, db.Create(&legacy).Error)
	for range 2 {
		require.NoError(t, db.AutoMigrate(&LotteryState{}, &LotteryVersion{}, &LotteryDraw{}))
	}
	var existing User
	require.NoError(t, db.First(&existing, legacy.Id).Error)
	assert.Equal(t, 42, existing.Quota)
}

func lotteryTestUser(t *testing.T, name string, balance int) User {
	t.Helper()
	user := User{Username: name, AffCode: name, Status: common.UserStatusEnabled, Group: "default", Quota: balance}
	require.NoError(t, DB.Create(&user).Error)
	return user
}

func lotteryTestConfig(prizes ...LotteryPrize) LotteryConfig {
	return LotteryConfig{DefaultPool: "pool", Festivals: []string{"new-year"},
		Pools: []LotteryPool{{ID: "pool", Name: "Pool", Prizes: prizes}}}
}

func openTestLottery(t *testing.T, cfg LotteryConfig, clock func() time.Time) {
	t.Helper()
	require.NoError(t, SaveLotteryConfig(1, 0, cfg, clock))
	require.NoError(t, SetLotteryEnabled(1, 1, true, clock))
	require.NoError(t, ControlLottery(1, LotteryControl{Revision: 2, Action: "open", PoolID: "pool"}, clock))
}

func TestLotteryCalendarAndSettingsVersions(t *testing.T) {
	for _, tc := range []struct{ utc, day, festival string }{
		{"2025-12-31T15:59:59Z", "2025-12-31", ""},
		{"2025-12-31T16:00:00Z", "2026-01-01", "new-year"},
		{"2026-02-16T16:00:00Z", "2026-02-17", "spring-festival"},
		{"2027-02-05T16:00:00Z", "2027-02-06", "spring-festival"},
		{"2026-04-04T16:00:00Z", "2026-04-05", "qingming"},
		{"2026-06-18T16:00:00Z", "2026-06-19", "dragon-boat"},
		{"2026-09-24T16:00:00Z", "2026-09-25", "mid-autumn"},
	} {
		t.Run(tc.day, func(t *testing.T) {
			at, err := time.Parse(time.RFC3339, tc.utc)
			require.NoError(t, err)
			assert.Equal(t, tc.day, LotteryDay(at))
			for day, matched := range lotteryFestivals(at) {
				assert.Equal(t, tc.festival == day, matched, day)
			}
		})
	}
	setupLotteryTest(t, common.DatabaseTypeSQLite)
	user := lotteryTestUser(t, "day", 0)
	at := time.Date(2026, 1, 1, 11, 0, 0, 0, lotteryZone)
	clock := func() time.Time { return at }
	cfg := lotteryTestConfig(LotteryPrize{ID: "prize", Name: "First", Kind: lotteryBalance, Quota: 5, Weight: LotteryWeightTotal})
	invalid := lotteryTestConfig(LotteryPrize{ID: "prize", Name: "First", Kind: lotteryBalance, Quota: 5, Weight: LotteryWeightTotal - 1})
	require.ErrorContains(t, SaveLotteryConfig(1, 0, invalid, clock), "100%")
	require.NoError(t, SaveLotteryConfig(1, 0, cfg, clock))
	preview, err := GetLotteryPreview(user.Id, at)
	require.NoError(t, err)
	assert.False(t, preview.Open)
	require.NoError(t, SetLotteryEnabled(1, 1, true, clock))
	preview, err = GetLotteryPreview(user.Id, at)
	require.NoError(t, err)
	assert.Equal(t, "new-year", preview.Activity)
	cfg.Festivals = []string{"spring-festival"}
	cfg.Pools[0].Prizes[0].Quota = 12
	require.NoError(t, SaveLotteryConfig(1, 2, cfg, clock))
	require.ErrorIs(t, SaveLotteryConfig(1, 2, cfg, clock), errLotteryConfigChanged)
	require.NoError(t, ControlLottery(2, LotteryControl{Revision: 3, Action: "pause"}, clock))
	preview, err = GetLotteryPreview(user.Id, at)
	require.NoError(t, err)
	assert.False(t, preview.Open)
	require.NoError(t, ControlLottery(2, LotteryControl{Revision: 4, Action: "open", PoolID: "pool", Until: at.Add(30 * time.Hour).Unix()}, clock))
	preview, err = GetLotteryPreview(user.Id, at)
	require.NoError(t, err)
	require.True(t, preview.Open)
	assert.Equal(t, 5, preview.Offers[0].Quota)
	first, err := DrawLottery(user.Id, preview.Quote, clock)
	require.NoError(t, err)
	require.NoError(t, ControlLottery(2, LotteryControl{Revision: 5, Action: "pause"}, clock))
	require.NoError(t, ControlLottery(2, LotteryControl{Revision: 6, Action: "open", PoolID: "pool", Until: at.Add(30 * time.Hour).Unix()}, clock))
	again, err := DrawLottery(user.Id, preview.Quote, clock)
	require.NoError(t, err)
	assert.Equal(t, first.ID, again.ID)
	at = lotteryNextDay(at)
	preview, err = GetLotteryPreview(user.Id, at)
	require.NoError(t, err)
	require.True(t, preview.CanDraw)
	assert.Equal(t, 12, preview.Offers[0].Quota)
	versions, count, err := ListLotteryVersions(0, 10)
	require.NoError(t, err)
	assert.EqualValues(t, 7, count)
	assert.Equal(t, "open", versions[0].Action)
	require.NoError(t, SetLotteryEnabled(1, 7, false, clock))
	require.Error(t, ControlLottery(2, LotteryControl{Revision: 8, Action: "open", PoolID: "pool"}, clock))
}

func TestLotteryMigrationOnSQLiteRestart(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(fmt.Sprintf("existing=%t", existing), func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
			require.NoError(t, err)
			conn, err := db.DB()
			require.NoError(t, err)
			conn.SetMaxOpenConns(1)
			previous, deadline := DB, LegacyAccessTokenRetireAt()
			DB = db
			t.Cleanup(func() {
				DB = previous
				legacyAccessTokenRetireAt.Store(deadline)
				assert.NoError(t, conn.Close())
			})
			if existing {
				require.NoError(t, db.AutoMigrate(&User{}, &SubscriptionPlan{}, &UserSubscription{}))
				require.NoError(t, db.Create(&User{Id: 100, Username: "existing", Status: common.UserStatusEnabled, Quota: 123}).Error)
				require.NoError(t, db.Create(&SubscriptionPlan{Id: 100, Title: "Existing plan", DurationUnit: SubscriptionDurationDay, DurationValue: 7}).Error)
				require.NoError(t, db.Create(&UserSubscription{Id: 100, UserId: 100, PlanId: 100, Source: "order", Status: "active", AmountUsed: 27}).Error)
			}
			require.NoError(t, migrateDB())
			require.NoError(t, migrateDB())
			assert.True(t, db.Migrator().HasTable(&LotteryState{}))
			assert.True(t, db.Migrator().HasTable(&LotteryVersion{}))
			assert.True(t, db.Migrator().HasIndex(&LotteryDraw{}, "idx_lottery_user_day"))
			if existing {
				var user User
				var sub UserSubscription
				require.NoError(t, db.First(&user, 100).Error)
				require.NoError(t, db.First(&sub, 100).Error)
				assert.Equal(t, 123, user.Quota)
				assert.EqualValues(t, 27, sub.AmountUsed)
				assert.Equal(t, "order", sub.Source)
			}
		})
	}
}

func TestLotteryStockAndDailyLimit(t *testing.T) {
	for _, dialect := range []common.DatabaseType{common.DatabaseTypeSQLite, common.DatabaseTypeMySQL, common.DatabaseTypePostgreSQL} {
		t.Run(fmt.Sprint(dialect), func(t *testing.T) {
			setupLotteryTest(t, dialect)
			cfg := lotteryTestConfig(
				LotteryPrize{ID: "last", Name: "Limited", Kind: lotteryBalance, Quota: 25, DailyLimit: 1, Weight: LotteryWeightTotal},
				LotteryPrize{ID: "fallback", Name: "Fallback", Kind: lotteryBalance, Quota: 6},
			)
			cfg.Pools[0].Fallback = "fallback"
			cfg.Pools = append(cfg.Pools, LotteryPool{ID: "other-pool", Name: "Other pool", Fallback: "fallback", Prizes: cfg.Pools[0].Prizes})
			at := time.Now()
			clock := func() time.Time { return at }
			openTestLottery(t, cfg, clock)
			users := []User{lotteryTestUser(t, "one", 0), lotteryTestUser(t, "two", 0)}
			var quotes []string
			for _, user := range users {
				preview, err := GetLotteryPreview(user.Id, at)
				require.NoError(t, err)
				quotes = append(quotes, preview.Quote)
			}
			start := make(chan struct{})
			var wg sync.WaitGroup
			var results [2]LotteryRecord
			var failures [2]error
			for i := range users {
				wg.Go(func() {
					<-start
					results[i], failures[i] = DrawLottery(users[i].Id, quotes[i], clock)
				})
			}
			close(start)
			wg.Wait()
			winner, loser := 0, 1
			if failures[0] != nil {
				winner, loser = 1, 0
			}
			require.NoError(t, failures[winner])
			require.ErrorIs(t, failures[loser], errLotteryQuote)
			assert.Equal(t, "last", results[winner].PrizeID)
			assert.Equal(t, lotterySent, results[winner].Status)
			_, err := RetryLotteryReward(results[winner].ID, users[loser].Id)
			require.ErrorIs(t, err, gorm.ErrRecordNotFound)
			again, err := DrawLottery(users[winner].Id, quotes[winner], clock)
			require.NoError(t, err)
			assert.Equal(t, results[winner].ID, again.ID)
			require.NoError(t, ControlLottery(1, LotteryControl{Revision: 3, Action: "pause"}, clock))
			require.NoError(t, ControlLottery(1, LotteryControl{Revision: 4, Action: "open", PoolID: "other-pool"}, clock))
			otherPool, err := GetLotteryPreview(users[loser].Id, at)
			require.NoError(t, err)
			assert.False(t, otherPool.Offers[0].SoldOut)
			require.NoError(t, ControlLottery(1, LotteryControl{Revision: 5, Action: "open", PoolID: "pool"}, clock))
			preview, err := GetLotteryPreview(users[loser].Id, at)
			require.NoError(t, err)
			assert.True(t, preview.Offers[0].SoldOut)
			assert.EqualValues(t, LotteryWeightTotal, preview.Offers[1].Weight)
			fallback, err := DrawLottery(users[loser].Id, preview.Quote, clock)
			require.NoError(t, err)
			assert.Equal(t, "fallback", fallback.PrizeID)
			_, count, stats, err := ListLotteryHistory(0, LotteryHistoryFilter{Day: LotteryDay(at), Activity: "manual"}, 0, 20)
			require.NoError(t, err)
			assert.EqualValues(t, 2, count)
			assert.Equal(t, LotteryStats{Participants: 2, Balance: "31"}, stats)
		})
	}
}

func TestLotteryFailedRewardCanOnlySendOriginalOnce(t *testing.T) {
	setupLotteryTest(t, common.DatabaseTypeSQLite)
	user := lotteryTestUser(t, "pending", common.MaxWalletQuota)
	clock := time.Now
	cfg := lotteryTestConfig(LotteryPrize{ID: "balance", Name: "Original", Kind: lotteryBalance, Quota: 5, Weight: LotteryWeightTotal, DailyLimit: 1},
		LotteryPrize{ID: "fallback", Name: "Fallback", Kind: lotteryBalance, Quota: 7})
	cfg.Pools[0].Fallback = "fallback"
	openTestLottery(t, cfg, clock)
	preview, err := GetLotteryPreview(user.Id, clock())
	require.NoError(t, err)
	var a, b LotteryRecord
	var errA, errB error
	var wg sync.WaitGroup
	wg.Go(func() { a, errA = DrawLottery(user.Id, preview.Quote, clock) })
	wg.Go(func() { b, errB = DrawLottery(user.Id, preview.Quote, clock) })
	wg.Wait()
	require.NoError(t, errA)
	require.NoError(t, errB)
	assert.Equal(t, a.ID, b.ID)
	assert.Equal(t, lotteryPending, a.Status)
	other := lotteryTestUser(t, "other", 0)
	otherPreview, err := GetLotteryPreview(other.Id, clock())
	require.NoError(t, err)
	assert.True(t, otherPreview.Offers[0].SoldOut)
	require.NoError(t, ControlLottery(1, LotteryControl{Revision: 3, Action: "pause"}, clock))
	require.NoError(t, DB.Model(&User{}).Where("id = ?", user.Id).Update("quota", 0).Error)
	wg.Go(func() { a, errA = RetryLotteryReward(a.ID, 0) })
	wg.Go(func() { b, errB = RetryLotteryReward(b.ID, user.Id) })
	wg.Wait()
	require.NoError(t, errA)
	require.NoError(t, errB)
	assert.Equal(t, lotterySent, a.Status)
	assert.Equal(t, a.ID, b.ID)
	require.NoError(t, DB.First(&user, user.Id).Error)
	assert.Equal(t, 5, user.Quota)
}

func TestLotterySubscriptionRules(t *testing.T) {
	setupLotteryTest(t, common.DatabaseTypeSQLite)
	payment := operation_setting.GetPaymentSetting()
	old := *payment
	t.Cleanup(func() { *payment = old })
	payment.ComplianceConfirmed, payment.ComplianceTermsVersion = true, operation_setting.CurrentComplianceTermsVersion
	user := lotteryTestUser(t, "subscription", 0)
	plan := SubscriptionPlan{Title: "Prize plan", DurationUnit: SubscriptionDurationHour, DurationValue: 2, TotalAmount: 100, MaxPurchasePerUser: 1, LimitOnePerCycle: true, QuotaResetPeriod: SubscriptionResetCustom, QuotaResetCustomSeconds: 3600, UpgradeGroup: "vip"}
	require.NoError(t, DB.Create(&plan).Error)
	oldPurchase := UserSubscription{UserId: user.Id, PlanId: plan.Id, Source: "order", Status: "expired", EndTime: time.Now().Unix() - 60}
	require.NoError(t, DB.Create(&oldPurchase).Error)
	prize := LotteryPrize{ID: "sub", Name: "A subscription", PlanID: plan.Id, Kind: lotterySubscription, Conflict: lotteryRenew, Compensation: 8, Weight: LotteryWeightTotal}
	openTestLottery(t, lotteryTestConfig(prize), time.Now)
	preview, err := GetLotteryPreview(user.Id, time.Now())
	require.NoError(t, err)
	assert.Equal(t, lotterySubscription, preview.Offers[0].Kind)
	result, err := DrawLottery(user.Id, preview.Quote, time.Now)
	require.NoError(t, err)
	assert.Equal(t, lotterySent, result.Status)
	var held UserSubscription
	require.NoError(t, DB.Where("user_id = ? AND source = ?", user.Id, SubscriptionSourceLottery).First(&held).Error)
	require.NoError(t, DB.Delete(&oldPurchase).Error)
	assert.ErrorContains(t, CheckSubscriptionPurchaseEligibility(user.Id, &plan), "after your current subscription expires")
	unlimited := plan
	unlimited.LimitOnePerCycle = false
	assert.NoError(t, CheckSubscriptionPurchaseEligibility(user.Id, &unlimited))

	now := time.Now().Unix()
	held.EndTime, held.AmountUsed, held.NextResetTime, held.LastResetTime = now+90, 37, 0, now-60
	require.NoError(t, DB.Save(&held).Error)
	grant := lotterySubscriptionReward(prize, lotteryPlanSnapshot(&plan), []UserSubscription{held}, now)
	require.Equal(t, lotteryRenewal, grant.Kind)
	var extended *UserSubscription
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
		var err error
		extended, _, err = deliverLotterySubscription(tx, user.Id, grant)
		return err
	}))
	assert.Equal(t, held.EndTime+7200, extended.EndTime)
	assert.EqualValues(t, 37, extended.AmountUsed)
	assert.EqualValues(t, 100, extended.AmountTotal)
	assert.Equal(t, held.LastResetTime+3600, extended.NextResetTime)
	assert.Equal(t, "default", extended.PrevUserGroup)
	plan.QuotaResetPeriod = SubscriptionResetNever
	end, quota, err := lotteryRenewalValues(&held, &plan)
	require.NoError(t, err)
	assert.Equal(t, held.EndTime+7200, end)
	assert.EqualValues(t, 200, quota)

	other := UserSubscription{Id: 999, PlanId: 222, EndTime: now + 100, UpgradeGroup: "other"}
	grant = lotterySubscriptionReward(prize, lotteryPlanSnapshot(&plan), []UserSubscription{other, held}, now)
	assert.Equal(t, lotteryBalance, grant.Kind)
	assert.Equal(t, 8, grant.Quota)
	prize.Conflict = lotteryNone
	assert.Equal(t, lotteryNone, lotterySubscriptionReward(prize, &plan, []UserSubscription{other}, now).Kind)
	prize.Conflict = lotteryRedistribute
	assert.Equal(t, lotteryRedistribute, lotterySubscriptionReward(prize, &plan, []UserSubscription{other}, now).Kind)
	_, statsCount, stats, err := ListLotteryHistory(0, LotteryHistoryFilter{Day: preview.Day}, 0, 20)
	require.NoError(t, err)
	assert.EqualValues(t, 1, statsCount)
	assert.Equal(t, LotteryStats{Participants: 1, Balance: "0", Subscriptions: 1}, stats)
	require.NoError(t, DB.Model(&UserSubscription{}).Where("id = ?", held.Id).Update("end_time", now-1).Error)
	count, err := ExpireDueSubscriptions(10)
	require.NoError(t, err)
	assert.Equal(t, 1, count)
	require.NoError(t, DB.First(&user, user.Id).Error)
	assert.Equal(t, "default", user.Group)
}

func TestLotteryRedistributionDoesNotRaiseNoPrizeOdds(t *testing.T) {
	offers := []LotteryOffer{
		{Weight: 200_000, grant: lotteryGrant{Kind: lotteryNone}},
		{Weight: 100_000, grant: lotteryGrant{Kind: lotteryBalance}},
		{Weight: 300_000, grant: lotteryGrant{Kind: lotterySubscription}},
	}
	redistributeLotteryWeight(offers, 400_000)
	assert.EqualValues(t, 200_000, offers[0].Weight)
	assert.EqualValues(t, 200_000, offers[1].Weight)
	assert.EqualValues(t, 600_000, offers[2].Weight)
	assert.False(t, lotteryRealOffer(offers[0]))
}

func TestLotteryNoEligiblePrizeLeavesTheDailyChance(t *testing.T) {
	setupLotteryTest(t, common.DatabaseTypeSQLite)
	payment := operation_setting.GetPaymentSetting()
	old := *payment
	t.Cleanup(func() { *payment = old })
	payment.ComplianceConfirmed, payment.ComplianceTermsVersion = true, operation_setting.CurrentComplianceTermsVersion
	user := lotteryTestUser(t, "ineligible", 0)
	plan := SubscriptionPlan{Title: "Prize plan", DurationUnit: SubscriptionDurationHour, DurationValue: 1, UpgradeGroup: "vip"}
	require.NoError(t, DB.Create(&plan).Error)
	prize := LotteryPrize{ID: "sub", Name: "A subscription", PlanID: plan.Id, Kind: lotterySubscription, Conflict: lotteryRedistribute, Weight: LotteryWeightTotal}
	now := time.Date(2026, time.December, 31, 14, 0, 0, 0, lotteryZone)
	clock := func() time.Time { return now }
	openTestLottery(t, lotteryTestConfig(prize), clock)
	before, err := GetLotteryPreview(user.Id, now)
	require.NoError(t, err)
	require.True(t, before.CanDraw)
	held := UserSubscription{UserId: user.Id, PlanId: plan.Id, EndTime: now.Add(time.Hour).Unix(), Status: "active", UpgradeGroup: "vip"}
	require.NoError(t, DB.Create(&held).Error)
	_, err = DrawLottery(user.Id, before.Quote, clock)
	require.ErrorIs(t, err, errLotteryQuote)
	after, err := GetLotteryPreview(user.Id, now)
	require.NoError(t, err)
	assert.False(t, after.CanDraw)
	assert.Nil(t, after.Today)
	_, count, _, err := ListLotteryHistory(user.Id, LotteryHistoryFilter{}, 0, 20)
	require.NoError(t, err)
	assert.Zero(t, count)
}
