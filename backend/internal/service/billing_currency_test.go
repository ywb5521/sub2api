//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestModelBillingCurrency(t *testing.T) {
	cases := map[string]string{
		"glm-5.3":         CurrencyCNY,
		"Kimi-K3":         CurrencyCNY,
		"deepseek-v4-pro": CurrencyCNY,
		"qwen3.8-max":     CurrencyCNY,
		"MiniMax-M3":      CurrencyCNY,
		"mimo-v2.6-pro":   CurrencyCNY,
		"hy3":             CurrencyCNY,
		"doubao-seed-2":   CurrencyCNY,
		"gpt-5.4":         CurrencyUSD,
		"claude-opus-5":   CurrencyUSD,
		"gemini-3.1-pro":  CurrencyUSD,
		"grok-5":          CurrencyUSD,
		"unknown-model":   CurrencyUSD,
	}
	for model, want := range cases {
		require.Equal(t, want, ModelBillingCurrency(model), model)
	}
}

func TestCalculateCost_DomesticModelChargedInCNY(t *testing.T) {
	s := newTestBillingServiceWithPrices(map[string]*ModelPricing{
		"kimi-k3": {InputPricePerToken: 3e-6, OutputPricePerToken: 15e-6},
	})
	cost, err := s.CalculateCost("kimi-k3", UsageTokens{InputTokens: 1_000_000}, 1)
	require.NoError(t, err)
	// 上游成本保持美元；用户实付按人民币原价（目录美元 × 汇率）。
	require.InDelta(t, 3.0, cost.TotalCost, 1e-9)
	require.InDelta(t, 3.0*DefaultCNYPerUSD, cost.ActualCost, 1e-9)
	require.Equal(t, CurrencyCNY, cost.Currency)
}

func TestCalculateCost_NativeCNYPricingNotScaled(t *testing.T) {
	s := newTestBillingServiceWithPrices(map[string]*ModelPricing{
		"glm-5.3": {Currency: CurrencyCNY, InputPricePerToken: 8e-6, OutputPricePerToken: 28e-6},
	})
	cost, err := s.CalculateCost("glm-5.3", UsageTokens{InputTokens: 1_000_000}, 1)
	require.NoError(t, err)
	// 本地人民币价表已经是人民币，不再乘汇率。
	require.InDelta(t, 8.0, cost.TotalCost, 1e-9)
	require.InDelta(t, 8.0, cost.ActualCost, 1e-9)
	require.Equal(t, CurrencyCNY, cost.Currency)
}

func TestCalculateCost_OverseasModelStaysUSD(t *testing.T) {
	s := newTestBillingServiceWithPrices(map[string]*ModelPricing{
		"gpt-5.4": {InputPricePerToken: 2.5e-6, OutputPricePerToken: 15e-6},
	})
	cost, err := s.CalculateCost("gpt-5.4", UsageTokens{InputTokens: 1_000_000}, 1)
	require.NoError(t, err)
	require.InDelta(t, 2.5, cost.TotalCost, 1e-9)
	require.InDelta(t, 2.5, cost.ActualCost, 1e-9)
	require.Equal(t, CurrencyUSD, cost.Currency)
}
