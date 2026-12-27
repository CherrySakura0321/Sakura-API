package model

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/expr-lang/expr/parser"
	"github.com/shopspring/decimal"
)

type AnnouncementRate struct {
	Unit   string `json:"unit"`
	Amount string `json:"amount"`
}

type AnnouncementPriceCard struct {
	Variant    string                      `json:"variant,omitempty"`
	Rates      map[string]AnnouncementRate `json:"rates,omitempty"`
	Expression string                      `json:"expression,omitempty"`
	Multiplier string                      `json:"multiplier,omitempty"`
	Task       bool                        `json:"task,omitempty"`
	UsageUnits map[string]string           `json:"usage_units,omitempty"`
}

type AnnouncementModelChange struct {
	Model  string                  `json:"model"`
	Before []AnnouncementPriceCard `json:"before,omitempty"`
	After  []AnnouncementPriceCard `json:"after,omitempty"`
}

// AnnouncementRoutes is keyed by model, then by actual routing group. Price
// cards on an enabled route come only from variants that route can execute.
type AnnouncementRoutes map[string]map[string][]AnnouncementPriceCard

type AnnouncementPricingSource struct {
	Routes AnnouncementRoutes
	// Auto-disabled channels can come back without an administrative change.
	// Preserve an observed offer in their group while they are unhealthy.
	Paused map[string]map[string]map[string]bool
}

