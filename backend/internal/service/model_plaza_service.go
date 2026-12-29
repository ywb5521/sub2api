package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// PlazaOfficialPricing 模型广场展示用的官方参考价（USD per token），与计费同源：
// LiteLLM → 内置兜底价卡 → 模型策略。字段为 nil 表示该项缺失（0 视为未配置）。
type PlazaOfficialPricing struct {
	// Currency 官方价币种：USD（目录美元价）或 CNY（本地人民币价）。
	Currency           string
	InputPrice         *float64
	OutputPrice        *float64
	CacheWritePrice    *float64 // 5m 缓存写入（= LiteLLM cache_creation）
	CacheWrite1hPrice  *float64 // 1h 缓存写入，仅计费会区分 5m/1h 时给出
	CacheWrite12hPrice *float64 // OpenAI 12h cache-write price
	CacheReadPrice     *float64
	// Intervals 官方长上下文阶梯（多档时给出），不受分组开关影响。
	Intervals []PricingInterval
}

// PlazaModel 模型广场中单个模型条目：按实收口径合成的展示定价 + 官方参考价。
type PlazaModel struct {
	Name     string
	Platform string
	// Vendor 模型厂商品牌（由模型名前缀推导），用于广场的厂商筛选与标识。
	Vendor string
	// Currency 价格币种：国产模型为 CNY，海外模型为 USD。
	Currency        string
	Pricing         *ChannelModelPricing
	OfficialPricing *PlazaOfficialPricing
	// fromAccountModel 标记由分组账号补充的模型，可能来自默认目录。
	fromAccountModel bool
	// LongContextBasis 多档时的计价基准（整单 / 仅超出部分），单档为空。
	LongContextBasis ContextPricingBasis
	// TimePricing 计费会生效的分时倍率时段；无分时为 nil。
	TimePricing *TimePricingSchedule
}

// PlazaGroup 模型广场中以分组为顶层的条目。
//
// Models 汇总关联渠道、分组价卡和账号提供的模型。组合分组按具体平台区分同名模型。
type PlazaGroup struct {
	ID                 int64
	Name               string
	Description        string
	I18n               GroupI18n
	Platform           string
	SubscriptionType   string
	RateMultiplier     float64
	PeakRateEnabled    bool
	PeakStart          string
	PeakEnd            string
	PeakRateMultiplier float64
	IsExclusive        bool
	// 图片按次实付倍率：ImageRateIndependent 为 true 时，图片计费模型的实付
	// = 档位价 × ImageRateMultiplier，不乘分组/用户专属倍率（与计费口径一致）。
	ImageRateIndependent bool
	ImageRateMultiplier  float64
	// 视频独立倍率与图片独立倍率分别配置，开启时覆盖分组/用户专属倍率。
	VideoRateIndependent bool
	VideoRateMultiplier  float64
	// LongContextPricingEnabled 分组是否按上下文长度应用阶梯价；关闭时模型展示的是最低档。
	LongContextPricingEnabled bool
	Models                    []PlazaModel
}

// PlazaAccountRepository 是模型广场枚举分组账号模型所需的最小账号仓储接口。
type PlazaAccountRepository interface {
	ListByGroup(ctx context.Context, groupID int64) ([]Account, error)
}

// ModelPlazaService 聚合模型广场数据。
type ModelPlazaService struct {
	channelRepo    ChannelRepository
	groupRepo      GroupRepository
	accountRepo    PlazaAccountRepository
	pricingService *PricingService
	billingService *BillingService
	resolver       *ModelPricingResolver
}

// NewModelPlazaService 创建模型广场服务。
func NewModelPlazaService(
	channelRepo ChannelRepository,
	groupRepo GroupRepository,
	accountRepo PlazaAccountRepository,
	pricingService *PricingService,
	billingService *BillingService,
	resolver *ModelPricingResolver,
) *ModelPlazaService {
	return &ModelPlazaService{
		channelRepo:    channelRepo,
		groupRepo:      groupRepo,
		accountRepo:    accountRepo,
		pricingService: pricingService,
		billingService: billingService,
		resolver:       resolver,
	}
}

