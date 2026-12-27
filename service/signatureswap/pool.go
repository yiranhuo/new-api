package signatureswap

import (
	"fmt"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// poolEntry is one pre-minted signature waiting for a request. Entries are
// consumed at most once so the same replacement signature is never handed to
// two different requests (which would make the signature fingerprint repeat).
type poolEntry struct {
	signature string
	expiresAt int64
	sourceKey string
}

var signaturePool = struct {
	sync.Mutex
	entries   map[string][]poolEntry
	refilling map[string]bool
}{
	entries:   map[string][]poolEntry{},
	refilling: map[string]bool{},
}

func poolKeyFor(plan *Plan) string {
	return fmt.Sprintf("%d|%d|%s", plan.ChannelID, plan.Tier.maxInputTokens, plan.Model)
}

// takeFromPool removes and returns one unexpired pre-minted signature.
func takeFromPool(plan *Plan) (string, bool) {
	key := poolKeyFor(plan)
	signaturePool.Lock()
	defer signaturePool.Unlock()
	entries := signaturePool.entries[key]
	now := time.Now().Unix()
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].expiresAt > 0 && entries[i].expiresAt < now {
			entries = append(entries[:i], entries[i+1:]...)
			continue
		}
		entry := entries[i]
		entries = append(entries[:i], entries[i+1:]...)
		signaturePool.entries[key] = entries
		return entry.signature, true
	}
	signaturePool.entries[key] = entries
	return "", false
}

// maybeRefillPool starts a background refill for the plan's pool slot when
// the pool is enabled and below its configured size.
func maybeRefillPool(plan *Plan) {
	if plan == nil || plan.Settings == nil {
		return
	}
	size := settingPoolSize(plan.Settings)
	if size <= 0 {
		return
	}
	key := poolKeyFor(plan)
	signaturePool.Lock()
	if signaturePool.refilling[key] {
		signaturePool.Unlock()
		return
	}
	if len(signaturePool.entries[key]) >= size {
		signaturePool.Unlock()
		return
	}
	signaturePool.refilling[key] = true
	signaturePool.Unlock()

	go refillPool(plan, key, size)
}

func refillPool(plan *Plan, key string, size int) {
	defer func() {
		if r := recover(); r != nil {
			common.SysError(common.LogText("signature swap: pool refill panic: %v", r))
		}
		signaturePool.Lock()
		signaturePool.refilling[key] = false
		signaturePool.Unlock()
	}()
	for {
		signaturePool.Lock()
		count := len(signaturePool.entries[key])
		signaturePool.Unlock()
		if count >= size || plan.Settings == nil {
			return
		}
		sig, sourceKey, outcome := mintWithFallback(plan, false)
		if outcome != mintSucceeded {
			return
		}
		expiresAt := time.Now().Unix() + int64(settingPoolTTLSeconds(plan.Settings))
		signaturePool.Lock()
		signaturePool.entries[key] = append(signaturePool.entries[key], poolEntry{
			signature: sig,
			expiresAt: expiresAt,
			sourceKey: sourceKey,
		})
		signaturePool.Unlock()
	}
}

// resetPools clears the in-process pools (used by tests).
func resetPools() {
	signaturePool.Lock()
	defer signaturePool.Unlock()
	signaturePool.entries = map[string][]poolEntry{}
	signaturePool.refilling = map[string]bool{}
}
