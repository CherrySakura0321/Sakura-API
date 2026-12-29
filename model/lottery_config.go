package model

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/6tail/lunar-go/calendar"
	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	LotteryWeightTotal  = 1_000_000 // 100%, in units of 0.0001 percentage points.
	lotteryBalance      = "balance"
	lotterySubscription = "subscription"
	lotteryNone         = "none"
	lotteryRenew        = "renew"
	lotteryRedistribute = "redistribute"
)

var (
	lotteryZone             = time.FixedZone("Beijing", 8*60*60)
	lotteryIDPattern        = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
	errLotteryConfigChanged = common.NewMessage("The draw settings changed. Reload them before saving")
	errLotteryPool          = common.NewMessage("Choose a saved prize pool")
)

type LotteryState struct {
	ID             int    `gorm:"primaryKey;autoIncrement:false" json:"-"`
	Revision       int64  `json:"revision"`
	Enabled        bool   `json:"enabled"`
	ActiveVersion  int64  `json:"active_version"`
	PendingVersion int64  `json:"pending_version"`
	PendingDay     string `gorm:"size:10" json:"pending_day"`
	ManualPool     string `gorm:"size:64" json:"manual_pool"`
	ManualUntil    int64  `json:"manual_until"`
	ManualActivity int64  `json:"manual_activity"`
	PausedDay      string `gorm:"size:10" json:"paused_day"`
}

type LotteryVersion struct {
	ID        int64  `gorm:"primaryKey;autoIncrement:false" json:"id"`
	ActorID   int    `json:"actor_id"`
	Action    string `gorm:"size:32" json:"action"`
	State     string `gorm:"type:text" json:"state"`
	Config    string `gorm:"type:text" json:"config"`
	CreatedAt int64  `json:"created_at"`
}

type LotteryConfig struct {
	Festivals     []string              `json:"festivals"`
	DefaultPool   string                `json:"default_pool"`
	FestivalPools []LotteryFestivalPool `json:"festival_pools"`
	Pools         []LotteryPool         `json:"pools"`
}

type LotteryFestivalPool struct {
	Festival string `json:"festival"`
	PoolID   string `json:"pool_id"`
}

type LotteryPool struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Fallback string         `json:"fallback"`
	Prizes   []LotteryPrize `json:"prizes"`
}

type LotteryPrize struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	Weight       int64  `json:"weight"`
	DailyLimit   int    `json:"daily_limit"`
	Quota        int    `json:"quota"`
	PlanID       int    `json:"plan_id"`
	Conflict     string `json:"conflict"`
	Compensation int    `json:"compensation"`
}

type LotteryPoolName struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type LotteryAdminSettings struct {
	LotteryState
	Today string            `json:"today"`
	Pools []LotteryPoolName `json:"pools"`
	Draft *LotteryConfig    `json:"draft,omitempty"`
}

type LotteryControl struct {
	Revision int64  `json:"revision"`
	Action   string `json:"action"`
	PoolID   string `json:"pool_id"`
	Until    int64  `json:"until"`
}

var defaultLotteryFestivals = []string{
	"new-year", "spring-festival", "lantern-festival", "qingming", "labour-day",
	"dragon-boat", "mid-autumn", "national-day", "womens-day", "childrens-day", "christmas",
}

func LotteryDay(now time.Time) string {
	return now.In(lotteryZone).Format(time.DateOnly)
}

func lotteryNextDay(now time.Time) time.Time {
	local := now.In(lotteryZone)
	return time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, lotteryZone)
}

