package service

import (
	"context"
	"fmt"
	"strconv"
)

// WebChatInternalKeyPrefix marks API keys provisioned automatically by the
// embedded web chat. They are billed like normal keys but hidden from the
// user's key list.
const WebChatInternalKeyPrefix = "__web_chat_internal__:"

// GetOrCreateWebChatKey returns the user's managed web chat key for the chosen
// group, creating one on first use. Billing stays on the normal gateway path,
// including user balance, group rates, quotas and usage logs.
func (s *APIKeyService) GetOrCreateWebChatKey(ctx context.Context, userID, groupID int64) (*APIKey, error) {
	if s == nil || s.apiKeyRepo == nil || userID <= 0 || groupID <= 0 {
		return nil, fmt.Errorf("invalid web chat key scope")
	}
	lister, ok := s.apiKeyRepo.(apiKeyAllByUserIDLister)
	if !ok {
		return nil, fmt.Errorf("web chat key store unavailable")
	}
	keys, err := lister.ListAllByUserID(ctx, userID, APIKeyListFilters{
		Search:          WebChatInternalKeyPrefix,
		IncludeInternal: true,
	})
	if err != nil {
		return nil, fmt.Errorf("list web chat keys: %w", err)
	}
	for i := range keys {
		k := &keys[i]
		if k.GroupID != nil && *k.GroupID == groupID && k.IsActive() && !k.IsExpired() && !k.IsQuotaExhausted() {
			return k, nil
		}
	}
	secret, err := s.GenerateKey()
	if err != nil {
		return nil, fmt.Errorf("generate web chat key: %w", err)
	}
	groupIDCopy := groupID
	k := &APIKey{
		UserID:  userID,
		Key:     secret,
		Name:    WebChatInternalKeyPrefix + strconv.FormatInt(groupID, 10),
		GroupID: &groupIDCopy,
		Status:  StatusAPIKeyActive,
		Quota:   0,
	}
	if err := s.apiKeyRepo.Create(ctx, k); err != nil {
		return nil, fmt.Errorf("create web chat key: %w", err)
	}
	s.InvalidateAuthCacheByKey(ctx, k.Key)
	s.compileAPIKeyIPRules(k)
	return k, nil
}
