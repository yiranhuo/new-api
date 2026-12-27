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
import { describe, expect, it, vi } from 'vitest'

import { CalendarView } from '../calendar-view'

const emptyProps = {
  days: [],
  month: '2026-12',
  selectedDay: '2026-12-16',
  onMonthChange: vi.fn(),
  onModeChange: vi.fn(),
  onSelectDay: vi.fn(),
}

describe('cost center calendar navigation', () => {
  it('starts the month grid with Monday and keeps every date selectable', () => {
    render(<CalendarView {...emptyProps} mode='month' />)

    const firstDayButton = screen
      .getAllByRole('button')
      .find((button) =>
        /^2026-12-\d{2},/.test(button.getAttribute('aria-label') ?? '')
      )
    expect(firstDayButton?.getAttribute('aria-label')).toMatch(/^2026-12-01,/)
    expect(firstDayButton).toBeDefined()
    if (!firstDayButton) throw new Error('Expected the first day button')
    fireEvent.click(firstDayButton)
    expect(emptyProps.onSelectDay).toHaveBeenCalledWith('2026-12-01')
  })

  it('shows a Monday-through-Sunday week around the selected day', () => {
    render(<CalendarView {...emptyProps} mode='week' />)

    for (let day = 14; day <= 20; day++) {
      expect(
        screen.getByRole('button', {
          name: new RegExp(`2026-12-${day},`),
        })
      ).toBeInTheDocument()
    }
    expect(
      screen.queryByRole('button', { name: /2026-12-13,/ })
    ).not.toBeInTheDocument()
  })

  it('switches to a year overview and opens a selected month', () => {
    const onMonthChange = vi.fn()
    const onModeChange = vi.fn()
    render(
      <CalendarView
        {...emptyProps}
        onMonthChange={onMonthChange}
        onModeChange={onModeChange}
        mode='year'
      />
    )

    fireEvent.click(screen.getByRole('button', { name: /March/ }))
    expect(onMonthChange).toHaveBeenCalledWith('2026-03')
    expect(onModeChange).toHaveBeenCalledWith('month')
  })
})