func lotteryFestivals(now time.Time) map[string]bool {
	day := now.In(lotteryZone)
	lunar := calendar.NewSolarFromYmd(day.Year(), int(day.Month()), day.Day()).GetLunar()
	return map[string]bool{
		"new-year":         day.Month() == time.January && day.Day() == 1,
		"spring-festival":  lunar.GetMonth() == 1 && lunar.GetDay() == 1,
		"lantern-festival": lunar.GetMonth() == 1 && lunar.GetDay() == 15,
		"qingming":         lunar.GetJieQi() == "清明",
		"labour-day":       day.Month() == time.May && day.Day() == 1,
		"dragon-boat":      lunar.GetMonth() == 5 && lunar.GetDay() == 5,
		"mid-autumn":       lunar.GetMonth() == 8 && lunar.GetDay() == 15,
		"national-day":     day.Month() == time.October && day.Day() == 1,
		"womens-day":       day.Month() == time.March && day.Day() == 8,
		"childrens-day":    day.Month() == time.June && day.Day() == 1,
		"christmas":        day.Month() == time.December && day.Day() == 25,
	}
}

func (cfg *LotteryConfig) pool(id string) *LotteryPool {
	for i := range cfg.Pools {
		if cfg.Pools[i].ID == id {
			return &cfg.Pools[i]
		}
	}
	return nil
}

func (pool *LotteryPool) prize(id string) *LotteryPrize {
	for i := range pool.Prizes {
		if pool.Prizes[i].ID == id {
			return &pool.Prizes[i]
		}
	}
	return nil
}

func validateLotteryConfig(tx *gorm.DB, cfg *LotteryConfig) error {
	selected := make(map[string]bool, len(cfg.Festivals))
	for _, festival := range cfg.Festivals {
		if !slices.Contains(defaultLotteryFestivals, festival) || selected[festival] {
			return common.NewMessage("Choose each holiday only once")
		}
		selected[festival] = true
	}
	pools := make(map[string]bool, len(cfg.Pools))
	for i := range cfg.Pools {
		pool := &cfg.Pools[i]
		pool.Name = strings.TrimSpace(pool.Name)
		if !lotteryIDPattern.MatchString(pool.ID) || pools[pool.ID] || pool.Name == "" || utf8.RuneCountInString(pool.Name) > 100 {
			return common.NewMessage("Enter a name for each prize pool")
		}
		pools[pool.ID] = true
		if err := validateLotteryPool(tx, pool); err != nil {
			return err
		}
	}
	if !pools[cfg.DefaultPool] {
		return errLotteryPool
	}
	assigned := make(map[string]bool, len(cfg.FestivalPools))
	for _, entry := range cfg.FestivalPools {
		if !selected[entry.Festival] || !pools[entry.PoolID] || assigned[entry.Festival] {
			return common.NewMessage("Choose one prize pool for each selected holiday")
		}
		assigned[entry.Festival] = true
	}
	return nil
}

func validateLotteryPool(tx *gorm.DB, pool *LotteryPool) error {
	var sum, realWeight int64
	limited := false
	seen := make(map[string]bool, len(pool.Prizes))
	for i := range pool.Prizes {
		prize := &pool.Prizes[i]
		prize.Name = strings.TrimSpace(prize.Name)
		if !lotteryIDPattern.MatchString(prize.ID) || seen[prize.ID] || prize.Name == "" || utf8.RuneCountInString(prize.Name) > 100 {
			return common.NewMessage("Enter a name for each prize")
		}
		seen[prize.ID] = true
		if prize.Weight < 0 || prize.Weight > LotteryWeightTotal || prize.DailyLimit < 0 {
			return common.NewMessage("Check the prize probability and daily limit")
		}
		limited = limited || prize.DailyLimit > 0
		sum += prize.Weight
		if sum > LotteryWeightTotal {
			return common.NewMessage("Prize probabilities must add up to 100%")
		}
		if err := validateLotteryPrize(tx, prize); err != nil {
			return err
		}
		if prize.Kind != lotteryNone {
			realWeight += prize.Weight
		}
	}
	if sum != LotteryWeightTotal {
		return common.NewMessage("Prize probabilities must add up to 100%")
	}
	if realWeight == 0 {
		return common.NewMessage("Give at least one prize a chance of winning")
	}
	if limited || pool.Fallback != "" {
		fallback := pool.prize(pool.Fallback)
		if fallback == nil || fallback.DailyLimit != 0 || fallback.Kind == lotterySubscription {
			return common.NewMessage("Choose unlimited balance or no prize for sold-out items")
		}
	}
	return nil
}