// ListGroups 返回模型广场数据：每个活跃分组附带其可用模型与定价。
//
// 活跃渠道的模型列表由分组价卡和账号模型补齐：
//   - 渠道按 lower(name) 排序后遍历，保证同名模型去重结果确定；
//   - 同分组同名模型「先见者胜」，仅当已存条目无定价而新条目有定价时升级替换；
//   - token 模型的单价与阶梯按实收口径合成（见 ResolveContextPricingSchedule），
//     图片计费模型的档位价按实收口径合成（见 plazaImageDisplayPricing）；
//   - 每个模型附带官方参考价（查不到为 nil）；
//   - 只返回 Models 非空的分组；分组按 RateMultiplier 升序（同倍率按名称），
//     组内模型按名称排序。
//
// 可见性过滤（专属分组）不在此层做，由 handler 按登录态裁剪。
func (s *ModelPlazaService) ListGroups(ctx context.Context) ([]PlazaGroup, error) {
	channels, err := s.channelRepo.ListAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("list channels: %w", err)
	}
	groups, err := s.groupRepo.ListActive(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active groups: %w", err)
	}

	sort.SliceStable(channels, func(i, j int) bool {
		return strings.ToLower(channels[i].Name) < strings.ToLower(channels[j].Name)
	})

	byGroup := make(map[int64]*PlazaGroup, len(groups))
	groupEnt := make(map[int64]*Group, len(groups))
	order := make([]int64, 0, len(groups))
	for i := range groups {
		g := &groups[i]
		byGroup[g.ID] = &PlazaGroup{
			ID:                        g.ID,
			Name:                      g.Name,
			Description:               g.Description,
			I18n:                      g.I18n,
			Platform:                  g.Platform,
			SubscriptionType:          g.SubscriptionType,
			RateMultiplier:            g.RateMultiplier,
			PeakRateEnabled:           g.PeakRateEnabled,
			PeakStart:                 g.PeakStart,
			PeakEnd:                   g.PeakEnd,
			PeakRateMultiplier:        g.PeakRateMultiplier,
			IsExclusive:               g.IsExclusive,
			ImageRateIndependent:      g.ImageRateIndependent,
			ImageRateMultiplier:       g.ImageRateMultiplier,
			VideoRateIndependent:      g.VideoRateIndependent,
			VideoRateMultiplier:       g.VideoRateMultiplier,
			LongContextPricingEnabled: g.LongContextPricingEnabled,
		}
		groupEnt[g.ID] = g
		order = append(order, g.ID)
	}

	type modelKey struct {
		platform string
		name     string
	}
	// modelIdx[groupID][platform+modelName] = index into byGroup[groupID].Models
	modelIdx := make(map[int64]map[modelKey]int, len(groups))
	for i := range channels {
		ch := &channels[i]
		if ch.Status != StatusActive {
			continue
		}
		ch.normalizeBillingModelSource()
		supported := ch.SupportedModels()
		fillGlobalPricingFallback(s.pricingService, supported)

		for _, gid := range ch.GroupIDs {
			pg, ok := byGroup[gid]
			if !ok {
				continue
			}
			idx := modelIdx[gid]
			if idx == nil {
				idx = make(map[modelKey]int, len(supported))
				modelIdx[gid] = idx
			}
			for j := range supported {
				m := supported[j]
				if !isPlatformPricingMatch(pg.Platform, m.Platform) || !groupEnt[gid].ModelAllowlist.Allows(m.Name) {
					continue
				}
				key := modelKey{platform: m.Platform, name: strings.ToLower(m.Name)}
				if at, seen := idx[key]; seen {
					// 先见者胜；仅当已存条目无定价而新条目有定价时升级。
					if pg.Models[at].Pricing == nil && m.Pricing != nil {
						pg.Models[at].Pricing = m.Pricing
					}
					continue
				}
				idx[key] = len(pg.Models)
				pg.Models = append(pg.Models, PlazaModel{
					Name:     m.Name,
					Platform: m.Platform,
					Pricing:  m.Pricing,
				})
			}
		}
	}

	officialMemo := make(map[string]*PlazaOfficialPricing)
	out := make([]PlazaGroup, 0, len(order))
	for _, gid := range order {
		pg := byGroup[gid]
		g := groupEnt[gid]
		idx := modelIdx[gid]
		if idx == nil {
			idx = make(map[modelKey]int)
		}
		addModel := func(platform, name string, account *Account) {
			name = strings.TrimSpace(name)
			if name == "" || strings.ContainsAny(name, "*?") || !isPlatformPricingMatch(g.Platform, platform) {
				return
			}
			key := modelKey{platform: platform, name: strings.ToLower(name)}
			if _, seen := idx[key]; seen || !g.ModelAllowlist.Allows(name) {
				return
			}
			if account != nil && account.IsOpenAI() && !account.IsModelSupported(name) {
				return
			}
			m := PlazaModel{Name: name, Platform: platform, fromAccountModel: account != nil}
			if s.resolver != nil && s.resolver.channelService != nil {
				modelCtx := WithResolvedTargetPlatform(ctx, platform)
				if s.resolver.channelService.IsModelRestricted(modelCtx, gid, name) {
					return
				}
				// 渠道通配价可命中账号补充的具体模型，优先于目录价。
				m.Pricing = s.resolver.lookupChannelPricingNormalized(modelCtx, gid, name)
			}
			idx[key] = len(pg.Models)
			pg.Models = append(pg.Models, m)
		}
		for _, card := range g.ModelPricing {
			platform := card.Platform
			if platform == "" {
				platform = g.Platform
			}
			for _, name := range card.Models {
				addModel(platform, name, nil)
			}
		}
		if s.accountRepo != nil {
			accounts, err := s.accountRepo.ListByGroup(ctx, gid)
			if err != nil {
				return nil, fmt.Errorf("list group accounts: %w", err)
			}
			for i := range accounts {
				acct := &accounts[i]
				for _, name := range plazaAccountModelNames(g, acct) {
					addModel(acct.Platform, name, acct)
				}
			}
		}
		if len(pg.Models) == 0 {
			continue
		}
		sort.SliceStable(pg.Models, func(i, j int) bool {
			if pg.Models[i].Name != pg.Models[j].Name {
				return pg.Models[i].Name < pg.Models[j].Name
			}
			return pg.Models[i].Platform < pg.Models[j].Platform
		})
		for j := range pg.Models {
			m := &pg.Models[j]
			m.OfficialPricing = s.lookupOfficialPricing(ctx, m.Name, officialMemo)
			// 账号声明但渠道/分组没有配置卖价的模型：实付基准取官方原价，
			// 前端再乘分组倍率得到实际售价。分组价卡是管理员的显式定价，仍然优先。
			useOfficial := m.fromAccountModel && m.Pricing == nil && matchGroupModelPricing(g, m.Name) == nil
			if useOfficial {
				m.Pricing = plazaPricingFromOfficial(m.OfficialPricing)
			}
			// OpenAI 默认目录也按分组长上下文开关计算实付阶梯。
			if !useOfficial || m.Platform == PlatformOpenAI {
				s.fillDisplayPricing(ctx, m, g)
			}
			m.Vendor = plazaModelVendor(m.Name)
			m.Currency = ModelBillingCurrency(m.Name)
			// 官方价本身已是人民币（本地 CNY 价表）时直接展示，不再按汇率放大。
			nativeCNY := m.OfficialPricing != nil && m.OfficialPricing.Currency == CurrencyCNY
			if nativeCNY {
				m.Currency = CurrencyCNY
			}
			// 美元目录价：国产模型在用户侧按人民币原价计费/展示，
			// 与 BillingService 的扣费折算保持同一汇率。
			if m.Currency == CurrencyCNY && !nativeCNY {
				rate := s.cnyRate()
				// 只有目录价（账号模型无渠道/分组价卡）才折算人民币；
				// 运营者显式价卡按录入币种展示，官方参考价始终按人民币披露。
				if useOfficial {
					m.Pricing = scaleChannelPricingForPlaza(m.Pricing, rate)
				}
				m.OfficialPricing = scaleOfficialPricingForPlaza(m.OfficialPricing, rate)
			}
		}
		out = append(out, *pg)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].RateMultiplier != out[j].RateMultiplier {
			return out[i].RateMultiplier < out[j].RateMultiplier
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// plazaAccountModelNames 收集账号的候选请求名。OpenAI 空映射、无限制透传和通配映射
// 从网关默认目录补充具体模型，合并时再检查账号是否能服务该请求名。
func plazaAccountModelNames(g *Group, account *Account) []string {
	mapping := account.GetModelMapping()
	if account.IsOpenAIPassthroughEnabled() && !account.IsOpenAIPassthroughModelFilterEnabled() {
		mapping = nil
	}
	names := make([]string, 0, len(mapping))
	useDefaults := len(mapping) == 0
	for name := range mapping {
		if strings.ContainsAny(name, "*?") {
			useDefaults = true
			continue
		}
		names = append(names, name)
	}
	if account.IsOpenAI() && useDefaults {
		candidates := defaultModelsListCandidateIDs(PlatformOpenAI)
		if g.ModelAllowlistEnabled() {
			candidates = append(candidates, g.ModelAllowlist.Models...)
		}
		for _, name := range candidates {
			if !g.AllowImageGeneration && IsGPTImageGenerationModel(name) {
				continue
			}
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// fillDisplayPricing 把模型的展示定价换成实收口径：
// token 模型取计费阶梯表（单价与档位均由真实计费函数得出），
// 图片/按次模型（或阶梯表不可用时）沿用渠道定价与分组图片档位价。
func (s *ModelPlazaService) fillDisplayPricing(ctx context.Context, m *PlazaModel, g *Group) {
	if groupPricing := matchGroupModelPricing(g, m.Name); groupPricing != nil {
		m.Pricing = groupPricing
		// 分组模型级固定价就是实收价，不能再被分组图片兜底档位覆盖。
		// 否则模型广场会显示 image_price_1k/2k/4k，而实际按 model_pricing 扣费。
		if groupPricing.BillingMode == BillingModeImage || groupPricing.BillingMode == BillingModePerRequest {
			return
		}
	}
	if s.billingService != nil && s.resolver != nil {
		sched, err := s.billingService.ResolveContextPricingSchedule(ctx, s.resolver, ContextPricingScheduleInput{
			Model:    m.Name,
			Group:    g,
			Platform: m.Platform,
		})
		if err == nil && sched != nil && len(sched.Tiers) > 0 {
			m.Pricing = plazaPricingFromSchedule(m.Pricing, sched)
			if len(sched.Tiers) > 1 {
				m.LongContextBasis = sched.Basis
			}
			m.TimePricing = sched.TimePricing
			return
		}
	}
	m.Pricing = plazaImageDisplayPricing(m.Pricing, g)
}

// cnyRate 返回人民币折算率；测试等无 BillingService 的场景使用目录默认口径。
func (s *ModelPlazaService) cnyRate() float64 {
	if s.billingService != nil {
		return s.billingService.BillingCNYRate()
	}
	return DefaultCNYPerUSD
}

func scalePlazaPricePtr(p *float64, rate float64) *float64 {
	if p == nil || rate == 1 {
		return p
	}
	v := *p * rate
	return &v
}

func scalePlazaIntervals(in []PricingInterval, rate float64) []PricingInterval {
	if len(in) == 0 || rate == 1 {
		return in
	}
	out := make([]PricingInterval, len(in))
	copy(out, in)
	for i := range out {
		out[i].InputPrice = scalePlazaPricePtr(out[i].InputPrice, rate)
		out[i].OutputPrice = scalePlazaPricePtr(out[i].OutputPrice, rate)
		out[i].CacheWritePrice = scalePlazaPricePtr(out[i].CacheWritePrice, rate)
		out[i].CacheWrite1hPrice = scalePlazaPricePtr(out[i].CacheWrite1hPrice, rate)
		out[i].CacheWrite12hPrice = scalePlazaPricePtr(out[i].CacheWrite12hPrice, rate)
		out[i].CacheReadPrice = scalePlazaPricePtr(out[i].CacheReadPrice, rate)
		out[i].PerRequestPrice = scalePlazaPricePtr(out[i].PerRequestPrice, rate)
	}
	return out
}

// scaleChannelPricingForPlaza 克隆后按汇率放大，避免污染共享的渠道/分组价卡。
func scaleChannelPricingForPlaza(p *ChannelModelPricing, rate float64) *ChannelModelPricing {
	if p == nil || rate == 1 {
		return p
	}
	out := *p
	out.InputPrice = scalePlazaPricePtr(p.InputPrice, rate)
	out.OutputPrice = scalePlazaPricePtr(p.OutputPrice, rate)
	out.CacheWritePrice = scalePlazaPricePtr(p.CacheWritePrice, rate)
	out.CacheWrite1hPrice = scalePlazaPricePtr(p.CacheWrite1hPrice, rate)
	out.CacheWrite12hPrice = scalePlazaPricePtr(p.CacheWrite12hPrice, rate)
	out.CacheReadPrice = scalePlazaPricePtr(p.CacheReadPrice, rate)
	out.ImageInputPrice = scalePlazaPricePtr(p.ImageInputPrice, rate)
	out.ImageOutputPrice = scalePlazaPricePtr(p.ImageOutputPrice, rate)
	out.PerRequestPrice = scalePlazaPricePtr(p.PerRequestPrice, rate)
	out.Intervals = scalePlazaIntervals(p.Intervals, rate)
	return &out
}

// scaleOfficialPricingForPlaza 克隆后按汇率放大，避免污染共享的官方价 memo。
func scaleOfficialPricingForPlaza(o *PlazaOfficialPricing, rate float64) *PlazaOfficialPricing {
	if o == nil || rate == 1 {
		return o
	}
	out := *o
	out.InputPrice = scalePlazaPricePtr(o.InputPrice, rate)
	out.OutputPrice = scalePlazaPricePtr(o.OutputPrice, rate)
	out.CacheWritePrice = scalePlazaPricePtr(o.CacheWritePrice, rate)
	out.CacheWrite1hPrice = scalePlazaPricePtr(o.CacheWrite1hPrice, rate)
	out.CacheWrite12hPrice = scalePlazaPricePtr(o.CacheWrite12hPrice, rate)
	out.CacheReadPrice = scalePlazaPricePtr(o.CacheReadPrice, rate)
	out.Intervals = scalePlazaIntervals(o.Intervals, rate)
	return &out
}

// plazaPricingFromOfficial 用官方参考价生成展示基准价：前端实付列 = 该价 × 分组倍率。
func plazaPricingFromOfficial(o *PlazaOfficialPricing) *ChannelModelPricing {
	if o == nil {
		return nil
	}
	out := &ChannelModelPricing{
		BillingMode:        BillingModeToken,
		InputPrice:         o.InputPrice,
		OutputPrice:        o.OutputPrice,
		CacheWritePrice:    o.CacheWritePrice,
		CacheWrite1hPrice:  o.CacheWrite1hPrice,
		CacheWrite12hPrice: o.CacheWrite12hPrice,
		CacheReadPrice:     o.CacheReadPrice,
	}
	if len(o.Intervals) > 1 {
		out.Intervals = o.Intervals
	}
	return out
}

// plazaPricingFromSchedule 把阶梯表压成展示用的 ChannelModelPricing：
// 平价取首档单价，多档时 Intervals 逐档给出绝对单价；图片/按次字段沿用原始定价。
func plazaPricingFromSchedule(raw *ChannelModelPricing, sched *ContextPricingSchedule) *ChannelModelPricing {
	out := &ChannelModelPricing{BillingMode: BillingModeToken}
	if raw != nil {
		out.ImageInputPrice = raw.ImageInputPrice
		out.ImageOutputPrice = raw.ImageOutputPrice
		out.PerRequestPrice = raw.PerRequestPrice
		out.ReasoningEffortMultipliers = reasoningEffortMultipliersFromPricing(raw)
	}
	first := sched.Tiers[0]
	out.InputPrice = first.Input
	out.OutputPrice = first.Output
	out.CacheWritePrice = first.CacheWrite
	out.CacheWrite1hPrice = first.CacheWrite1h
	out.CacheWrite12hPrice = first.CacheWrite12h
	out.CacheReadPrice = first.CacheRead
	if len(sched.Tiers) > 1 {
		out.Intervals = plazaIntervalsFromTiers(sched.Tiers)
	}
	return out
}

func plazaIntervalsFromTiers(tiers []ContextPricingTier) []PricingInterval {
	intervals := make([]PricingInterval, 0, len(tiers))
	for i, t := range tiers {
		intervals = append(intervals, PricingInterval{
			MinTokens:          t.MinTokens,
			MaxTokens:          t.MaxTokens,
			TierLabel:          t.Label,
			InputPrice:         t.Input,
			OutputPrice:        t.Output,
			CacheWritePrice:    t.CacheWrite,
			CacheWrite1hPrice:  t.CacheWrite1h,
			CacheWrite12hPrice: t.CacheWrite12h,
			CacheReadPrice:     t.CacheRead,
			SortOrder:          i,
		})
	}
	return intervals
}

// plazaImageDisplayPricing 为图片计费模型合成展示定价，使档位价与实收口径一致：
//   - 1K/2K/4K 单价 = 分组图片价 > 渠道同档位价 > 渠道默认按次价；
//   - 8K 仅在分组图片价或渠道 8K 档位价显式配置时展示（不回落到渠道默认按次价）；
//   - 无价的档不展示；分组未配任何图片价或定价非图片模式时原样返回。
//
// 返回克隆，不修改入参（渠道定价指针指向缓存共享数据）。
func plazaImageDisplayPricing(p *ChannelModelPricing, g *Group) *ChannelModelPricing {
	if p == nil || g == nil || p.BillingMode != BillingModeImage {
		return p
	}
	if g.ImagePrice1K == nil && g.ImagePrice2K == nil && g.ImagePrice4K == nil && g.ImagePrice8K == nil {
		return p
	}
	channelExplicitTierPrice := func(label string) *float64 {
		for i := range p.Intervals {
			if p.Intervals[i].TierLabel == label && p.Intervals[i].PerRequestPrice != nil {
				return p.Intervals[i].PerRequestPrice
			}
		}
		return nil
	}
	channelTierPrice := func(label string) *float64 {
		if explicit := channelExplicitTierPrice(label); explicit != nil {
			return explicit
		}
		return p.PerRequestPrice
	}
	tiers := []struct {
		label            string
		groupPrice       *float64
		fallbackToPerReq bool
	}{
		{"1K", g.ImagePrice1K, true},
		{"2K", g.ImagePrice2K, true},
		{"4K", g.ImagePrice4K, true},
		{"8K", g.ImagePrice8K, false},
	}
	clone := *p
	clone.Intervals = make([]PricingInterval, 0, len(tiers))
	for i, t := range tiers {
		price := t.groupPrice
		if price == nil {
			if t.fallbackToPerReq {
				price = channelTierPrice(t.label)
			} else {
				price = channelExplicitTierPrice(t.label)
			}
		}
		if price == nil {
			continue
		}
		v := *price
		clone.Intervals = append(clone.Intervals, PricingInterval{
			TierLabel:       t.label,
			PerRequestPrice: &v,
			SortOrder:       i,
		})
	}
	return &clone
}

// lookupOfficialPricing 查询模型的官方参考价（与计费同源：LiteLLM → 内置兜底 → 模型策略），
// 带 memo 避免同名模型重复解析。官方阶梯按无分组、无渠道的口径查阶梯表。
// billingService 为 nil（测试场景）或查不到时返回 nil。
func (s *ModelPlazaService) lookupOfficialPricing(ctx context.Context, modelName string, memo map[string]*PlazaOfficialPricing) *PlazaOfficialPricing {
	if s.billingService == nil {
		return nil
	}
	if cached, ok := memo[modelName]; ok {
		return cached
	}
	var result *PlazaOfficialPricing
	if mp, err := s.billingService.GetModelPricing(modelName); err == nil && mp != nil {
		result = &PlazaOfficialPricing{
			Currency:        mp.Currency,
			InputPrice:      nonZeroPtr(mp.InputPricePerToken),
			OutputPrice:     nonZeroPtr(mp.OutputPricePerToken),
			CacheWritePrice: nonZeroPtr(mp.CacheCreationPricePerToken),
			CacheReadPrice:  nonZeroPtr(mp.CacheReadPricePerToken),
		}
		// 计费只在支持 5m/1h 分档时使用 1h 价，其余情况 1h 价对用户无意义。
		if mp.SupportsCacheBreakdown {
			result.CacheWrite1hPrice = nonZeroPtr(mp.CacheCreation1hPrice)
		}
		result.CacheWrite12hPrice = mp.CacheCreation12hPricePerToken
		if s.resolver != nil {
			sched, schedErr := s.billingService.ResolveContextPricingSchedule(ctx, s.resolver, ContextPricingScheduleInput{Model: modelName})
			if schedErr == nil && sched != nil && len(sched.Tiers) > 1 {
				result.Intervals = plazaIntervalsFromTiers(sched.Tiers)
			}
		}
		if result.InputPrice == nil && result.OutputPrice == nil && result.CacheWritePrice == nil &&
			result.CacheWrite1hPrice == nil && result.CacheWrite12hPrice == nil && result.CacheReadPrice == nil && len(result.Intervals) == 0 {
			result = nil
		}
	}
	memo[modelName] = result
	return result
}

// plazaVendorPrefixes 按模型名前缀推导厂商品牌。顺序敏感：更具体的前缀放前面。
var plazaVendorPrefixes = []struct {
	prefix string
	vendor string
}{
	{"claude", "Anthropic"},
	{"chatgpt", "OpenAI"},
	{"gpt", "OpenAI"},
	{"o1", "OpenAI"},
	{"o3", "OpenAI"},
	{"o4", "OpenAI"},
	{"gemini", "Google"},
	{"grok", "xAI"},
	{"glm", "Zhipu"},
	{"kimi", "Moonshot"},
	{"deepseek", "DeepSeek"},
	{"qwen", "Qwen"},
	{"minimax", "MiniMax"},
	{"mimo", "Xiaomi"},
	{"hunyuan", "Tencent"},
	{"hy", "Tencent"},
	{"ernie", "Baidu"},
	{"doubao", "ByteDance"},
	{"seed-", "ByteDance"},
	{"mistral", "Mistral"},
	{"mixtral", "Mistral"},
	{"codestral", "Mistral"},
	{"llama", "Meta"},
	{"command", "Cohere"},
}

// plazaModelVendor 推导模型厂商；无法识别时归入 Other，便于广场按厂商筛选。
func plazaModelVendor(modelName string) string {
	name := strings.ToLower(strings.TrimSpace(modelName))
	if name == "" {
		return ""
	}
	for _, p := range plazaVendorPrefixes {
		if strings.HasPrefix(name, p.prefix) {
			return p.vendor
		}
	}
	return "Other"
}
