package model

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"gorm.io/gorm"
)

const (
	SubscriptionSourceLottery = "lottery"
	lotteryRenewal            = "renewal"
	lotteryPending            = "pending"
	lotterySent               = "sent"
)

var (
	errLotteryClosed         = common.NewMessage("The draw is closed")
	errLotteryQuote          = common.NewMessage("The prizes or odds changed. Check them before drawing again")
	errLotteryNoPrizes       = common.NewMessage("There are no prizes you can win right now")
	errLotteryOriginalReward = errors.New("original lottery reward cannot be sent now")
)

type LotteryDraw struct {
	ID        int    `json:"id"`
	UserID    int    `gorm:"uniqueIndex:idx_lottery_user_day;not null" json:"user_id"`
	Username  string `gorm:"size:64" json:"username"`
	Day       string `gorm:"size:10;uniqueIndex:idx_lottery_user_day;index:idx_lottery_stock,priority:1;index:idx_lottery_day_activity,priority:1;not null" json:"day"`
	PoolID    string `gorm:"size:64;index:idx_lottery_stock,priority:2;not null" json:"pool_id"`
	PoolName  string `gorm:"size:400" json:"pool_name"`
	Activity  string `gorm:"size:64;index:idx_lottery_day_activity,priority:2;not null" json:"activity"`
	Version   int64  `json:"version"`
	Revision  int64  `json:"revision"`
	PrizeID   string `gorm:"size:64;index:idx_lottery_stock,priority:3;not null" json:"prize_id"`
	PrizeName string `gorm:"size:400" json:"prize_name"`
	Reserved  bool   `gorm:"index:idx_lottery_stock,priority:4" json:"-"`
	Offers    string `gorm:"type:text" json:"-"`
	Reward    string `gorm:"type:text" json:"-"`
	Kind      string `gorm:"size:20" json:"kind"`
	Status    string `gorm:"size:20" json:"status"`
	Balance   int    `json:"balance"`
	PlanTitle string `gorm:"size:128" json:"plan_title"`
	EndsAt    int64  `json:"ends_at"`
	CreatedAt int64  `json:"created_at"`
	SentAt    int64  `json:"sent_at"`
}

type LotteryOffer struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Weight        int64  `json:"weight"`
	SoldOut       bool   `json:"sold_out"`
	Quota         int    `json:"quota"`
	PlanTitle     string `json:"plan_title"`
	DurationUnit  string `json:"duration_unit,omitempty"`
	DurationValue int    `json:"duration_value,omitempty"`
	CustomSeconds int64  `json:"custom_seconds,omitempty"`
	Conflict      string `json:"conflict"`
	Compensation  int    `json:"compensation"`
	grant         lotteryGrant
	reserve       bool
}

type lotteryGrant struct {
	Kind           string            `json:"kind"`
	Quota          int               `json:"quota,omitempty"`
	Plan           *SubscriptionPlan `json:"plan,omitempty"`
	SubscriptionID int               `json:"subscription_id,omitempty"`
}

type LotteryRecord struct {
	LotteryDraw
	Odds []LotteryOffer `json:"odds"`
}

type LotteryPreview struct {
	Day      string         `json:"day"`
	Open     bool           `json:"open"`
	CanDraw  bool           `json:"can_draw"`
	Activity string         `json:"activity"`
	PoolName string         `json:"pool_name"`
	ClosesAt int64          `json:"closes_at"`
	Offers   []LotteryOffer `json:"offers"`
	Quote    string         `json:"quote"`
	Today    *LotteryRecord `json:"today,omitempty"`
	poolID   string
	version  int64
	revision int64
}

func lotteryRecord(row LotteryDraw) (LotteryRecord, error) {
	result := LotteryRecord{LotteryDraw: row}
	err := common.UnmarshalJsonStr(row.Offers, &result.Odds)
	return result, err
}

func findLotteryDraw(tx *gorm.DB, userID int, day string) (*LotteryDraw, error) {
	var row LotteryDraw
	result := tx.Where("user_id = ? AND day = ?", userID, day).Limit(1).Find(&row)
	if result.Error == nil && result.RowsAffected == 0 {
		return nil, nil
	}
	return &row, result.Error
}

