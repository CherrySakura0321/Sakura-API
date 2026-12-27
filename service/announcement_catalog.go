package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const (
	announcementCatalogVersion    = 1
	announcementCatalogInterval   = time.Minute
	announcementConfirmation      = 2 * time.Minute
	announcementEmptyConfirmation = 5 * time.Minute
	announcementMaxObservationAge = 15 * time.Minute
)

type catalogModelRoutes map[string][]model.AnnouncementPriceCard

type catalogObservation struct {
	Routes catalogModelRoutes `json:"routes"`
	Since  int64              `json:"since"`
}

type catalogCohort struct {
	Stable  map[string]catalogModelRoutes `json:"stable"`
	Pending map[string]catalogObservation `json:"pending,omitempty"`
}

type announcementCatalog struct {
	Version int                      `json:"version"`
	Cohorts map[string]catalogCohort `json:"cohorts"`
}

type catalogAudience struct {
	viewer, route, kind string
}

func announcementGuard(viewer, route string) string {
	encoded, _ := common.Marshal([2]string{viewer, route})
	return fmt.Sprintf("%x", sha256.Sum256(encoded))
}

func AnnouncementInboxAccess(user model.User) []string {
	var guards []string
	for group := range GetUserUsableGroups(user.Group) {
		if group != "" && group != "auto" && ratio_setting.ContainsGroupRatio(group) {
			guards = append(guards, announcementGuard(user.Group, group))
		}
	}
	return guards
}

func observedCatalog(source model.AnnouncementPricingSource, viewer string, stable map[string]catalogModelRoutes) (map[string]catalogModelRoutes, error) {
	usable := GetUserUsableGroups(viewer)
	ratios := make(map[string]decimal.Decimal)
	for group := range usable {
		if group == "" || group == "auto" || !ratio_setting.ContainsGroupRatio(group) {
			continue
		}
		ratio := GetUserGroupRatio(viewer, group)
		if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio < 0 {
			return nil, errors.New("invalid effective group ratio")
		}
		ratios[group] = decimal.NewFromFloat(ratio)
	}
	observed := make(map[string]catalogModelRoutes)
	for name, routes := range source.Routes {
		for route, cards := range routes {
			ratio, allowed := ratios[route]
			if !allowed {
				continue
			}
			if observed[name] == nil {
				observed[name] = make(catalogModelRoutes)
			}
			effective := make([]model.AnnouncementPriceCard, 0, len(cards))
			for _, card := range cards {
				if card.Expression != "" {
					if ratio.IsZero() {
						card.Expression = ""
						card.Rates = map[string]model.AnnouncementRate{"Base price": {Amount: "0", Unit: "USD/request"}}
						card.UsageUnits = nil
					} else {
						card.Multiplier = ratio.String()
					}
				} else if len(card.Rates) > 0 {
					rates := make(map[string]model.AnnouncementRate, len(card.Rates))
					for label, rate := range card.Rates {
						amount, err := decimal.NewFromString(rate.Amount)
						if err != nil {
							return nil, err
						}
						rate.Amount = amount.Mul(ratio).String()
						rates[label] = rate
					}
					card.Rates = rates
				}
				effective = append(effective, card)
			}
			observed[name][route] = effective
		}
	}
	for name, routes := range source.Paused {
		for route, variants := range routes {
			if _, allowed := ratios[route]; !allowed {
				continue
			}
			previous := stable[name][route]
			if len(previous) == 0 {
				continue
			}
			if observed[name] == nil {
				observed[name] = make(catalogModelRoutes)
			}
			active := observed[name][route]
			for _, card := range previous {
				if variants[card.Variant] && !slices.ContainsFunc(active, func(offer model.AnnouncementPriceCard) bool { return offer.Variant == card.Variant }) {
					active = append(active, card)
				}
			}
			slices.SortFunc(active, func(a, b model.AnnouncementPriceCard) int { return strings.Compare(a.Variant, b.Variant) })
			if len(active) != 0 {
				observed[name][route] = active
			} else if len(observed[name]) == 0 {
				delete(observed, name)
			}
		}
	}
	return observed, nil
}

func advanceAnnouncementCatalog(state *announcementCatalog, source model.AnnouncementPricingSource, groups []string, now time.Time) (map[catalogAudience][]model.AnnouncementModelChange, bool, error) {
	events := make(map[catalogAudience][]model.AnnouncementModelChange)
	dirty := false
	if state.Version != announcementCatalogVersion || state.Cohorts == nil {
		*state = announcementCatalog{Version: announcementCatalogVersion, Cohorts: make(map[string]catalogCohort)}
		dirty = true
	}
	for _, group := range groups {
		cohort, initialized := state.Cohorts[group]
		current, err := observedCatalog(source, group, cohort.Stable)
		if err != nil {
			return nil, false, err
		}
		if !initialized {
			// An instance may start before its usable catalog has loaded.
			if len(source.Routes) > 0 {
				state.Cohorts[group] = catalogCohort{Stable: current}
				dirty = true
			}
			continue
		}
		if cohort.Pending == nil {
			cohort.Pending = make(map[string]catalogObservation)
		}
		names := make(map[string]struct{}, len(current)+len(cohort.Stable)+len(cohort.Pending))
		for name := range current {
			names[name] = struct{}{}
		}
		for name := range cohort.Stable {
			names[name] = struct{}{}
		}
		for name := range cohort.Pending {
			names[name] = struct{}{}
		}
		for name := range names {
			before, after := cohort.Stable[name], current[name]
			pending, seen := cohort.Pending[name]
			if reflect.DeepEqual(before, after) {
				if seen {
					delete(cohort.Pending, name)
					dirty = true
				}
				continue
			}
			age := now.Sub(time.Unix(pending.Since, 0))
			if !seen || age < 0 || age > announcementMaxObservationAge || !reflect.DeepEqual(pending.Routes, after) {
				cohort.Pending[name] = catalogObservation{Routes: after, Since: now.Unix()}
				dirty = true
				continue
			}
			delay := announcementConfirmation
			if len(source.Routes) == 0 {
				delay = announcementEmptyConfirmation
			}
			if age < delay {
				continue
			}
			addCatalogEvents(events, group, name, before, after)
			if len(after) == 0 {
				delete(cohort.Stable, name)
			} else {
				cohort.Stable[name] = after
			}
			delete(cohort.Pending, name)
			dirty = true
		}
		state.Cohorts[group] = cohort
	}
	for group := range state.Cohorts {
		if !slices.Contains(groups, group) {
			delete(state.Cohorts, group)
			dirty = true
		}
	}
	return events, dirty, nil
}

