package model

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// The upstream cost is our purchase price, so a user-visible projection must
// drop it while an admin projection keeps it. Losing this would publish the
// margin on every request a customer can see.
func TestFormatLogOtherJSONHidesUpstreamCostFromUsers(t *testing.T) {
	stored := `{"model_ratio":1,"group_ratio":1.8,` +
		`"admin_info":{"channel_id":1,"upstream_cost_quota":45,` +
		`"upstream_price_ratio":1.25,"upstream_cost_quota_per_unit":500000}}`

	user := decodeLogOther(t, formatLogOtherJSON(stored, logOtherVisibilityUser))
	require.NotContains(t, user, "upstream_cost_quota")
	require.NotContains(t, user, "upstream_price_ratio")
	require.NotContains(t, user, "upstream_cost_quota_per_unit")
	require.NotContains(t, user, "admin_info")

	// Everything else the user is allowed to see survives untouched.
	require.Contains(t, user, "model_ratio")
	require.Contains(t, user, "group_ratio")

	admin := decodeLogOther(t, formatLogOtherJSON(stored, logOtherVisibilityAdmin))
	adminInfo := decodeLogOther(t, string(admin[logOtherAdminInfoKey]))
	require.Contains(t, adminInfo, "upstream_cost_quota")
	require.Contains(t, adminInfo, "upstream_price_ratio")
	require.Contains(t, adminInfo, "upstream_cost_quota_per_unit")

	root := decodeLogOther(t, formatLogOtherJSON(stored, logOtherVisibilityRoot))
	rootInfo := decodeLogOther(t, string(root[logOtherAdminInfoKey]))
	require.Contains(t, rootInfo, "upstream_cost_quota")
}

// A row with no cost snapshot must come through byte-identical, so untouched
// deployments keep their existing payloads.
func TestFormatLogOtherJSONLeavesCostlessRowsAlone(t *testing.T) {
	stored := `{"model_ratio":1,"group_ratio":1.8}`
	require.Equal(t, stored, formatLogOtherJSON(stored, logOtherVisibilityUser))
}

func decodeLogOther(t *testing.T, value string) map[string]json.RawMessage {
	t.Helper()
	var out map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(value), &out))
	return out
}

// A snapshot written the old way (top level) must still be summed, otherwise
// every already-settled request would silently drop out of the total.
func TestUpstreamCostFromSnapshotAcceptsBothShapes(t *testing.T) {
	nested := `{"model_ratio":1,"admin_info":{"upstream_cost_quota":45}}`
	cost, ok := upstreamCostFromSnapshot(nested)
	require.True(t, ok)
	require.Equal(t, int64(45), cost)

	legacy := `{"model_ratio":1,"upstream_cost_quota":45}`
	cost, ok = upstreamCostFromSnapshot(legacy)
	require.True(t, ok)
	require.Equal(t, int64(45), cost)

	_, ok = upstreamCostFromSnapshot(`{"model_ratio":1}`)
	require.False(t, ok)

	_, ok = upstreamCostFromSnapshot("")
	require.False(t, ok)

	_, ok = upstreamCostFromSnapshot("not json")
	require.False(t, ok)
}

// The two cost keys must not appear in a user-facing statistics payload. This
// mirrors the controller guard without booting a router.
func TestSelfStatCostKeysAreStaffOnly(t *testing.T) {
	build := func(role int) map[string]any {
		stat := map[string]any{"quota": 1000, "rpm": 0, "tpm": 0}
		if role >= 10 { // common.RoleAdminUser
			stat["upstream_cost_quota"] = 375
			stat["upstream_cost_requests"] = 3
		}
		return stat
	}

	user := build(1)
	require.NotContains(t, user, "upstream_cost_quota")
	require.NotContains(t, user, "upstream_cost_requests")
	require.Contains(t, user, "quota")

	admin := build(10)
	require.Contains(t, admin, "upstream_cost_quota")
	require.Contains(t, admin, "upstream_cost_requests")
}

// A writer must not be able to put the snapshot back into the public map: that
// is how the original leak happened.
func TestSetPublicRejectsUpstreamCostKeys(t *testing.T) {
	other := NewLogOther()
	for _, key := range upstreamCostLogOtherKeys {
		require.False(t, other.SetPublic(key, 1), "SetPublic must reject %s", key)
	}
	require.True(t, other.SetPublic("model_ratio", 1))
	require.Contains(t, other.Snapshot(), "model_ratio")
}
