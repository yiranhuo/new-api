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
import { describe, expect, it } from 'vitest'

import {
  USER_FORM_DEFAULT_VALUES,
  transformFormDataToPayload,
} from '../user-form'

describe('user group settings payload', () => {
  it('includes direct group grants and custom rates when updating a user', () => {
    const payload = transformFormDataToPayload(
      {
        ...USER_FORM_DEFAULT_VALUES,
        username: 'alice',
        allowed_groups: ['internal'],
        group_rates: { internal: 0.75 },
      },
      42
    )

    expect(payload).toMatchObject({
      id: 42,
      allowed_groups: ['internal'],
      group_rates: { internal: 0.75 },
    })
  })

  it('omits group access settings when creating a user', () => {
    const payload = transformFormDataToPayload({
      ...USER_FORM_DEFAULT_VALUES,
      username: 'alice',
    })

    expect(payload).not.toHaveProperty('allowed_groups')
    expect(payload).not.toHaveProperty('group_rates')
  })
})
