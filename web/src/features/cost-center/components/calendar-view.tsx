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
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { toIntlLocale } from '@/i18n/languages'
import dayjs from '@/lib/dayjs'
import { formatCurrencyUSD, formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import type { CostCenterDayRow } from '../types'

export type CalendarMode = 'month' | 'week' | 'year'

interface CalendarViewProps {
  days: CostCenterDayRow[]
  month: string
  mode: CalendarMode
  onModeChange: (mode: CalendarMode) => void
  onMonthChange: (month: string) => void
  onSelectDay: (day: string) => void
  selectedDay?: string
}

export function CalendarView({
  days,
  month,
  mode,
  onModeChange,
  onMonthChange,
  onSelectDay,
  selectedDay,
}: CalendarViewProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const percent = new Intl.NumberFormat(locale, {
    minimumFractionDigits: 1,
    maximumFractionDigits: 1,
  })
  const dayMap = useMemo(
    () => new Map(days.map((day) => [day.day, day])),
    [days]
  )
  const first = dayjs(`${month}-01`)
  const anchor = selectedDay ? dayjs(selectedDay) : first
  const weekStart = anchor.subtract((anchor.day() + 6) % 7, 'day')
  const visibleStart = mode === 'week' ? weekStart : first
  const visibleDays = mode === 'week' ? 7 : first.daysInMonth()
  const startWeekday = mode === 'week' ? 0 : (first.day() + 6) % 7
  const cells: { key: string; day: string | null }[] = []
  for (let index = 0; index < startWeekday; index++) {
    cells.push({ key: `pad-start-${index}`, day: null })
  }
  for (let index = 0; index < visibleDays; index++) {
    const day = visibleStart.add(index, 'day').format('YYYY-MM-DD')
    cells.push({ key: day, day })
  }
  while (cells.length % 7 !== 0) {
    cells.push({ key: `pad-end-${cells.length}`, day: null })
  }

  const weekdayLabels = useMemo(() => {
    const formatter = new Intl.DateTimeFormat(locale, { weekday: 'short' })
    return Array.from({ length: 7 }, (_, index) =>
      formatter.format(new Date(2023, 0, 2 + index))
    )
  }, [locale])

  let step: 'year' | 'week' | 'month' = 'month'
  if (mode === 'year') step = 'year'
  if (mode === 'week') step = 'week'
  const current = mode === 'week' ? weekStart : first
  const previous = current.subtract(1, step)
  const next = current.add(1, step)
  let title = first.format('YYYY-MM')
  if (mode === 'year') title = first.format('YYYY')
  if (mode === 'week') {
    title = `${weekStart.format('YYYY-MM-DD')} ~ ${weekStart.add(6, 'day').format('YYYY-MM-DD')}`
  }
  const viewLabels: Record<CalendarMode, string> = {
    week: t('Week'),
    month: t('Month'),
    year: t('Year'),
  }

  const renderDayButton = (day: string, compact = false) => {
    const row = dayMap.get(day)
    const profit = row?.profit ?? 0
    const hasData =
      !!row &&
      (row.requests > 0 ||
        row.revenue !== 0 ||
        row.cost !== 0 ||
        row.expenses > 0)
    const isSelected = day === selectedDay
    return (
      <button
        key={day}
        type='button'
        onClick={() => onSelectDay(day)}
        aria-pressed={isSelected}
        aria-label={`${day}, ${t('Profit')} ${formatCurrencyUSD(profit)}`}
        className={cn(
          'flex min-h-20 flex-col rounded-lg border p-2 text-left transition-colors hover:border-border hover:bg-accent/40 sm:min-h-24',
          isSelected && 'border-primary/60 bg-primary/5',
          !hasData && 'border-transparent bg-muted/30 text-muted-foreground',
          profit < 0 && 'border-rose-500/20 bg-rose-500/5',
          compact && 'min-h-14 p-1.5'
        )}
      >
        <span className='text-sm font-medium tabular-nums'>
          {Number(day.slice(8))}
        </span>
        {hasData && row ? (
          <span className='mt-1 flex flex-col gap-0.5 text-xs'>
            <span
              className={cn(
                'font-semibold tabular-nums',
                profit < 0 && 'text-rose-600 dark:text-rose-400'
              )}
            >
              {formatCurrencyUSD(profit)}
            </span>
            <span className='text-muted-foreground tabular-nums'>
              {t('Gross profit')}: {formatCurrencyUSD(row.gross_profit)}
            </span>
            {row.expenses > 0 && (
              <span className='text-muted-foreground tabular-nums'>
                {t('Extra expenses')}: {formatCurrencyUSD(row.expenses)}
              </span>
            )}
            {!compact && (
              <span className='text-muted-foreground tabular-nums'>
                {t('Requests')}: {formatNumber(row.requests, locale)}
              </span>
            )}
            {!compact && (
              <span className='text-muted-foreground tabular-nums'>
                {percent.format(row.margin)}%
              </span>
            )}
          </span>
        ) : null}
      </button>
    )
  }

  return (
    <Card className='min-w-0'>
      <CardHeader className='flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between'>
        <CardTitle>{t('Daily Calendar')}</CardTitle>
        <div className='flex flex-wrap items-center gap-2'>
          <div
            className='bg-muted flex rounded-lg p-0.5'
            aria-label={t('Calendar view')}
          >
            {(['week', 'month', 'year'] as const).map((view) => (
              <Button
                key={view}
                size='sm'
                variant={mode === view ? 'default' : 'ghost'}
                className='h-7 px-2 text-xs'
                aria-pressed={mode === view}
                onClick={() => onModeChange(view)}
              >
                {viewLabels[view]}
              </Button>
            ))}
          </div>
          <Button
            variant='ghost'
            size='icon'
            className='size-7'
            aria-label={t('Previous period')}
            onClick={() =>
              mode === 'week'
                ? onSelectDay(previous.format('YYYY-MM-DD'))
                : onMonthChange(previous.format('YYYY-MM'))
            }
          >
            <ChevronLeft className='size-4' />
          </Button>
          <span className='min-w-28 text-center text-sm font-medium'>
            {title}
          </span>
          <Button
            variant='ghost'
            size='icon'
            className='size-7'
            aria-label={t('Next period')}
            onClick={() =>
              mode === 'week'
                ? onSelectDay(next.format('YYYY-MM-DD'))
                : onMonthChange(next.format('YYYY-MM'))
            }
          >
            <ChevronRight className='size-4' />
          </Button>
        </div>
      </CardHeader>
      <CardContent>
        {mode === 'year' ? (
          <div className='grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-4'>
            {Array.from({ length: 12 }, (_, index) => {
              const value = first.month(index)
              const key = value.format('YYYY-MM')
              const monthDays = days.filter((day) => day.day.startsWith(key))
              const revenue = monthDays.reduce(
                (sum, day) => sum + day.revenue,
                0
              )
              const cost = monthDays.reduce((sum, day) => sum + day.cost, 0)
              const expenses = monthDays.reduce(
                (sum, day) => sum + day.expenses,
                0
              )
              return (
                <button
                  key={key}
                  type='button'
                  onClick={() => {
                    onMonthChange(key)
                    onModeChange('month')
                  }}
                  className='hover:bg-accent/40 rounded-lg border p-3 text-left transition-colors'
                >
                  <span className='text-sm font-medium'>
                    {value.format('MMMM')}
                  </span>
                  <span className='text-muted-foreground mt-2 block text-xs'>
                    {t('Revenue')}: {formatCurrencyUSD(revenue)}
                  </span>
                  <span className='text-muted-foreground mt-1 block text-xs'>
                    {t('Net profit')}:{' '}
                    {formatCurrencyUSD(revenue - cost - expenses)}
                  </span>
                </button>
              )
            })}
          </div>
        ) : (
          <>
            <div className='text-muted-foreground grid grid-cols-7 gap-1 text-center text-xs'>
              {weekdayLabels.map((label) => (
                <div key={label} className='py-1 font-medium'>
                  {label}
                </div>
              ))}
            </div>
            <div className='mt-1 grid grid-cols-7 gap-1.5'>
              {cells.map((cell) =>
                cell.day ? (
                  renderDayButton(cell.day)
                ) : (
                  <div key={cell.key} className='min-h-20 sm:min-h-24' />
                )
              )}
            </div>
          </>
        )}
        <div className='text-muted-foreground mt-3 flex flex-wrap items-center gap-3 text-xs'>
          <span>{t('Amounts are shown in USD')}</span>
          {mode === 'month' && (
            <span className='ml-auto'>
              {t('Total Requests')}:{' '}
              {formatNumber(
                days
                  .filter((day) => day.day.startsWith(month))
                  .reduce((sum, day) => sum + day.requests, 0),
                locale
              )}
            </span>
          )}
        </div>
      </CardContent>
    </Card>
  )
}
