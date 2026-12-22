// Package policywatch keeps a consumer on a provider's current policy from
// the moment it starts. The MCP gateway and the LLM proxy share it.
package policywatch

import (
	"fmt"
	"sync"

	"lictorate.com/vanzik/v2/pkg/policy"
)

// Follow calls apply with tenantID's current policy before it returns, and
// again with every later version until stop is called. Calls to apply never
// overlap. On error nothing stays subscribed.
//
// It subscribes before it reads: a change between the two then arrives through
// the callback, where reading first would lose it. If the callback has already
// delivered a policy, the one read is older or the same and is dropped.
func Follow(provider policy.PolicyProvider, tenantID string, apply func(*policy.Policy)) (stop func(), err error) {
	var mu sync.Mutex
	delivered := false

	stop, err = provider.Watch(tenantID, func(pol *policy.Policy) {
		mu.Lock()
		defer mu.Unlock()
		delivered = true
		apply(pol)
	})
	if err != nil {
		return nil, fmt.Errorf("policy watch for tenant %q: %w", tenantID, err)
	}
	pol, err := provider.Get(tenantID)
	if err != nil {
		stop()
		return nil, fmt.Errorf("policy get for tenant %q: %w", tenantID, err)
	}

	mu.Lock()
	defer mu.Unlock()
	if !delivered {
		apply(pol)
	}
	return stop, nil
}
