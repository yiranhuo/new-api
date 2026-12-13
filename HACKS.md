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
