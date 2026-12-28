/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as published by
the Free Software Foundation, either version 3 of the License, or
(at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'

import { ExpenseManager } from '../expense-manager'

it('adds an expense on the selected date with a positive USD amount', async () => {
  const user = userEvent.setup()
  const onCreate = vi.fn().mockResolvedValue(undefined)
  render(
    <ExpenseManager
      expenses={[]}
      selectedDay='2026-12-15'
      onCreate={onCreate}
      onDelete={vi.fn()}
    />
  )

  await user.click(screen.getByRole('button', { name: 'Add expense' }))
  expect(screen.getByLabelText('Date and time')).toHaveValue(
    '2026-12-15T12:00'
  )
  fireEvent.change(screen.getByLabelText('Date and time'), {
    target: { value: '2026-12-15T14:05:09' },
  })
  await user.type(screen.getByLabelText('Expense name'), 'GPU server')
  await user.type(screen.getByLabelText('Amount (USD)'), '32.50')
  await user.type(screen.getByLabelText('Note (optional)'), 'December invoice')
  await user.click(screen.getByRole('button', { name: 'Save' }))

  expect(onCreate).toHaveBeenCalledWith({
    name: 'GPU server',
    day: '2026-12-15',
    time: '14:05:09',
    amount: 32.5,
    note: 'December invoice',
  })
})

it('confirms before removing an expense', async () => {
  const user = userEvent.setup()
  const onDelete = vi.fn().mockResolvedValue(undefined)
  render(
    <ExpenseManager
      expenses={[
        {
          id: 3,
          name: 'GPU server',
          day: '2026-12-15',
          amount: 20,
          note: '',
          created_by: 1,
          created_at: 1,
        },
      ]}
      onCreate={vi.fn()}
      onDelete={onDelete}
    />
  )

  await user.click(
    screen.getByRole('button', { name: 'Delete expense GPU server' })
  )
  expect(onDelete).not.toHaveBeenCalled()
  await user.click(screen.getByRole('button', { name: /^Delete$/ }))
  expect(onDelete).toHaveBeenCalledWith(3)
})