func lotteryPoolForDay(cfg *LotteryConfig, state LotteryState, now time.Time) (*LotteryPool, string, int64) {
	if !state.Enabled {
		return nil, "", 0
	}
	if state.ManualUntil > now.Unix() {
		if pool := cfg.pool(state.ManualPool); pool != nil {
			return pool, "manual-" + strconv.FormatInt(state.ManualActivity, 10), state.ManualUntil
		}
	}
	if state.PausedDay == LotteryDay(now) {
		return nil, "", 0
	}
	matching := lotteryFestivals(now)
	for _, rule := range cfg.FestivalPools {
		if matching[rule.Festival] && slices.Contains(cfg.Festivals, rule.Festival) {
			return cfg.pool(rule.PoolID), rule.Festival, lotteryNextDay(now).Unix()
		}
	}
	for _, festival := range cfg.Festivals {
		if matching[festival] {
			return cfg.pool(cfg.DefaultPool), festival, lotteryNextDay(now).Unix()
		}
	}
	return nil, "", 0
}

func GetLotteryPreview(userID int, now time.Time) (LotteryPreview, error) {
	state, err := loadLotteryState(DB)
	if err != nil {
		return LotteryPreview{}, err
	}
	return prepareLotteryPreview(DB, state, userID, now, false)
}

func prepareLotteryPreview(tx *gorm.DB, state LotteryState, userID int, now time.Time, forDraw bool) (LotteryPreview, error) {
	preview := LotteryPreview{Day: LotteryDay(now), Offers: []LotteryOffer{}, revision: state.Revision}
	today, err := findLotteryDraw(tx, userID, preview.Day)
	if err != nil {
		return preview, err
	}
	if today != nil {
		record, err := lotteryRecord(*today)
		if err != nil {
			return preview, err
		}
		preview.Today = &record
	}
	preview.version = state.effectiveVersion(preview.Day)
	if !state.Enabled || preview.version == 0 {
		return preview, nil
	}
	cfg, err := readLotteryConfig(tx, preview.version)
	if err != nil {
		return preview, err
	}
	pool, activity, closesAt := lotteryPoolForDay(&cfg, state, now)
	if pool == nil {
		return preview, nil
	}
	preview.Open, preview.poolID, preview.PoolName = true, pool.ID, pool.Name
	preview.Activity, preview.ClosesAt = activity, closesAt
	preview.Offers, err = lotteryOffers(tx, pool, userID, preview.Day, now.Unix(), forDraw)
	if err != nil {
		return preview, err
	}
	if preview.Today != nil || !slices.ContainsFunc(preview.Offers, lotteryRealOffer) {
		return preview, nil
	}
	grants := make([]lotteryGrant, 0, len(preview.Offers))
	for _, offer := range preview.Offers {
		grants = append(grants, offer.grant)
	}
	encoded, err := common.Marshal(struct {
		UserID int
		LotteryPreview
		Version int64
		PoolID  string
		Grants  []lotteryGrant
	}{userID, preview, preview.version, preview.poolID, grants})
	if err != nil {
		return preview, err
	}
	hash := sha256.Sum256(encoded)
	preview.CanDraw, preview.Quote = true, hex.EncodeToString(hash[:])
	return preview, nil
}

func lotteryRealOffer(offer LotteryOffer) bool {
	return offer.Weight > 0 && offer.grant.Kind != lotteryNone && offer.grant.Kind != ""
}