func validateLotteryPrize(tx *gorm.DB, prize *LotteryPrize) error {
	switch prize.Kind {
	case lotteryBalance:
		if prize.Quota <= 0 || common.ValidateWalletQuota(prize.Quota) != nil {
			return common.NewMessage("Enter a valid balance amount")
		}
		prize.PlanID, prize.Conflict, prize.Compensation = 0, "", 0
	case lotterySubscription:
		if prize.PlanID <= 0 {
			return common.NewMessage("Choose an existing subscription plan")
		}
		var plan SubscriptionPlan
		if err := tx.First(&plan, prize.PlanID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return common.NewMessage("Choose an existing subscription plan")
		} else if err != nil {
			return err
		}
		prize.Quota = 0
		if prize.Conflict == "" {
			prize.Conflict = lotteryRenew
		}
		switch prize.Conflict {
		case lotteryBalance, lotteryRenew:
			if prize.Compensation <= 0 || common.ValidateWalletQuota(prize.Compensation) != nil {
				return common.NewMessage("Enter the balance to give if the subscription cannot be issued")
			}
		case lotteryNone, lotteryRedistribute:
			prize.Compensation = 0
		default:
			return common.NewMessage("Choose what happens if a subscription cannot be issued")
		}
	case lotteryNone:
		prize.Quota, prize.PlanID, prize.Conflict, prize.Compensation = 0, 0, "", 0
	default:
		return common.NewMessage("Choose a prize type")
	}
	return nil
}

func loadLotteryState(tx *gorm.DB) (LotteryState, error) {
	state := LotteryState{ID: 1}
	err := tx.Where("id = ?", 1).Limit(1).Find(&state).Error
	return state, err
}

func lockLotteryState(tx *gorm.DB) (LotteryState, error) {
	// Write first so SQLite also serializes transactions before any stock or state read.
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&LotteryState{ID: 1}).Error; err != nil {
		return LotteryState{}, err
	}
	if err := tx.Model(&LotteryState{}).Where("id = ?", 1).UpdateColumn("revision", gorm.Expr("revision")).Error; err != nil {
		return LotteryState{}, err
	}
	return loadLotteryState(tx)
}

func (state *LotteryState) effectiveVersion(day string) int64 {
	if state.PendingVersion != 0 && state.PendingDay <= day {
		return state.PendingVersion
	}
	return state.ActiveVersion
}

func readLotteryConfig(tx *gorm.DB, version int64) (LotteryConfig, error) {
	if version == 0 {
		return LotteryConfig{Festivals: append([]string(nil), defaultLotteryFestivals...)}, nil
	}
	var row LotteryVersion
	if err := tx.First(&row, version).Error; err != nil {
		return LotteryConfig{}, err
	}
	var cfg LotteryConfig
	err := common.UnmarshalJsonStr(row.Config, &cfg)
	return cfg, err
}

func GetLotteryAdminSettings(root bool, now time.Time) (LotteryAdminSettings, error) {
	state, err := loadLotteryState(DB)
	if err != nil {
		return LotteryAdminSettings{}, err
	}
	day := LotteryDay(now)
	active := state.effectiveVersion(day)
	cfg, err := readLotteryConfig(DB, active)
	if err != nil {
		return LotteryAdminSettings{}, err
	}
	out := LotteryAdminSettings{LotteryState: state, Today: day, Pools: make([]LotteryPoolName, 0, len(cfg.Pools))}
	out.ActiveVersion = active
	if out.PendingVersion == active {
		out.PendingVersion, out.PendingDay = 0, ""
	}
	if out.ManualUntil <= now.Unix() || cfg.pool(out.ManualPool) == nil {
		out.ManualPool, out.ManualUntil, out.ManualActivity = "", 0, 0
	}
	for _, p := range cfg.Pools {
		out.Pools = append(out.Pools, LotteryPoolName{ID: p.ID, Name: p.Name})
	}
	if root {
		if out.PendingVersion > 0 {
			cfg, err = readLotteryConfig(DB, out.PendingVersion)
		}
		out.Draft = &cfg
	}
	return out, err
}

