/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import type { UsageLog } from '../data/schema'
import { renderAuditContent, renderLogContent, parseLogOther } from './format'
import { buildQuotaAuditOperation } from './quota-audit-operation'

export interface QuotaLogRowModel {
  title: string
  detail: string | null
  operator: string | null
  delta: number
}

function finiteQuotaParam(value: unknown): number | null {
  if (typeof value === 'number' && Number.isFinite(value)) return value
  if (typeof value === 'string' && value.trim() !== '') {
    const parsed = Number(value)
    if (Number.isFinite(parsed)) return parsed
  }
  return null
}

/**
 * Describe a type=1 quota log row using its structured `other.op` descriptor,
 * so admin adjustments show localized text with the real quota delta instead
 * of the raw English template and a zero `quota` column.
 */
export function describeQuotaLogEntry(
  item: UsageLog,
  t: (key: string, options?: Record<string, unknown>) => string
): QuotaLogRowModel {
  const other = parseLogOther(item.other)
  const opAction = other?.op?.action ?? ''
  const opParams = other?.op?.params ?? {}
  const operation = opAction
    ? buildQuotaAuditOperation(
        opAction,
        opParams,
        other?.audit_info?.success !== false,
        t
      )
    : null
  const title = operation
    ? operation.summary
    : (renderAuditContent(other, t) ??
      renderLogContent(other, t) ??
      (item.content || t('Top-up')))
  let delta = item.quota
  if (operation) {
    const from = finiteQuotaParam(opParams.from)
    const to = finiteQuotaParam(opParams.to)
    const quota =
      finiteQuotaParam(opParams.quota) ??
      finiteQuotaParam(opParams.requested_quota)
    if (from !== null && to !== null) {
      delta = to - from
    } else if (quota !== null) {
      delta = opAction === 'user.quota_subtract' ? -quota : quota
    } else {
      delta = 0
    }
  }
  const operator = other?.admin_info?.admin_username?.trim()
  return {
    title,
    detail: operation?.description ?? null,
    operator: operator || null,
    delta,
  }
}