func lotteryOffers(tx *gorm.DB, pool *LotteryPool, userID int, day string, now int64, forDraw bool) ([]LotteryOffer, error) {
	var stock []struct {
		PrizeID string
		Count   int64
	}
	if err := tx.Model(&LotteryDraw{}).Select("prize_id, count(*) AS count").
		Where("day = ? AND pool_id = ? AND reserved = ?", day, pool.ID, true).
		Group("prize_id").Scan(&stock).Error; err != nil {
		return nil, err
	}
	counts := make(map[string]int64, len(stock))
	for _, item := range stock {
		counts[item.PrizeID] = item.Count
	}
	planIDs := make([]int, 0, len(pool.Prizes))
	for _, prize := range pool.Prizes {
		if prize.Kind == lotterySubscription {
			planIDs = append(planIDs, prize.PlanID)
		}
	}
	plans := make(map[int]*SubscriptionPlan, len(planIDs))
	var held []UserSubscription
	if len(planIDs) != 0 && operation_setting.IsPaymentComplianceConfirmed() {
		var rows []SubscriptionPlan
		if err := tx.Where("id IN ?", planIDs).Find(&rows).Error; err != nil {
			return nil, err
		}
		for i := range rows {
			plans[rows[i].Id] = lotteryPlanSnapshot(&rows[i])
		}
		query := tx
		if forDraw {
			// A payment may have completed while this draw was waiting for the
			// user's row lock. A locking read sees it even under REPEATABLE READ.
			query = lockForUpdate(tx)
		}
		if err := query.Where("user_id = ? AND status = ? AND end_time > ?", userID, "active", now).
			Order("end_time desc, id desc").Find(&held).Error; err != nil {
			return nil, err
		}
	}
	var soldOutWeight, redistributed int64
	offers := make([]LotteryOffer, 0, len(pool.Prizes))
	for _, prize := range pool.Prizes {
		offer := LotteryOffer{ID: prize.ID, Name: prize.Name, Kind: prize.Kind, Weight: prize.Weight,
			Conflict: prize.Conflict, Compensation: prize.Compensation, reserve: true}
		if prize.DailyLimit > 0 && counts[prize.ID] >= int64(prize.DailyLimit) {
			soldOutWeight += offer.Weight
			offer.Weight, offer.SoldOut = 0, true
			offers = append(offers, offer)
			continue
		}
		offer.grant = lotteryGrant{Kind: prize.Kind, Quota: prize.Quota}
		if prize.Kind == lotterySubscription {
			offer.grant = lotterySubscriptionReward(prize, plans[prize.PlanID], held, now)
			switch offer.grant.Kind {
			case lotteryRedistribute:
				redistributed += offer.Weight
				offer.Weight = 0
			case lotteryNone:
				offer.reserve = false
			}
		}
		offer.Kind, offer.Quota = offer.grant.Kind, offer.grant.Quota
		if offer.grant.Plan != nil {
			plan := offer.grant.Plan
			offer.PlanTitle, offer.DurationUnit = plan.Title, plan.DurationUnit
			offer.DurationValue, offer.CustomSeconds = plan.DurationValue, plan.CustomSeconds
		}
		offers = append(offers, offer)
	}
	for i := range offers {
		if offers[i].ID == pool.Fallback {
			offers[i].Weight += soldOutWeight
			break
		}
	}
	redistributeLotteryWeight(offers, redistributed)
	return offers, nil
}

func redistributeLotteryWeight(offers []LotteryOffer, weight int64) {
	if weight == 0 {
		return
	}
	var total int64
	for _, offer := range offers {
		if lotteryRealOffer(offer) {
			total += offer.Weight
		}
	}
	if total == 0 {
		return
	}
	type share struct {
		index     int
		remainder int64
	}
	shares := make([]share, 0, len(offers))
	left := weight
	for i := range offers {
		if !lotteryRealOffer(offers[i]) {
			continue
		}
		amount := weight * offers[i].Weight
		offers[i].Weight += amount / total
		left -= amount / total
		shares = append(shares, share{i, amount % total})
	}
	slices.SortStableFunc(shares, func(a, b share) int {
		return int(b.remainder - a.remainder)
	})
	for _, extra := range shares[:left] {
		offers[extra.index].Weight++
	}
}

func lotteryPlanSnapshot(plan *SubscriptionPlan) *SubscriptionPlan {
	return &SubscriptionPlan{Id: plan.Id, Title: plan.Title, DurationUnit: plan.DurationUnit,
		DurationValue: plan.DurationValue, CustomSeconds: plan.CustomSeconds, TotalAmount: plan.TotalAmount,
		QuotaResetPeriod: plan.QuotaResetPeriod, QuotaResetCustomSeconds: plan.QuotaResetCustomSeconds,
		UpgradeGroup: plan.UpgradeGroup, DowngradeGroup: plan.DowngradeGroup,
		AllowWalletOverflow: plan.AllowWalletOverflow, LimitOnePerCycle: plan.LimitOnePerCycle}
}

func lotteryChangesGroup(up, down string) bool {
	return strings.TrimSpace(up) != "" || strings.TrimSpace(down) != ""
}

func lotteryHasGroupSubscription(held []UserSubscription, except int) bool {
	return slices.ContainsFunc(held, func(sub UserSubscription) bool {
		return sub.Id != except && lotteryChangesGroup(sub.UpgradeGroup, sub.DowngradeGroup)
	})
}

