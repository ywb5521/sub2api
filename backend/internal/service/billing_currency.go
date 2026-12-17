package service

import "strings"

// 计费币种：目录价格（LiteLLM / model-price-repo）以美元计价。
// 国产模型在商户侧按人民币原价 1:1 扣余额，因此按 CNY 汇率把美元目录价折算成人民币；
// 海外模型（GPT/Claude/Gemini/...）继续按美元计价。汇率可由 pricing.cny_rate 覆盖。
const (
	CurrencyUSD = "USD"
	CurrencyCNY = "CNY"

	// DefaultCNYPerUSD 目录内国产模型价格由人民币按 7.2 折算成美元，
	// 计费时按同一汇率还原为人民币。
	DefaultCNYPerUSD = 7.2
)

// domesticModelPrefixes 国产模型名前缀（小写）。命中即按人民币计费/展示。
var domesticModelPrefixes = []string{
	"glm", "chatglm",
	"kimi", "moonshot",
	"deepseek",
	"qwen", "qwq", "qvq",
	"minimax", "abab",
	"mimo",
	"hy", "hunyuan",
	"ernie",
	"doubao", "seed-",
	"step-",
	"baichuan",
	"yi-",
	"internlm",
	"spark",
}

// ModelBillingCurrency 返回模型计费币种。无法识别的模型按美元处理，保持原有行为。
func ModelBillingCurrency(model string) string {
	name := strings.ToLower(strings.TrimSpace(model))
	if name == "" {
		return CurrencyUSD
	}
	for _, prefix := range domesticModelPrefixes {
		if strings.HasPrefix(name, prefix) {
			return CurrencyCNY
		}
	}
	return CurrencyUSD
}

// domesticPlatforms 国产平台。分组平台可作为模型名前缀之外的币种判定信号
// （例如上游别名 "k3" 本身看不出厂商，但分组平台是 kimi）。
var domesticPlatforms = map[string]bool{
	PlatformDomestic: true,
	PlatformKimi:     true,
	PlatformZhipu:    true,
	PlatformDeepseek: true,
	PlatformMiniMax:  true,
}

// isDomesticPlatform 判断分组/账号平台是否按人民币计费。
func isDomesticPlatform(platform string) bool {
	return domesticPlatforms[strings.ToLower(strings.TrimSpace(platform))]
}

// BillingCNYRate 返回人民币/美元折算率；未配置时使用目录的 7.2 口径。
func (s *BillingService) BillingCNYRate() float64 {
	if s == nil || s.cfg == nil {
		return DefaultCNYPerUSD
	}
	if rate := s.cfg.Pricing.CNYRate; rate > 0 {
		return rate
	}
	return DefaultCNYPerUSD
}

// applyBillingCurrency 把目录美元价算出的用户实付折算为模型计费币种。
//
// 只折算 ActualCost（用户扣费）；TotalCost 与各分项保存上游成本，保持美元口径，
// 供账号统计/对账使用。scale=false 表示定价来自分组/渠道显式价卡，运营者已按
// 目标币种录入，不再按汇率放大。
func (s *BillingService) applyBillingCurrency(bd *CostBreakdown, model string, domestic, scale bool) *CostBreakdown {
	if bd == nil {
		return nil
	}
	bd.Currency = CurrencyUSD
	if domestic {
		bd.Currency = CurrencyCNY
	}
	if !scale || bd.Currency != CurrencyCNY {
		return bd
	}
	rate := s.BillingCNYRate()
	if rate == 1 {
		return bd
	}
	bd.ActualCost *= rate
	return bd
}