func ReadAnnouncementPricing(ctx context.Context) (AnnouncementPricingSource, error) {
	db := AnnouncementDB(ctx)
	connections, err := getModelConnections(db)
	if err != nil {
		return AnnouncementPricingSource{}, err
	}
	var paused []ModelConnection
	if err := db.Table("abilities").Select("abilities.*, channels.type AS channel_type").
		Joins("JOIN channels ON abilities.channel_id = channels.id").
		Where("channels.status = ?", common.ChannelStatusAutoDisabled).Scan(&paused).Error; err != nil {
		return AnnouncementPricingSource{}, err
	}
	var metadata []Model
	if err := db.Select("id", "model_name", "name_rule", "status").Find(&metadata).Error; err != nil {
		return AnnouncementPricingSource{}, err
	}
	values, _, duplicates, err := readModelPricingMaps(db)
	if err != nil {
		return AnnouncementPricingSource{}, err
	}
	if len(duplicates) > 0 {
		return AnnouncementPricingSource{}, fmt.Errorf("ambiguous model pricing settings")
	}
	// effectiveModelPricing needs the ordinary fields only. Task prices are
	// resolved with the same scoped resolver that the executing plugin uses.
	delete(values, billing_setting.PluginBillingExprOption)

	enabledCount := len(connections)
	connections = append(connections, paused...)
	names := make(map[string]struct{})
	channelIDs := make(map[int]struct{})
	for _, connection := range connections {
		names[connection.Model] = struct{}{}
		if connection.ChannelType == constant.ChannelTypeTaskPlugin || connection.ChannelType == constant.ChannelTypeNewAPI {
			channelIDs[connection.ChannelId] = struct{}{}
		}
	}
	resolved := resolveModelMetadata(metadata, slices.Collect(maps.Keys(names)))
	settings := make(map[int]dto.ChannelSettings, len(channelIDs))
	for ids := range slices.Chunk(slices.Collect(maps.Keys(channelIDs)), 200) {
		var channels []Channel
		if err := db.Select("id", "setting").Where("id IN ?", ids).Find(&channels).Error; err != nil {
			return AnnouncementPricingSource{}, err
		}
		for _, channel := range channels {
			var config dto.ChannelSettings
			if channel.Setting != nil && *channel.Setting != "" {
				if err := common.UnmarshalJsonStr(*channel.Setting, &config); err != nil {
					return AnnouncementPricingSource{}, fmt.Errorf("invalid channel settings")
				}
			}
			settings[channel.Id] = config
		}
	}

	source := AnnouncementPricingSource{Routes: make(AnnouncementRoutes), Paused: make(map[string]map[string]map[string]bool)}

	generation := jsplugin.DefaultRegistry.Generation()
	ordinary := make(map[string]AnnouncementPriceCard)
	taskCards := make(map[[3]string]AnnouncementPriceCard)
	for index, connection := range connections {
		name := connection.Model
		if meta := resolved[name]; meta != nil && meta.Status != 1 {
			continue
		}
		providers := generation.PluginsByModel(name)
		if len(providers) == 0 {
			if alias, ok := ResolveTaskModelAlias(generation, name); ok {
				if provider, enabled := generation.Get(alias.PluginKey); enabled {
					providers = []*jsplugin.LoadedPlugin{provider}
				}
			}
		}
		bound := settings[connection.ChannelId]
		suspended := index >= enabledCount
		if suspended {
			// Alias discovery only considers enabled channels. Retain a
			// previously observed task offer for an explicit standby binding.
			for _, key := range bound.TaskPluginBindings() {
				source.suspendOffer(name, connection.Group, key)
			}
		}
		legacyTaskRoute, relays := false, false
		for _, provider := range providers {
			if connection.ChannelType == constant.ChannelTypeTaskPlugin || connection.ChannelType == constant.ChannelTypeNewAPI {
				if !bound.BindsTaskPlugin(provider.Meta.Key) {
					continue
				}
			} else {
				if !slices.Contains(provider.Meta.ChannelTypes, connection.ChannelType) {
					continue
				}
				legacyTaskRoute = true
			}
			served, declared, ok := ResolveTaskPluginModel(generation, name, provider.Meta.Models)
			if !ok {
				continue
			}
			relays = relays || provider.Meta.RelaysModel(declared)
			if suspended {
				source.suspendOffer(name, connection.Group, provider.Meta.Key)
				continue
			}
			key := [3]string{provider.Meta.Key, served, declared}
			card, exists := taskCards[key]
			if !exists {
				card = announcementTaskPrice(provider, served, declared)
				taskCards[key] = card
			}
			source.addOffer(name, connection.Group, card)
		}
		if relays || connection.ChannelType != constant.ChannelTypeTaskPlugin && !legacyTaskRoute {
			if suspended {
				source.suspendOffer(name, connection.Group, "")
				continue
			}
			card, exists := ordinary[name]
			if !exists {
				effective := effectiveModelPricing(values, name)
				configured := modelPricingValues(values, name)
				card = announcementOrdinaryPrice(name, effective, configured)
				ordinary[name] = card
			}
			source.addOffer(name, connection.Group, card)
		}
	}
	for _, routes := range source.Routes {
		for _, cards := range routes {
			slices.SortFunc(cards, func(a, b AnnouncementPriceCard) int { return strings.Compare(a.Variant, b.Variant) })
		}
	}
	return source, nil
}

func (source AnnouncementPricingSource) suspendOffer(modelName, group, variant string) {
	if source.Paused[modelName] == nil {
		source.Paused[modelName] = make(map[string]map[string]bool)
	}
	if source.Paused[modelName][group] == nil {
		source.Paused[modelName][group] = make(map[string]bool)
	}
	source.Paused[modelName][group][variant] = true
}

func (source AnnouncementPricingSource) addOffer(modelName, group string, card AnnouncementPriceCard) {
	if source.Routes[modelName] == nil {
		source.Routes[modelName] = make(map[string][]AnnouncementPriceCard)
	}
	cards := source.Routes[modelName][group]
	if !slices.ContainsFunc(cards, func(existing AnnouncementPriceCard) bool { return existing.Variant == card.Variant }) {
		source.Routes[modelName][group] = append(cards, card)
	}
}