func lotterySubscriptionReward(prize LotteryPrize, plan *SubscriptionPlan, held []UserSubscription, now int64) lotteryGrant {
	if plan != nil {
		var same *UserSubscription
		for i := range held {
			if held[i].PlanId == plan.Id {
				same = &held[i]
				break
			}
		}
		groupConflict := lotteryChangesGroup(plan.UpgradeGroup, plan.DowngradeGroup) && lotteryHasGroupSubscription(held, 0)
		end, err := calcPlanEndTime(time.Unix(now, 0), plan)
		if (!plan.LimitOnePerCycle || same == nil) && !groupConflict && err == nil && end > now {
			return lotteryGrant{Kind: lotterySubscription, Plan: plan}
		}
		if prize.Conflict == lotteryRenew && same != nil &&
			(!lotteryChangesGroup(same.UpgradeGroup, same.DowngradeGroup) || !lotteryHasGroupSubscription(held, same.Id)) {
			if _, _, err := lotteryRenewalValues(same, plan); err == nil {
				return lotteryGrant{Kind: lotteryRenewal, Plan: plan, SubscriptionID: same.Id}
			}
		}
	}
	switch prize.Conflict {
	case lotteryRenew, lotteryBalance:
		return lotteryGrant{Kind: lotteryBalance, Quota: prize.Compensation}
	case lotteryRedistribute:
		return lotteryGrant{Kind: lotteryRedistribute}
	default:
		return lotteryGrant{Kind: lotteryNone}
	}
}

func lotteryRenewalValues(sub *UserSubscription, plan *SubscriptionPlan) (int64, int64, error) {
	end, err := calcPlanEndTime(time.Unix(sub.EndTime, 0), plan)
	if err != nil || end <= sub.EndTime {
		return 0, 0, errLotteryOriginalReward
	}
	quota := sub.AmountTotal
	if NormalizeResetPeriod(plan.QuotaResetPeriod) == SubscriptionResetNever && quota != 0 {
		if plan.TotalAmount == 0 {
			quota = 0 // Unlimited plus any remaining quota is still unlimited.
		} else {
			if plan.TotalAmount < 0 || quota > math.MaxInt64-plan.TotalAmount {
				return 0, 0, errLotteryOriginalReward
			}
			quota += plan.TotalAmount
		}
	}
	return end, quota, nil
}

func chooseLotteryOffer(offers []LotteryOffer) (LotteryOffer, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(LotteryWeightTotal))
	if err != nil {
		return LotteryOffer{}, err
	}
	index := n.Int64()
	for _, offer := range offers {
		index -= offer.Weight
		if index < 0 {
			return offer, nil
		}
	}
	return LotteryOffer{}, errors.New("invalid lottery weights")
}

func DrawLottery(userID int, quote string, clock func() time.Time) (LotteryRecord, error) {
	var row LotteryDraw
	err := DB.Transaction(func(tx *gorm.DB) error {
		state, err := lockLotteryState(tx)
		if err != nil {
			return err
		}
		var user User
		if err := lockForUpdate(tx).Select("id", "username", "status").First(&user, userID).Error; err != nil {
			return err
		}
		if user.Status != common.UserStatusEnabled {
			return common.NewMessage("This account cannot enter the draw")
		}
		now := clock()
		preview, err := prepareLotteryPreview(tx, state, userID, now, true)
		if err != nil {
			return err
		}
		if preview.Today != nil {
			row = preview.Today.LotteryDraw
			return nil
		}
		if !preview.Open {
			return errLotteryClosed
		}
		if preview.Quote != quote {
			return errLotteryQuote
		}
		if !preview.CanDraw {
			return errLotteryNoPrizes
		}
		winner, err := chooseLotteryOffer(preview.Offers)
		if err != nil {
			return err
		}
		odds, err := common.Marshal(preview.Offers)
		if err != nil {
			return err
		}
		reward, err := common.Marshal(winner.grant)
		if err != nil {
			return err
		}
		row = LotteryDraw{UserID: userID, Username: user.Username, Day: preview.Day, PoolID: preview.poolID,
			PoolName: preview.PoolName, Activity: preview.Activity, Version: preview.version, Revision: preview.revision,
			PrizeID: winner.ID, PrizeName: winner.Name, Reserved: winner.reserve, Offers: string(odds),
			Reward: string(reward), Kind: winner.Kind, Status: lotteryPending, Balance: winner.Quota, PlanTitle: winner.PlanTitle,
			CreatedAt: now.Unix()}
		if winner.Kind == lotteryNone {
			row.Status, row.SentAt = lotterySent, now.Unix()
		}
		return tx.Create(&row).Error
	})
	if err != nil {
		return LotteryRecord{}, err
	}
	if row.Status == lotteryPending {
		return RetryLotteryReward(row.ID, userID)
	}
	return lotteryRecord(row)
}

