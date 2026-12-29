package handler

import (
	"context"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// WebChatModels resolves the local catalogue without requesting model inference.
func (h *GatewayHandler) WebChatModels(ctx context.Context, group *service.Group) ([]string, error) {
	if h == nil || h.gatewayService == nil || group == nil {
		return nil, fmt.Errorf("web chat catalogue unavailable")
	}
	groupID := group.ID
	platform := group.Platform
	filter := h.gatewayService.ChannelModelFilter(ctx, &groupID)

	if platform == service.PlatformComposite {
		models := h.compositeAvailableModels(ctx, &groupID, "", true)
		if len(models) == 0 {
			models = defaultModelIDsForPlatform(platform)
		}
		if group.ModelAllowlistEnabled() {
			models = group.ModelAllowlist.FilterForListing(models)
		}
		return filter.FilterIDs(models), nil
	}

	availableModels := h.gatewayService.GetAvailableModels(ctx, &groupID, platform)
	if platform == service.PlatformAnthropic {
		source := availableModels
		if group.ModelAllowlistEnabled() {
			source = modelListingSource(platform, availableModels, defaultModelIDsForPlatform(platform))
		} else if len(source) == 0 {
			source = defaultModelIDsForPlatform(platform)
		}
		expanded := h.gatewayService.ExpandAnthropicLongContextModels(ctx, group, source)
		if len(availableModels) > 0 || len(expanded) > len(source) || group.ModelAllowlistEnabled() {
			availableModels = expanded
		}
	}
	if group.ModelAllowlistEnabled() {
		source := modelListingSource(platform, availableModels, defaultModelIDsForPlatform(platform))
		return filter.FilterIDs(group.ModelAllowlist.FilterForListing(source)), nil
	}
	if len(availableModels) > 0 || (platform == service.PlatformOpenAI && availableModels != nil) || platform == service.PlatformDomestic {
		return filter.FilterIDs(availableModels), nil
	}

	switch platform {
	case service.PlatformOpenAI, service.PlatformGemini, service.PlatformGrok, service.PlatformTypeSafe, service.PlatformOpenCodeGo, service.PlatformOllamaCloud, service.PlatformAnthropic:
		return filter.FilterIDs(defaultModelIDsForPlatform(platform)), nil
	}
	return []string{}, nil
}
