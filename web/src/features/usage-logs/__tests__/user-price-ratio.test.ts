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
import assert from 'node:assert/strict'
import { describe, test } from 'vitest'

import type { LogOtherData } from '../types'
import { getUserPriceRatio } from '../lib/format'

describe('usage log user price ratio', () => {
  test('reads the admin-only snapshot from admin_info', () => {
    const other: LogOtherData = {
      group_ratio: 1.7,
      admin_info: { user_price_ratio: 1.6 },
    }
    assert.equal(getUserPriceRatio(other), 1.6)
  })

  test('keeps supporting the legacy top-level field', () => {
    const other: LogOtherData = { user_price_ratio: 1.5 }
    assert.equal(getUserPriceRatio(other), 1.5)
  })

  test('prefers admin_info over a stale top-level value', () => {
    const other: LogOtherData = {
      user_price_ratio: 1.7,
      admin_info: { user_price_ratio: 1.6 },
    }
    assert.equal(getUserPriceRatio(other), 1.6)
  })

  test('ignores invalid or non-positive values', () => {
    assert.equal(
      getUserPriceRatio({ admin_info: { user_price_ratio: 0 } }),
      null
    )
    assert.equal(
      getUserPriceRatio({ admin_info: { user_price_ratio: -1 } }),
      null
    )
    assert.equal(getUserPriceRatio({ admin_info: {} }), null)
    assert.equal(getUserPriceRatio(null), null)
  })
})