// userID zero is reserved for the administrator endpoint. The user endpoint always
// supplies the ID from the authenticated account, never from the request body.
func RetryLotteryReward(id, userID int) (LotteryRecord, error) {
	var row LotteryDraw
	var paid int
	var groupChanged bool
	err := DB.Transaction(func(tx *gorm.DB) error {
		drawQuery := func() *gorm.DB {
			query := tx.Model(&LotteryDraw{}).Where("id = ?", id)
			if userID != 0 {
				query = query.Where("user_id = ?", userID)
			}
			return query
		}
		// Lock the individual draw before reading its status. Updating the same
		// value also acquires the SQLite write lock before any reads.
		if err := drawQuery().UpdateColumn("status", gorm.Expr("status")).Error; err != nil {
			return err
		}
		if err := drawQuery().First(&row).Error; err != nil {
			return err
		}
		if row.Status == lotterySent {
			return nil
		}
		var grant lotteryGrant
		if err := common.UnmarshalJsonStr(row.Reward, &grant); err != nil {
			return err
		}
		switch grant.Kind {
		case lotteryBalance:
			if err := creditTopUpQuota(tx, row.UserID, grant.Quota, nil); err != nil {
				return err
			}
			paid = grant.Quota
		case lotterySubscription, lotteryRenewal:
			sub, changed, err := deliverLotterySubscription(tx, row.UserID, grant)
			if err != nil {
				return err
			}
			row.EndsAt, groupChanged = sub.EndTime, changed
		default:
			return errLotteryOriginalReward
		}
		row.Status, row.SentAt = lotterySent, common.GetTimestamp()
		return tx.Model(&LotteryDraw{}).Where("id = ?", id).Updates(map[string]any{
			"status": row.Status, "sent_at": row.SentAt, "ends_at": row.EndsAt,
		}).Error
	})
	if err != nil {
		if row.ID == 0 {
			return LotteryRecord{}, err
		}
		common.SysError(common.LogText("failed to send lottery reward %d: %v", id, err))
		// Reload what actually committed. Never report the tentative grant above.
		if err := DB.First(&row, id).Error; err != nil {
			return LotteryRecord{}, err
		}
		return lotteryRecord(row)
	}
	if paid > 0 {
		syncCreditUserQuotaCache(row.UserID, paid, "holiday lottery")
	}
	if groupChanged {
		refreshSubscriptionUserGroupCache(row.UserID, "holiday lottery")
	}
	return lotteryRecord(row)
}

