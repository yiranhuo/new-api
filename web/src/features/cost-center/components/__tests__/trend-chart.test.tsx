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
import { expect, it } from 'vitest'

import { DailyTrendChart } from '../trend-charts'

it('lets an admin hide and show each trend series', () => {
  render(<DailyTrendChart days={[]} />)
  const revenue = screen.getByRole('checkbox', {
    name: /Show series Total Revenue/,
  })

  expect(revenue).toBeChecked()
  fireEvent.click(revenue)
  expect(revenue).not.toBeChecked()
  fireEvent.click(revenue)
  expect(revenue).toBeChecked()
})
