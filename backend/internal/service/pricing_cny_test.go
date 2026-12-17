//go:build unit

package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestMergeCNYPricingDataOverridesCatalog(t *testing.T) {
	dir := t.TempDir()
	fallback := filepath.Join(dir, "fallback.json")
	cnyFile := filepath.Join(dir, "cny.json")
	require.NoError(t, os.WriteFile(fallback, []byte(`{
		"glm-5.3": {"input_cost_per_token": 1.4e-6, "output_cost_per_token": 4.4e-6, "litellm_provider": "zai"}
	}`), 0o644))
	require.NoError(t, os.WriteFile(cnyFile, []byte(`{
		"glm-5.3": {"currency": "CNY", "input_cost_per_token": 8e-6, "output_cost_per_token": 2.8e-5, "litellm_provider": "zai"}
	}`), 0o644))

	svc := &PricingService{cfg: &config.Config{Pricing: config.PricingConfig{
		FallbackFile: fallback,
		CNYFile:      cnyFile,
	}}}
	base, err := svc.parsePricingData([]byte(`{
		"glm-5.3": {"input_cost_per_token": 1.4e-6, "output_cost_per_token": 4.4e-6, "litellm_provider": "zai"}
	}`))
	require.NoError(t, err)
	merged := svc.mergeCNYPricingData(svc.mergeFallbackPricingData(base))

	pricing := merged["glm-5.3"]
	require.NotNil(t, pricing)
	require.Equal(t, CurrencyCNY, pricing.Currency)
	require.InDelta(t, 8e-6, pricing.InputCostPerToken, 1e-12)
	require.InDelta(t, 2.8e-5, pricing.OutputCostPerToken, 1e-12)
}
