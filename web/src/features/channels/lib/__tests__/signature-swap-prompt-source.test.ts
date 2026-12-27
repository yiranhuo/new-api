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
import { describe, expect, test } from 'vitest'

import { channelSchema } from '../../types'
import {
  buildSettingJSON,
  CHANNEL_FORM_DEFAULT_VALUES,
  transformChannelToFormDefaults,
  transformFormDataToCreatePayload,
} from '../channel-form'

function channelWithSetting(setting: Record<string, unknown>) {
  return channelSchema.parse({
    id: 1,
    name: 'Test channel',
    key: '',
    type: 14,
    status: 1,
    created_time: 0,
    test_time: 0,
    response_time: 0,
    balance_updated_time: 0,
    setting: JSON.stringify(setting),
  })
}

describe('signature swap prompt source', () => {
  test('new channels default to the last user message', () => {
    expect(CHANNEL_FORM_DEFAULT_VALUES.signature_swap_prompt_source).toBe('user')
    expect(
      JSON.parse(buildSettingJSON(CHANNEL_FORM_DEFAULT_VALUES))
    ).not.toHaveProperty('signature_swap')
  })

  test('saving a channel enabled preserves the selected prompt source', () => {
    const values = {
      ...transformChannelToFormDefaults(
        channelWithSetting({
          signature_swap: {
            enabled: true,
            prompt_source: 'math',
            max_user_prompt_tokens: 100000,
          },
        })
      ),
      signature_swap_enabled: true,
    }
    const created = transformFormDataToCreatePayload(values)
    expect(typeof created.channel.setting).toBe('string')
    const setting = JSON.parse(created.channel.setting ?? '{}')
    expect(setting.signature_swap.prompt_source).toBe('math')
    expect(setting.signature_swap.max_user_prompt_tokens).toBe(100000)

    const roundTripped = transformChannelToFormDefaults(
      channelWithSetting(setting)
    )
    expect(roundTripped.signature_swap_prompt_source).toBe('math')
  })

  test('a channel without a prompt source reloads as user', () => {
    const values = transformChannelToFormDefaults(
      channelWithSetting({
        signature_swap: { enabled: true, models: ['claude-opus-4-8'] },
      })
    )
    expect(values.signature_swap_prompt_source).toBe('user')
  })
})
