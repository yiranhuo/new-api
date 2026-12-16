# Local patches on top of upstream

This fork tracks [QuantumNous/new-api](https://github.com/QuantumNous/new-api).
Everything below is a local change. When rebasing, each entry gives a search
anchor so the rebase can be resolved without reading the whole diff.

Upstream base of the first build: `bc4b67a` (tag `v1.0.0-rc.52`).

## Added files (no conflict risk)

| Path | Purpose |
| --- | --- |
| `setting/system_setting/force_upstream_stream_setting.go` | `force_upstream_stream.enabled` / `.exclude_channels` / `.include_models`, registered through `config.GlobalConfig.Register`. |
| `relay/helper/aggregate_stream.go` | `AggregateSSEResponse`: SSE frames to one `chat.completion` / `text_completion` JSON, including tool-call and reasoning folding and the second-to-last-frame usage fallback. |
| `relay/helper/force_stream.go` | `ShouldForceUpstreamStream` (decision) and `ForceStreamBody` (`stream: true` plus `stream_options.include_usage`). |
| `relay/helper/aggregate_stream_test.go` | Six tests over aggregation, tool calls, reasoning, empty streams, body rewrite and wildcards. |
| `web/src/features/system-update/repo.ts` | The single place naming the release source (`yiranhuo/new-api`, override with `VITE_UPDATE_REPO`). |
| `web/src/features/system-settings/maintenance/force-upstream-stream-section.tsx` | Settings UI for the toggle. |

## Edited files (the real conflict surface)

| Path | Anchor to search on rebase |
| --- | --- |
| `relay/compatible_handler.go` | `ShouldForceUpstreamStream` — sets `info.ForceUpstreamStream` after `requestplugin.Egress`, and aggregates after `DoRequest` but before `adaptor.DoResponse`. |
| `relay/common/relay_info.go` | `ForceUpstreamStream` — field next to `IsStream`, reset in `InitChannelMeta`. |
| `controller/option.go` | `case []any:` — options that are lists are stored as JSON text. |
| `web/src/features/system-update/api.ts` | `UPDATE_RELEASES_URL`. |
| `web/src/features/system-update/releases.ts` | `getUpdateReleasePageUrl`. |
| `web/src/features/system-settings/types.ts` and `.../operations/index.tsx` | `force_upstream_stream` keys in `OperationsSettings` and `defaultOperationsSettings`. |
| `web/src/features/system-settings/operations/section-registry.tsx` | `id: 'force-upstream-stream'`. |
| `web/src/features/system-update/__tests__/update-checking.test.tsx` | Asserts against `UPDATE_RELEASES_URL` instead of a literal upstream URL. |
| `README.md` | The fork note at the top. |

## Things that bite

- `bun run typecheck` is the type check. `npx tsc` dies on a `katex` override conflict.
- `go build ./...` needs `web/dist` to exist (`//go:embed web/dist`); CI builds the
  frontend first, a local build needs `mkdir -p web/dist`.
- Test files must be named `*_test.go`. `zz_*_tmp.go` is silently skipped.
- Do not rebase upstream history onto `main`: the fork's first three commits are
  unrelated to upstream and every file collides. Keep local work on a branch, or
  replay a tree onto the fork head (see the `commit-tree` recipe in the release notes).
- Keep `v0.1.0` as a **draft** release. The update checker takes the newest release in
  the list and a stray old one makes every build look outdated.

## Upstream cost accounting (added in `v1.0.0-rc.54-bree.1`)

A channel may carry `upstream_price_ratio` in its **`settings`** column (the
`dto.ChannelOtherSettings` blob). Note the trap: the channel table has both
`setting` (`dto.ChannelSettings`, protocol behaviour) and `settings`
(`ChannelOtherSettings`, business behaviour); the multiplier belongs in
`settings`. When set, every consume log gets a cost snapshot in its `other`
JSON's *public* section, so admins and users both see it while `admin_info`
stays stripped.

The multiplier means "relative to our list price": `0.85` is a 15% discount off
list, `1.3` a 30% markup. Cost is therefore `quota / group_ratio * ratio`, which
keeps it on the same scale the console already prints instead of inventing a
second dollar scale.

| Path | Purpose |
| --- | --- |
| `service/upstream_cost.go` | `ChannelUpstreamMultiplier`, `UpstreamCostQuotaConverted`, `AttachUpstreamCostQuota`. |
| `model/upstream_cost_stat_test.go` | Sum scoping (user, window, model) and malformed-row tolerance. |

| Path | Anchor to search on rebase |
| --- | --- |
| `relaykit/dto/channel_settings.go` | `UpstreamPriceRatio` — last field of `ChannelOtherSettings`. |
| `relay/common/relay_info.go` | `ChannelUpstreamMultiplier` — reset in `InitChannelMeta` next to `ForceUpstreamStream`. |
| `service/text_quota.go` | `attachUpstreamCostInfo` — called after `attachQuotaSaturation`, before `RecordConsumeLog`. |
| `model/log.go` | `costQuery` — the cost total needs its **own** statement; sharing the quota one inherits its `SUM(quota)` projection. |
| `controller/log.go` | `SumUsedQuota` returns the two extra fields in both the admin and self stat handlers. |
| `controller/misc.go` | `upstream_cost_quota_per_unit` in `/api/status`. |
| `web/src/features/channels/lib/channel-form.ts` | `upstream_price_ratio` in schema, defaults, `buildSettingsJSON`. |
| `web/src/features/channels/components/drawers/channel-mutate-drawer.tsx` | `upstreamPriceRatioFields`. |
| `web/src/features/usage-logs/components/log-cost-display.tsx` | `LogUpstreamCost`. |
| `web/src/features/usage-logs/components/common-logs-stats.tsx` | `hasUpstreamCost`. |

## User price ratio, channel Switch, user-channel routing, and topup user filter (added in `v1.0.0-rc.54-bree.22`)

1. **User-level price ratio override**: `users.price_ratio` (`decimal(10,6) default 0`, `0` = follow group ratio). Cached in-process via `model/user_price_ratio_cache.go` (do not add float fields to Redis `UserBase` since `common.RedisHGetObj` has no float branch). Applied in `relay/helper/price.go` (`HandleGroupRatio`, skipped on channel tests), `service/quota.go`, and `service/task_billing.go`. Logs keep original `group_ratio` via `GroupRatioInfo.LogGroupRatio()` and write `user_price_ratio` separately; `attachUpstreamCostInfo` divides by effective `summary.GroupRatio` so upstream cost is unaffected.
2. **Channel group filter fix + Switch status column**: `channels-table.tsx` keeps real group names in `groupFilterOptions` regardless of `sensitiveVisible`; `channels-columns.tsx` (`ChannelStatusCell`) and `channel-card.tsx` render a sliding `Switch` while preserving tag rows and `status === 3` (`Auto Disabled`) Tooltip (`wrap-anywhere`).
3. **User-to-channel routing (`user_channel_routes`)**: New table `user_channel_routes (user_id, channel_id)` plus optional `channels.settings.exclusive_users_only` flag and system option `user_channel_routing.fallback_to_default` (default `false` = strict). Enforced via `dto.FilterUserChannelRoute` across `model/channel_constraint.go`, `service/channel_select.go`, and `middleware/distributor.go`. Bidirectional admin UI in user edit drawer and channel `Assigned Users` dialog.
4. **Admin top-up & usage log user filtering**: `model/topup.go` (`QueryAllTopUps`) and `controller/topup.go` (`GetAllTopUps`) accept `user_id` / `username`, enrich `username`, and return `summary` totals. Shared `AdminUserCombobox` powers billing history, usage logs username filter, user row `UserBillingHistoryDialog` (orders + type=1 quota logs), and usage-log username quick menu.

### Added files
| Path | Purpose |
| --- | --- |
| `model/user_price_ratio_cache.go` | In-process TTL cache + invalidation for `users.price_ratio`. |
| `model/user_channel_route.go` | `UserChannelRoute` model, in-memory cache, CRUD, exclusive fast check. |
| `setting/system_setting/user_channel_routing_setting.go` | `user_channel_routing.fallback_to_default` setting. |
| `controller/user_channel_route.go` | `/api/user/:id/channels` and `/api/channel/:id/users` handlers. |
| `relay/helper/price_user_ratio_test.go` | Unit tests for user price ratio override, cache invalidation, and channel-test skip. |
| `service/upstream_cost_user_ratio_test.go` | Verifies upstream cost invariance and log field separation under user price ratio. |
| `service/user_channel_route_select_test.go` | End-to-end routing isolation, exclusivity, strict vs fallback, and delete cleanup tests. |
| `model/topup_filter_test.go` | Unit tests for `QueryAllTopUps` user/username/keyword filtering and totals. |
| `web/src/components/admin-user-combobox.tsx` | Async searchable user combobox for admin filters and dialogs. |
| `web/src/features/users/components/dialogs/user-billing-history-dialog.tsx` | Per-user billing history dialog (online top-up orders + type=1 top-up logs + totals). |
| `web/src/features/channels/components/dialogs/channel-users-dialog.tsx` | Channel-side assigned users & exclusive mode configuration dialog. |
| `web/src/features/system-settings/maintenance/user-channel-routing-section.tsx` | Operations settings UI for `user_channel_routing.fallback_to_default`. |

### Edited files
| Path | Anchor to search on rebase |
| --- | --- |
| `model/user.go`, `model/channel.go`, `model/main.go` | `PriceRatio`, `ChannelRouteCount`, `AssignedUserCount`, `&UserChannelRoute{}`. |
| `types/price_data.go`, `relay/helper/price.go`, `service/quota.go`, `service/task_billing.go`, `service/text_quota.go`, `service/log_info_generate.go` | `UserPriceRatio`, `LogGroupRatio`, `user_channel_fallback`. |
| `relaykit/dto/channel_settings.go`, `dto/channel_constraints.go`, `model/channel_constraint.go`, `service/channel_select.go`, `middleware/distributor.go` | `ExclusiveUsersOnly`, `FilterUserChannelRoute`, `ApplyUserChannelRouteConstraint`. |
| `model/topup.go`, `controller/topup.go`, `controller/user.go`, `controller/channel.go`, `controller/channel_authz.go` | `QueryAllTopUps`, `attachUserChannelRouteCounts`, `attachChannelAssignedUserCounts`, `assigned_user_count`. |
| `router/api-router.go`, `router/channel-router.go`, `middleware/access_token_routes.go` | `/:id/channels`, `/:id/users`. |
| `web/src/features/channels/components/{channels-table,channels-columns,channel-card,data-table-row-actions}.tsx` | `ChannelStatusCell`, `ChannelUsersDialog`, `groupFilterOptions`. |
| `web/src/features/users/{api,types,lib/user-form}.ts`, `web/src/features/users/components/{users-mutate-drawer,users-columns,data-table-row-actions}.tsx` | `price_ratio`, `Assigned Channels`, `UserBillingHistoryDialog`. |
| `web/src/features/wallet/{api,types,hooks/use-billing-history}.ts`, `web/src/features/wallet/components/dialogs/billing-history-dialog.tsx` | `AdminUserCombobox`, `TopupSummary`. |
| `web/src/features/usage-logs/{types,index}.tsx`, `web/src/features/usage-logs/components/{usage-logs-provider,common-logs-filter-bar,common-log-mobile-card,columns/common-logs-columns,dialogs/details-dialog}.tsx` | `user_price_ratio`, `billingHistoryUser`, `AdminUserCombobox`. |
| `web/src/features/system-settings/{types,operations/index,operations/section-registry}.tsx` | `user-channel-routing`. |

## Per-group user rate multipliers, admin balance history, channel switch polish, and review fixes (added in `v1.0.0-rc.54-bree.24`)

1. **User×group price ratio overrides (`user_group_rate_multipliers`, ikun2api `UserGroupRateMultiplier` equivalent)**: new table `user_group_rate_multipliers (user_id, group_name, rate_multiplier decimal(20,9))` unique on `(user_id, group_name)`; `model/user_group_rate.go` keeps an in-process snapshot (`InitUserGroupRateCache`, lazy `ensureUserGroupRateCacheLoaded`, `ReplaceUserGroupRates` replaces the whole list for one group in a transaction, `DeleteUserGroupRateByUser` on user delete). Effective ratio precedence in billing: `user_group_rate_multipliers` (user × billing group) → legacy `users.price_ratio` → `GroupGroupRatio` → `GroupRatio`. Wired in `relay/helper/price.go` `HandleGroupRatio`, `service/quota.go` `PreWssConsumeQuota`, `service/task_billing.go` `RecalculateTaskQuotaByTokens`, `controller/pricing.go` `GetPricing` and `controller/group.go` `GetUserGroups`. Admin API: `GET/PUT/DELETE /api/group/rate_multipliers?group=` (`controller/user_group_rate.go`, AdminAuth); PUT body `{group, entries:[{user_id, rate_multiplier}]}` is a full replacement, DELETE clears the group. UI: Users icon button in `GroupPricingTable` actions opens `GroupRateMultipliersDialog` (ikun2api style: group info bar, add-user combobox + rate, batch factor, filter, paginated table, unsaved/revert/save).
2. **Channel switch as sliding button (ikun2api account `schedulable` style)**: `channels-columns.tsx` `ChannelStatusCell` renders a plain `<button role="switch">` (h-5 w-9 pill, thumb translate-x-4) instead of the base-ui Switch; `channel-card.tsx` `showStatusBadge` restored to `isTagRow || (status !== ENABLED && status !== MANUAL_DISABLED)` so the card does not duplicate the badge. Auto-disabled badge/tooltip and `(enabledCount/keySize)` remain.
3. **Unified admin balance history (`GET /api/user/balance_history`, billing:read)**: `model/balance_history.go` aggregates admin quota adjustment logs (`logs.type=1`, `other.op.action` add/subtract/override or legacy `logs.quota`), successful `top_ups`, and used `redemptions` (unscoped), de-duplicating online top-up / redemption mirror logs; filters `user_id | username | source | keyword` (source: `all`/`admin_adjust`/`admin_add`/`admin_subtract`/`admin_override`/`online_topup`/`redemption`/`other`); returns `{page,page_size,total,items,summary}` + `BatchGetUsersNetRechargedQuota` for `users.total_recharged_quota`. UI: `BalanceHistoryDialog` opened from the admin-only `Balance History` button in the Wallet page header (`wallet/index.tsx`), hook `useAdminBalanceHistory`.
4. **Review fixes**: `controller/user.go` `UpdateUser` reads the raw body to detect a missing `price_ratio` (keeps `originUser.PriceRatio`), `GetSelfUserById` stops selecting `price_ratio`; `controller/user_channel_route.go` enforces `canManageTargetRole` on GET routes and on channel-side user changes, audit uses `recordManageAudit` with `channel_id`; `model/channel.go` deletes `user_channel_routes` when channels are deleted; `model/user.go` deletes routes and group rates on user delete/hard delete; `model/log_other.go` adds `user_price_ratio` to the admin-only log keys; `model/topup.go` casts PG `SUM(amount)::bigint`; `service/channel_select.go` snapshots/restores auto-group context keys before the fallback selection; `service/quota.go`/`task_billing.go` user ratio only overrides when a user×group row exists.
   Frontend: `users-mutate-drawer.tsx` `price_ratio` now uses `DraftNumberInput` (typing 0.8 no longer becomes 8) and refreshes after a partial route-save failure; `use-billing-history.ts` lets admins search by plain username and drops the redundant username when a user is selected; `user-billing-history-dialog.tsx` resets tab/search on user change.

### Added files
| Path | Purpose |
| --- | --- |
| `model/user_group_rate.go` | `UserGroupRate` model, in-memory cache, `ReplaceUserGroupRates`, `ListUserGroupRateRows`. |
| `model/user_group_rate_test.go` | Batch set/clear, per-group isolation, per-user delete tests. |
| `controller/user_group_rate.go` | `GET/PUT/DELETE /api/group/rate_multipliers` admin handlers. |
| `model/balance_history.go` | Unified admin balance history aggregation + `BatchGetUsersNetRechargedQuota`. |
| `model/balance_history_test.go` | Aggregation / filter / summary tests. |
| `controller/user_channel_route_test.go` | Role authorization and `price_ratio` preservation tests. |
| `controller/user_channel_route.go` | `GET/PUT /api/user/:id/channels`, `GET/PUT /api/channel/:id/users`. |
| `web/src/features/system-settings/models/group-rate-multipliers-dialog.tsx` | Per-group user rate multiplier dialog. |
| `web/src/features/wallet/hooks/use-admin-balance-history.ts` | Admin balance history pagination/filter hook. |
| `web/src/features/wallet/components/dialogs/balance-history-dialog.tsx` | Admin balance history dialog. |

### Edited files
| Path | Anchor to search on rebase |
| --- | --- |
| `model/main.go`, `model/user.go`, `model/channel.go`, `model/user_channel_route.go` | `&UserGroupRate{}`, `TotalRechargedQuota`, `DeleteUserGroupRateByUser`, `HasTable(&UserChannelRoute{})`. |
| `relay/helper/price.go`, `service/quota.go`, `service/task_billing.go`, `controller/pricing.go`, `controller/group.go` | `CacheGetUserGroupRate`, `UserPriceRatio`. |
| `router/api-router.go`, `middleware/access_token_routes.go` | `/rate_multipliers`, `/balance_history`. |
| `controller/topup.go`, `controller/user.go`, `controller/user_channel_route.go` | `GetAdminBalanceHistory`, `hasPriceRatioField`, `canManageTargetRole`. |
| `model/balance_history.go`, `model/balance_history_test.go` | `BalanceHistorySource`, `QueryAdminBalanceHistory`. |
| `web/src/features/channels/components/{channels-columns,channel-card}.tsx` | `ChannelStatusCell` `<button role='switch'>`, `showStatusBadge`. |
| `web/src/features/system-settings/{api.ts,models/group-ratio-visual-editor.tsx}` | `getGroupRateMultipliers`, `rateDialogGroup`. |
| `web/src/features/users/components/users-mutate-drawer.tsx`, `web/src/features/users/components/dialogs/user-billing-history-dialog.tsx` | `DraftNumberInput`, `setActiveTab('orders')`. |
| `web/src/features/wallet/{api.ts,types.ts,index.tsx,hooks/use-billing-history.ts,hooks/index.ts}` | `getAdminBalanceHistory`, `BalanceHistoryDialog`. |
