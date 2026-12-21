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
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import dayjs from '@/lib/dayjs'
import { toIntlLocale } from '@/i18n/languages'
import { formatCurrencyUSD, formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import type { CostCenterDayRow } from '../types'

interface CalendarViewProps {
  days: CostCenterDayRow[]
  month: string // YYYY-MM
  onMonthChange: (month: string) => void
  onSelectDay?: (day: string) => void
  selectedDay?: string
}

export function CalendarView({
  days,
  month,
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

  const dayMap = useMemo(() => {
    const map = new Map<string, CostCenterDayRow>()
    for (const d of days) map.set(d.day, d)
    return map
  }, [days])

  const first = dayjs(month + '-01')
  const daysInMonth = first.daysInMonth()
  const startWeekday = first.day() // 0 = Sunday
  const cells: { key: string; day: string | null }[] = []
  for (let i = 0; i < startWeekday; i++) cells.push({ key: `pad-a-${i}`, day: null })
  for (let d = 1; d <= daysInMonth; d++) {
    cells.push({ key: first.date(d).format('YYYY-MM-DD'), day: first.date(d).format('YYYY-MM-DD') })
  }
  for (let i = 0, n = (7 - (cells.length % 7)) % 7; i < n; i++) {
    cells.push({ key: `pad-b-${i}`, day: null })
  }

  const weekdayLabels = useMemo(() => {
    const formatter = new Intl.DateTimeFormat(locale, { weekday: 'short' })
    // 2023-01-01 is a Sunday
    return Array.from({ length: 7 }, (_, i) =>
      formatter.format(new Date(2023, 0, 1 + i))
    )
  }, [locale])
  const weekdays = useMemo(
    () => weekdayLabels.map((label, i) => ({ label, key: `wd-${i}` })),
    [weekdayLabels]
  )

  return (
    <Card className='min-w-0'>
      <CardHeader className='flex flex-row items-center justify-between'>
        <CardTitle>{t('Daily Calendar')}</CardTitle>
        <div className='flex items-center gap-1'>
          <Button
            variant='ghost'
            size='icon'
            className='size-7'
            aria-label={t('Previous month')}
            onClick={() =>
              onMonthChange(first.subtract(1, 'month').format('YYYY-MM'))
            }
          >
            <ChevronLeft className='size-4' />
          </Button>
          <span className='min-w-[80px] text-center text-sm font-medium'>
            {first.format('YYYY-MM')}
          </span>
          <Button
            variant='ghost'
            size='icon'
            className='size-7'
            aria-label={t('Next month')}
            onClick={() => onMonthChange(first.add(1, 'month').format('YYYY-MM'))}
          >
            <ChevronRight className='size-4' />
          </Button>
        </div>
      </CardHeader>
      <CardContent>
        <div className='grid grid-cols-7 gap-1 text-center text-xs text-muted-foreground'>
          {weekdays.map((w) => (
            <div key={w.key} className='py-1 font-medium'>
              {w.label}
            </div>
          ))}
        </div>
        <div className='mt-1 grid grid-cols-7 gap-1'>
          {cells.map((cell) => {
            const day = cell.day
            if (!day) {
              return (
                <div
                  key={cell.key}
                  className='min-h-[64px] sm:min-h-[92px]'
                />
              )
            }
            const row = dayMap.get(day)
            const profit = row?.profit ?? 0
            const hasData = !!row && (row.requests > 0 || row.revenue !== 0 || row.cost !== 0)
            const positive = profit > 0
            const negative = profit < 0
            const isSelected = day === selectedDay
            const dnum = Number(day.slice(8))
            return (
              <button
                key={day}
                type='button'
                onClick={() => onSelectDay?.(day)}
                className={cn(
                  'flex min-h-[64px] flex-col rounded-lg border border-transparent p-1 text-left transition-colors sm:min-h-[92px] sm:p-1.5',
                  'hover:border-border hover:bg-accent/40',
                  isSelected && 'border-primary/60 bg-primary/5',
                  !hasData && 'bg-muted/30 text-muted-foreground',
                  positive && 'bg-emerald-500/8',
                  negative && 'bg-rose-500/8'
                )}
              >
                <span
                  className={cn(
                    'text-xs font-medium tabular-nums',
                    hasData ? 'text-foreground' : 'text-muted-foreground/60'
                  )}
                >
                  {dnum}
                </span>
                {hasData && row ? (
                  <div className='mt-0.5 flex flex-col gap-0.5 text-[10px] leading-tight sm:text-[11px]'>
                    <span
                      className={cn(
                        'font-semibold tabular-nums',
                        positive && 'text-emerald-600 dark:text-emerald-400',
                        negative && 'text-rose-600 dark:text-rose-400'
                      )}
                    >
                      {positive ? '+' : ''}
                      {formatCurrencyUSD(profit)}
                    </span>
                    <span className='text-muted-foreground tabular-nums hidden sm:inline'>
                      {t('Cost')}: {formatCurrencyUSD(row.cost)}
                    </span>
                    <span className='text-muted-foreground tabular-nums hidden sm:inline'>
                      {percent.format(row.margin)}%
                    </span>
                  </div>
                ) : null}
              </button>
            )
          })}
        </div>
        <div className='text-muted-foreground mt-3 flex flex-wrap items-center gap-3 text-xs'>
          <span className='flex items-center gap-1'>
            <span className='inline-block size-2.5 rounded-sm bg-emerald-500/60' />
            {t('Profit')}
          </span>
          <span className='flex items-center gap-1'>
            <span className='inline-block size-2.5 rounded-sm bg-rose-500/60' />
            {t('Loss')}
          </span>
          <span className='flex items-center gap-1'>
            <span className='inline-block size-2.5 rounded-sm bg-muted' />
            {t('No data')}
          </span>
          <span className='ml-auto'>
            {t('Total Requests')}: {formatNumber(
              days
                .filter((d) => d.day.startsWith(month))
                .reduce((sum, d) => sum + d.requests, 0),
              locale
            )}
          </span>
        </div>
      </CardContent>
    </Card>
  )
}