func updateLotteryState(actor int, revision int64, action string, clock func() time.Time, apply func(*gorm.DB, *LotteryState, time.Time) (string, error)) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		state, err := lockLotteryState(tx)
		if err != nil {
			return err
		}
		if revision != state.Revision {
			return errLotteryConfigChanged
		}
		now := clock()
		if active := state.effectiveVersion(LotteryDay(now)); active == state.PendingVersion && active != 0 {
			state.ActiveVersion = active
			state.PendingVersion, state.PendingDay = 0, ""
		}
		state.Revision++
		cfg, err := apply(tx, &state, now)
		if err != nil {
			return err
		}
		encoded, err := common.Marshal(state)
		if err != nil {
			return err
		}
		record := LotteryVersion{ID: state.Revision, ActorID: actor, Action: action, State: string(encoded), Config: cfg, CreatedAt: now.Unix()}
		if err := tx.Create(&record).Error; err != nil {
			return err
		}
		return tx.Save(&state).Error
	})
}

func SaveLotteryConfig(actor int, revision int64, cfg LotteryConfig, clock func() time.Time) error {
	return updateLotteryState(actor, revision, "settings", clock, func(tx *gorm.DB, state *LotteryState, now time.Time) (string, error) {
		if err := validateLotteryConfig(tx, &cfg); err != nil {
			return "", err
		}
		if state.ActiveVersion == 0 {
			state.ActiveVersion = state.Revision
		} else {
			state.PendingVersion = state.Revision
			state.PendingDay = LotteryDay(lotteryNextDay(now))
		}
		encoded, err := common.Marshal(cfg)
		return string(encoded), err
	})
}

func SetLotteryEnabled(actor int, revision int64, enabled bool, clock func() time.Time) error {
	action := "disable"
	if enabled {
		action = "enable"
	}
	return updateLotteryState(actor, revision, action, clock, func(_ *gorm.DB, state *LotteryState, _ time.Time) (string, error) {
		if enabled && state.ActiveVersion == 0 {
			return "", common.NewMessage("Save a prize pool before turning on the draw")
		}
		state.Enabled = enabled
		if !enabled {
			state.ManualPool, state.ManualUntil, state.ManualActivity = "", 0, 0
		}
		return "", nil
	})
}

func ControlLottery(actor int, req LotteryControl, clock func() time.Time) error {
	if req.Action != "open" && req.Action != "pause" {
		return common.NewMessage("Choose whether to open or pause the draw")
	}
	return updateLotteryState(actor, req.Revision, req.Action, clock, func(tx *gorm.DB, state *LotteryState, now time.Time) (string, error) {
		if req.Action == "pause" {
			state.ManualPool, state.ManualUntil, state.ManualActivity = "", 0, 0
			state.PausedDay = LotteryDay(now)
			return "", nil
		}
		if !state.Enabled {
			return "", common.NewMessage("Ask a super admin to turn on the draw first")
		}
		cfg, err := readLotteryConfig(tx, state.ActiveVersion)
		if err != nil {
			return "", err
		}
		if cfg.pool(req.PoolID) == nil {
			return "", errLotteryPool
		}
		if state.ManualUntil <= now.Unix() {
			state.ManualActivity = state.Revision
			state.ManualUntil = lotteryNextDay(now).Unix()
		}
		if req.Until != 0 {
			if req.Until <= now.Unix() {
				return "", common.NewMessage("Choose an end time in the future")
			}
			state.ManualUntil = req.Until
		}
		state.ManualPool = req.PoolID
		return "", nil
	})
}

func ListLotteryVersions(start, limit int) ([]LotteryVersion, int64, error) {
	var count int64
	var rows []LotteryVersion
	if err := DB.Model(&LotteryVersion{}).Count(&count).Error; err != nil {
		return nil, 0, err
	}
	err := DB.Order("id desc").Offset(start).Limit(limit).Find(&rows).Error
	return rows, count, err
}
