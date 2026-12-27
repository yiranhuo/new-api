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
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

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

let inheritedGroups: Record<string, string[]> | undefined

beforeEach(() => {
  inheritedGroups = { default: ['default', 'public'], vip: ['vip', 'public'] }
  useAuthStore.getState().auth.setUser({ id: 1, username: 'root', role: 100 })
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/authz/catalog') {
      return { data: { success: true, data: { resources: [], roles: [] } } }
    }
    if (url === '/api/group/') {
      return {
        data: {
          success: true,
          data: ['default', 'public', 'private-models', 'unassigned', 'vip'],
          inherited_groups: inheritedGroups,
        },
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
})

function renderUserDrawer() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  return render(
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
}

it('editing a user checks inherited access and saves only editable direct grants', async () => {
  const user = userEvent.setup()
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  renderUserDrawer()

  await screen.findByText('User group access')
  for (const group of ['default', 'public']) {
    const checkbox = screen.getByLabelText(`授权此用户使用分组 ${group}`)
    expect(checkbox).toBeChecked()
    expect(checkbox).toHaveAttribute('aria-disabled', 'true')
    await user.click(checkbox)
    expect(checkbox).toBeChecked()
  }
  expect(
    screen.getByLabelText('授权此用户使用分组 unassigned')
  ).not.toBeChecked()
  expect(
    screen.getByText('默认倍率：1.7倍。留空时沿用此倍率。')
  ).toBeInTheDocument()
  expect(
    screen.getByLabelText('授权此用户使用分组 private-models')
  ).toBeChecked()
  expect(
    screen.getByRole('spinbutton', { name: '分组 private-models 的专属倍率' })
  ).toHaveValue(0.5)

  await user.click(screen.getByLabelText('授权此用户使用分组 private-models'))
  expect(
    screen.getByLabelText('授权此用户使用分组 private-models')
  ).not.toBeChecked()
  await user.click(screen.getByLabelText('授权此用户使用分组 unassigned'))
  await user.click(screen.getByRole('button', { name: 'Save changes' }))
  await waitFor(() => expect(put).toHaveBeenCalled())
  expect(put.mock.calls[0][1]).toMatchObject({
    allowed_groups: ['unassigned'],
    group_rates: { 'private-models': 0.5 },
  })
})

it('changing the primary group immediately updates inherited checkboxes', async () => {
  const user = userEvent.setup()
  renderUserDrawer()
  await screen.findByText('User group access')

  await user.click(screen.getByRole('combobox', { name: 'Group' }))
  await user.click(await screen.findByRole('option', { name: 'vip' }))

  expect(screen.getByLabelText('授权此用户使用分组 default')).not.toBeChecked()
  expect(
    screen.getByLabelText('授权此用户使用分组 default')
  ).not.toHaveAttribute('aria-disabled', 'true')
  expect(screen.getByLabelText('授权此用户使用分组 vip')).toBeChecked()
  expect(screen.getByLabelText('授权此用户使用分组 vip')).toHaveAttribute(
    'aria-disabled',
    'true'
  )
  expect(screen.getByLabelText('授权此用户使用分组 public')).toBeChecked()
  expect(
    screen.getByLabelText('授权此用户使用分组 private-models')
  ).toBeChecked()
})

it('a server without inherited metadata preserves editable direct grants', async () => {
  inheritedGroups = undefined
  renderUserDrawer()
  await screen.findByText('User group access')

  expect(
    screen.getByLabelText('授权此用户使用分组 private-models')
  ).toBeChecked()
  expect(
    screen.getByLabelText('授权此用户使用分组 private-models')
  ).not.toHaveAttribute('aria-disabled', 'true')
  expect(screen.getByLabelText('授权此用户使用分组 public')).not.toBeChecked()
})

afterEach(() => {
  vi.restoreAllMocks()
  useAuthStore.getState().auth.reset()
})
