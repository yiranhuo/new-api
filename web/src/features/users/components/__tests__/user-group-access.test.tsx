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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import type { User } from '../../types'
import { UsersMutateDrawer } from '../users-mutate-drawer'
import { UsersProvider } from '../users-provider'

const target: User = {
  id: 2,
  username: 'managed-user',
  display_name: 'Managed user',
  role: 1,
  status: 1,
  quota: 0,
  used_quota: 0,
  request_count: 0,
  group: 'default',
}

it('editing a user shows the inherited ratio and the direct group grant in Chinese', async () => {
  useAuthStore.getState().auth.setUser({ id: 1, username: 'root', role: 100 })
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/authz/catalog') {
      return { data: { success: true, data: { resources: [], roles: [] } } }
    }
    if (url === '/api/group/') {
      return {
        data: { success: true, data: ['default', 'private-models'] },
      }
    }
    if (url === '/api/user/2') {
      return {
        data: {
          success: true,
          data: {
            ...target,
            allowed_groups: ['private-models'],
            group_rates: { 'private-models': 0.5 },
            group_default_rates: { default: 1, 'private-models': 1.7 },
            group_access_supported: true,
          },
        },
      }
    }
    return { data: { success: false, data: {} } }
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })

  render(
    <QueryClientProvider client={client}>
      <UsersProvider>
        <UsersMutateDrawer
          open
          onOpenChange={() => undefined}
          currentRow={target}
        />
      </UsersProvider>
    </QueryClientProvider>
  )

  expect(await screen.findByText('用户专属分组授权')).toBeInTheDocument()
  expect(
    await screen.findByText('默认倍率：1.7倍。留空时沿用此倍率。')
  ).toBeInTheDocument()
  expect(
    screen.getByLabelText('授权此用户使用分组 private-models')
  ).toBeChecked()
  expect(
    screen.getByRole('spinbutton', { name: '分组 private-models 的专属倍率' })
  ).toHaveValue(0.5)
})

afterEach(() => {
  vi.restoreAllMocks()
  useAuthStore.getState().auth.reset()
})
