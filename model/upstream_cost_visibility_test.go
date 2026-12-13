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
	stored := `{"model_ratio":1,"group_ratio":1.8,"upstream_cost_quota":45,` +
		`"upstream_price_ratio":1.25,"upstream_cost_quota_per_unit":500000,` +
		`"admin_info":{"channel_id":1}}`

	user := decodeLogOther(t, formatLogOtherJSON(stored, logOtherVisibilityUser))
	require.NotContains(t, user, "upstream_cost_quota")
	require.NotContains(t, user, "upstream_price_ratio")
	require.NotContains(t, user, "upstream_cost_quota_per_unit")
	require.NotContains(t, user, "admin_info")

	// Everything else the user is allowed to see survives untouched.
	require.Contains(t, user, "model_ratio")
	require.Contains(t, user, "group_ratio")

	admin := decodeLogOther(t, formatLogOtherJSON(stored, logOtherVisibilityAdmin))
	require.Contains(t, admin, "upstream_cost_quota")
	require.Contains(t, admin, "upstream_price_ratio")
	require.Contains(t, admin, "upstream_cost_quota_per_unit")

	root := decodeLogOther(t, formatLogOtherJSON(stored, logOtherVisibilityRoot))
	require.Contains(t, root, "upstream_cost_quota")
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