func deliverLotterySubscription(tx *gorm.DB, userID int, grant lotteryGrant) (*UserSubscription, bool, error) {
	if grant.Plan == nil || !operation_setting.IsPaymentComplianceConfirmed() {
		return nil, false, errLotteryOriginalReward
	}
	var user User
	if err := lockForUpdate(tx).Select("id", "status").First(&user, userID).Error; err != nil {
		return nil, false, err
	}
	if user.Status != common.UserStatusEnabled {
		return nil, false, errLotteryOriginalReward
	}
	var live SubscriptionPlan
	if err := tx.First(&live, grant.Plan.Id).Error; err != nil {
		return nil, false, err
	}
	now := getDBTimestamp(tx)
	var held []UserSubscription
	if err := lockForUpdate(tx).Where("user_id = ? AND status = ? AND end_time > ?", userID, "active", now).
		Order("end_time desc, id desc").Find(&held).Error; err != nil {
		return nil, false, err
	}
	plan := *grant.Plan
	if grant.Kind == lotterySubscription {
		if lotteryChangesGroup(plan.UpgradeGroup, plan.DowngradeGroup) && lotteryHasGroupSubscription(held, 0) {
			return nil, false, errLotteryOriginalReward
		}
		plan.LimitOnePerCycle = plan.LimitOnePerCycle || live.LimitOnePerCycle
		sub, err := CreateUserSubscriptionFromPlanTx(tx, userID, &plan, SubscriptionSourceLottery)
		return sub, sub != nil && sub.PrevUserGroup != "", err
	}
	if NormalizeResetPeriod(live.QuotaResetPeriod) != NormalizeResetPeriod(plan.QuotaResetPeriod) ||
		(live.QuotaResetPeriod == SubscriptionResetCustom && live.QuotaResetCustomSeconds != plan.QuotaResetCustomSeconds) {
		return nil, false, errLotteryOriginalReward
	}
	for i := range held {
		sub := &held[i]
		if sub.Id != grant.SubscriptionID || sub.PlanId != plan.Id {
			continue
		}
		if lotteryChangesGroup(sub.UpgradeGroup, sub.DowngradeGroup) && lotteryHasGroupSubscription(held, sub.Id) {
			return nil, false, errLotteryOriginalReward
		}
		end, quota, err := lotteryRenewalValues(sub, &plan)
		if err != nil {
			return nil, false, err
		}
		sub.EndTime, sub.AmountTotal = end, quota
		if sub.NextResetTime == 0 {
			base := sub.LastResetTime
			if base == 0 {
				base = sub.StartTime
			}
			sub.NextResetTime = calcNextResetTime(time.Unix(base, 0), &plan, end)
		}
		return sub, false, tx.Save(sub).Error
	}
	return nil, false, errLotteryOriginalReward
}

type LotteryHistoryFilter struct {
	Day      string
	User     string
	Activity string
	Prize    string
}

type LotteryStats struct {
	Participants  int64  `json:"participants"`
	Balance       string `json:"balance"`
	Subscriptions int64  `json:"subscriptions"`
}

func ListLotteryHistory(userID int, filter LotteryHistoryFilter, start, limit int) ([]LotteryRecord, int64, LotteryStats, error) {
	query := func() *gorm.DB {
		q := DB.Model(&LotteryDraw{})
		if userID != 0 {
			return q.Where("user_id = ?", userID)
		}
		if filter.Day != "" {
			q = q.Where("day = ?", filter.Day)
		}
		if filter.User != "" {
			if id, err := strconv.Atoi(filter.User); err == nil {
				q = q.Where("user_id = ?", id)
			} else {
				q = q.Where("username = ?", filter.User)
			}
		}
		if filter.Activity == "manual" {
			q = q.Where("activity LIKE ?", "manual-%")
		} else if filter.Activity != "" {
			q = q.Where("activity = ?", filter.Activity)
		}
		if filter.Prize != "" {
			q = q.Where("prize_id = ? OR prize_name = ?", filter.Prize, filter.Prize)
		}
		return q
	}
	var count int64
	if err := query().Count(&count).Error; err != nil {
		return nil, 0, LotteryStats{}, err
	}
	var rows []LotteryDraw
	if err := query().Order("id desc").Offset(start).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, LotteryStats{}, err
	}
	records := make([]LotteryRecord, 0, len(rows))
	for _, row := range rows {
		record, err := lotteryRecord(row)
		if err != nil {
			return nil, 0, LotteryStats{}, fmt.Errorf("read lottery draw %d: %w", row.ID, err)
		}
		records = append(records, record)
	}
	var stats LotteryStats
	if userID == 0 {
		if err := query().Distinct("user_id").Count(&stats.Participants).Error; err != nil {
			return nil, 0, stats, err
		}
		if err := query().Where("status = ? AND kind IN ?", lotterySent, []string{lotterySubscription, lotteryRenewal}).Count(&stats.Subscriptions).Error; err != nil {
			return nil, 0, stats, err
		}
		amounts, err := query().Where("status = ? AND kind = ?", lotterySent, lotteryBalance).Select("balance").Rows()
		if err != nil {
			return nil, 0, stats, err
		}
		defer amounts.Close()
		var total, value big.Int
		for amounts.Next() {
			var balance int64
			if err := amounts.Scan(&balance); err != nil {
				return nil, 0, stats, err
			}
			total.Add(&total, value.SetInt64(balance))
		}
		if err := amounts.Err(); err != nil {
			return nil, 0, stats, err
		}
		stats.Balance = total.String()
	}
	return records, count, stats, nil
}