func announcementOrdinaryPrice(name string, effective, configured PricingValues) AnnouncementPriceCard {
	card := AnnouncementPriceCard{}
	if effective["billing_setting.billing_mode"] == billing_setting.BillingModeTieredExpr {
		expression, _ := effective["billing_setting.billing_expr"].(string)
		if !billingexpr.UsedVars(expression)["u"] {
			card.Expression = canonicalAnnouncementExpression(expression)
		}
		return card
	}
	if price, exists := effective["ModelPrice"].(float64); exists {
		unit := "USD/request"
		if common.IsImageGenerationModel(name) {
			unit = "USD/image"
		}
		card.Rates = map[string]AnnouncementRate{"Base price": {Unit: unit, Amount: decimal.NewFromFloat(price).String()}}
		return card
	}
	modelRatio, exists := effective["ModelRatio"].(float64)
	if !exists {
		return card
	}
	base, err := legacyInputPricePerMillion(modelRatio)
	if err != nil {
		return card
	}
	card.Rates = make(map[string]AnnouncementRate)
	add := func(label string, price decimal.Decimal) {
		card.Rates[label] = AnnouncementRate{Unit: "USD/1M tokens", Amount: price.String()}
	}
	add("Input", base)
	for label, key := range map[string]string{"Output": "CompletionRatio", "Cache read": "CacheRatio", "Image input": "ImageRatio"} {
		if ratio, exists := effective[key].(float64); exists {
			add(label, base.Mul(decimal.NewFromFloat(ratio)))
		}
	}
	if mode := ResolveCacheWriteMode(name, configured); mode != CacheWriteNone {
		ratio, _ := effective["CreateCacheRatio"].(float64)
		price := base.Mul(decimal.NewFromFloat(ratio))
		add("Cache write", price)
		switch mode {
		case CacheWriteClaudeTTL:
			add("1-hour cache write", price.Mul(decimal.NewFromFloat(types.ClaudeCacheCreation1hMultiplier)))
		case CacheWriteOpenAITTL:
			add("12-hour cache write", price.Mul(decimal.NewFromFloat(types.OpenAICacheCreation12hMultiplier)))
		}
	}
	details := ResolveLegacyBillingDetails(name, effective, configured)
	if details.AudioInputPrice != nil {
		add("Audio input", decimal.NewFromFloat(*details.AudioInputPrice))
	}
	if details.AudioOutputPrice != nil {
		add("Audio output", decimal.NewFromFloat(*details.AudioOutputPrice))
	}
	return card
}

func announcementTaskPrice(provider *jsplugin.LoadedPlugin, modelName, declared string) AnnouncementPriceCard {
	card := AnnouncementPriceCard{Variant: provider.Meta.Key, Task: true}
	expression, overridden, configured := billing_setting.ResolveTaskBillingExpr(provider.Meta.Key, modelName, declared)
	if configured {
		usage, _ := provider.Meta.UsageForModel(declared)
		if billing_setting.TaskExprCompatible(expression, usage) &&
			billing_setting.TaskPriceExpr(expression, overridden, provider.Meta.RelaysModel(declared)) {
			card.Expression = canonicalAnnouncementExpression(expression)
			for key := range billingexpr.UsedUsageKeys(expression) {
				if unit := usage[key].Unit; unit != "" {
					if card.UsageUnits == nil {
						card.UsageUnits = make(map[string]string)
					}
					card.UsageUnits[key] = unit
				}
			}
		}
		return card
	}
	price, ok := ratio_setting.GetModelPrice(modelName, false)
	if !ok {
		price, ok = ratio_setting.GetDefaultModelPriceMap()[modelName]
	}
	if ok && !math.IsNaN(price) && !math.IsInf(price, 0) {
		card.Rates = map[string]AnnouncementRate{"Base price": {Unit: "USD/request", Amount: decimal.NewFromFloat(price).String()}}
	}
	return card
}

func canonicalAnnouncementExpression(expression string) string {
	if strings.TrimSpace(expression) == "" {
		return ""
	}
	version, body := billingexpr.ParseExprVersion(expression)
	tree, err := parser.Parse(body)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("v%d: %s", version, tree.Node)
}