func addCatalogEvents(events map[catalogAudience][]model.AnnouncementModelChange, viewer, name string, before, after catalogModelRoutes) {
	if len(before) == 0 {
		key := catalogAudience{viewer, slices.Sorted(maps.Keys(after))[0], model.AnnouncementListed}
		events[key] = append(events[key], model.AnnouncementModelChange{Model: name})
		return
	}
	if len(after) == 0 {
		// A permission removal is not a catalog announcement and must not
		// reveal the name or price of a model from the revoked group.
		for _, route := range slices.Sorted(maps.Keys(before)) {
			if IsUserSelectableGroup(viewer, route) {
				key := catalogAudience{viewer, route, model.AnnouncementDelisted}
				events[key] = append(events[key], model.AnnouncementModelChange{Model: name})
				break
			}
		}
		return
	}
	for route, oldPrice := range before {
		newPrice, remains := after[route]
		if remains && !reflect.DeepEqual(oldPrice, newPrice) {
			key := catalogAudience{viewer, route, model.AnnouncementPrice}
			events[key] = append(events[key], model.AnnouncementModelChange{Model: name, Before: oldPrice, After: newPrice})
		}
	}
}

func scanAnnouncementCatalog(ctx context.Context, now time.Time) (int, error) {
	db := model.AnnouncementDB(ctx)
	var persisted model.AnnouncementCatalogState
	err := db.Find(&persisted, 1).Error
	if err != nil {
		return 0, err
	}
	var state announcementCatalog
	if persisted.ID != 0 {
		if err := common.UnmarshalJsonStr(string(persisted.Document), &state); err != nil {
			return 0, err
		}
	}
	source, err := model.ReadAnnouncementPricing(ctx)
	if err != nil {
		return 0, err
	}
	var viewers []string
	if err := db.Model(&model.User{}).Where("status = ?", common.UserStatusEnabled).
		Distinct("group").Pluck("group", &viewers).Error; err != nil {
		return 0, err
	}
	// Include explicitly configured group spellings as well as groups assigned
	// to active accounts. Some databases fold case for SELECT DISTINCT.
	viewers = append(viewers, slices.Collect(maps.Keys(ratio_setting.GetGroupRatioCopy()))...)
	slices.Sort(viewers)
	viewers = slices.Compact(viewers)
	events, dirty, err := advanceAnnouncementCatalog(&state, source, viewers, now)
	if err != nil || !dirty {
		return 0, err
	}
	document, err := common.Marshal(state)
	if err != nil {
		return 0, err
	}
	revision := persisted.Revision + 1
	publications := make([]model.Announcement, 0, len(events))
	for audience, changes := range events {
		slices.SortFunc(changes, func(a, b model.AnnouncementModelChange) int { return strings.Compare(a.Model, b.Model) })
		changesJSON, err := common.Marshal(changes)
		if err != nil {
			return 0, err
		}
		guard := announcementGuard(audience.viewer, audience.route)
		publications = append(publications, model.Announcement{
			RequestKey: fmt.Sprintf("auto:%d:%s:%s", revision, guard, audience.kind),
			Kind:       audience.kind, Audience: model.AnnouncementGroup, ViewerGroup: audience.viewer,
			RouteGroup: audience.route, Guard: guard, External: true,
			Changes: model.LongText(changesJSON), CreatedAt: now.Unix(),
		})
	}
	slices.SortFunc(publications, func(a, b model.Announcement) int { return strings.Compare(a.RequestKey, b.RequestKey) })
	err = db.Transaction(func(tx *gorm.DB) error {
		if persisted.ID == 0 {
			if err := tx.Create(&model.AnnouncementCatalogState{ID: 1, Revision: revision, Document: model.LongText(document)}).Error; err != nil {
				return err
			}
		} else {
			result := tx.Model(&model.AnnouncementCatalogState{}).
				Where("id = ? AND revision = ?", persisted.ID, persisted.Revision).
				Updates(map[string]any{"revision": revision, "document": model.LongText(document)})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errors.New("announcement catalog changed during scan")
			}
		}
		if len(publications) == 0 {
			return nil
		}
		var maxUserID int
		if err := tx.Model(&model.User{}).Select("COALESCE(MAX(id), 0)").Scan(&maxUserID).Error; err != nil {
			return err
		}
		for i := range publications {
			publications[i].MaxUserID = maxUserID
		}
		return tx.CreateInBatches(&publications, 25).Error
	})
	if err != nil {
		return 0, err
	}
	return len(publications), nil
}
