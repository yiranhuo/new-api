import { createInstance } from 'i18next'
import { describe, expect, test } from 'vitest'

import en from '@/i18n/locales/en.json'
import zh from '@/i18n/locales/zh.json'

import type { UsageLog } from '../../data/schema'
import { describeQuotaLogEntry } from '../quota-log-entry'

const baseLog = (overrides: Partial<UsageLog>): UsageLog => ({
  id: 1,
  user_id: 6,
  created_at: 1797625258,
  type: 1,
  content: '',
  username: '2290569893@qq.com',
  token_name: '',
  model_name: '',
  quota: 0,
  prompt_tokens: 0,
  completion_tokens: 0,
  use_time: 0,
  is_stream: false,
  channel: 0,
  channel_name: '',
  token_id: 0,
  group: '',
  ip: '',
  request_id: '',
  upstream_request_id: '',
  other: '',
  ...overrides,
})

const addLog = baseLog({
  id: 1016944,
  content: 'Increased user quota by 33500000000',
  other: JSON.stringify({
    op: {
      action: 'user.quota_add',
      params: {
        from: 21337865566,
        mode: 'add',
        quota: 33500000000,
        requested_quota: 33500000000,
        target_user_id: 6,
        target_username: '2290569893@qq.com',
        to: 54837865566,
      },
    },
    admin_info: { admin_id: 1, admin_username: 'admin@qq.com' },
  }),
})

describe('describeQuotaLogEntry', () => {
  test('localizes admin quota add via op descriptor and computes the delta', async () => {
    const i18n = createInstance()
    await i18n.init({
      lng: 'zh',
      resources: { en, zh },
      interpolation: { escapeValue: false },
    })
    const row = describeQuotaLogEntry(addLog, i18n.t)
    expect(row.title).toBe('增加用户「2290569893@qq.com」的额度（ID: 6）')
    expect(row.detail).toContain('请求数额')
    expect(row.detail).toContain('$67,000')
    expect(row.detail).toContain('→')
    expect(row.delta).toBe(33500000000)
    expect(row.operator).toBe('admin@qq.com')
  })

  test('subtract uses negative delta and override uses from/to difference', () => {
    const t = (key: string, opts?: Record<string, unknown>) =>
      opts ? `${key}|${JSON.stringify(opts)}` : key
    const subtract = describeQuotaLogEntry(
      baseLog({
        other: JSON.stringify({
          op: {
            action: 'user.quota_subtract',
            params: { from: 5000000, to: 3000000, quota: 2000000 },
          },
        }),
      }),
      t
    )
    expect(subtract.delta).toBe(-2000000)
    const override = describeQuotaLogEntry(
      baseLog({
        other: JSON.stringify({
          op: {
            action: 'user.quota_override',
            params: { from: 1000000, to: 4000000 },
          },
        }),
      }),
      t
    )
    expect(override.delta).toBe(3000000)
  })

  test('falls back to raw content when the log has no structured descriptor', () => {
    const t = (key: string) => key
    const row = describeQuotaLogEntry(
      baseLog({ content: 'Legacy top-up note' }),
      t
    )
    expect(row.title).toBe('Legacy top-up note')
    expect(row.detail).toBeNull()
    expect(row.operator).toBeNull()
  })
})
