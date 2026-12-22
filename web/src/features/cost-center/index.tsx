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
import { useQuery } from '@tanstack/react-query'
import { CalendarDays, LineChart, RefreshCw, Table2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import dayjs from '@/lib/dayjs'
import { cn } from '@/lib/utils'

import { getCostCenterOverview } from './api'
import { CalendarView } from './components/calendar-view'
import {
  DayDetailCard,
  MonthlyTable,
  UsersTable,
} from './components/detail-tables'
import { SummaryCards } from './components/summary-cards'
import { DailyAreaChart, DailyTrendChart, MonthlyBarChart } from './components/trend-charts'

type RangePreset = '7d' | '30d' | 'month' | 'lastMonth' | 'all' | 'custom'

const SKELETON_CARDS = ['sk-card-1', 'sk-card-2', 'sk-card-3', 'sk-card-4']

function rangeForPreset(preset: RangePreset): { start: string; end: string } {
  const now = dayjs()
  switch (preset) {
    case '7d':
      return {
        start: now.subtract(6, 'day').format('YYYY-MM-DD'),
        end: now.format('YYYY-MM-DD'),
      }
    case '30d':
      return {
        start: now.subtract(29, 'day').format('YYYY-MM-DD'),
        end: now.format('YYYY-MM-DD'),
      }
    case 'month':
      return {
        start: now.startOf('month').format('YYYY-MM-DD'),
        end: now.format('YYYY-MM-DD'),
      }
    case 'lastMonth': {
      const prev = now.subtract(1, 'month')
      return {
        start: prev.startOf('month').format('YYYY-MM-DD'),
        end: prev.endOf('month').format('YYYY-MM-DD'),
      }
    }
    case 'all':
    default:
      return { start: '2026-09-01', end: now.format('YYYY-MM-DD') }
  }
}

export function CostCenter() {
  const { t } = useTranslation()
  const [preset, setPreset] = useState<RangePreset>('30d')
  const [range, setRange] = useState<{ start: string; end: string }>(() =>
    rangeForPreset('30d')
  )
  const [calendarMonth, setCalendarMonth] = useState(() =>
    dayjs().format('YYYY-MM')
  )
  const [selectedDay, setSelectedDay] = useState<string | undefined>(undefined)

  const query = useQuery({
    queryKey: ['cost-center', 'overview', range.start, range.end],
    queryFn: () => getCostCenterOverview(range),
    placeholderData: (prev) => prev,
  })

  const data = query.data
  const selectedRow = useMemo(
    () => data?.days.find((d) => d.day === selectedDay),
    [data, selectedDay]
  )

  const applyPreset = (next: RangePreset) => {
    const nextRange = rangeForPreset(next)
    setPreset(next)
    setRange(nextRange)
    // Keep the calendar on a month that the freshly loaded range covers.
    setCalendarMonth(nextRange.end.slice(0, 7))
    setSelectedDay(undefined)
  }

  // Browsing to a month outside the loaded range extends the range to include
  // it, so the calendar is never a grid of empty cells for history we hold.
  const handleCalendarMonthChange = (nextMonth: string) => {
    setCalendarMonth(nextMonth)
    const monthStart = `${nextMonth}-01`
    const monthEnd = dayjs(monthStart).endOf('month').format('YYYY-MM-DD')
    if (monthStart < range.start || monthEnd > range.end) {
      setPreset('custom')
      setRange((prev) => ({
        start: monthStart < prev.start ? monthStart : prev.start,
        end: monthEnd > prev.end ? monthEnd : prev.end,
      }))
    }
  }

  const isInitialLoading = query.isLoading && !data
  const isError = query.isError

  const lastSyncText = data?.meta.last_sync_at
    ? dayjs.unix(data.meta.last_sync_at).format('YYYY-MM-DD HH:mm:ss')
    : '-'

  return (
    <div className='mx-auto flex w-full max-w-[1400px] flex-col gap-4 p-3 sm:p-4'>
      <header className='flex flex-wrap items-start justify-between gap-3'>
        <div>
          <h1 className='text-2xl font-semibold tracking-tight'>
            {t('Cost Center')}
          </h1>
          <p className='text-muted-foreground mt-1 text-sm'>
            {t('Revenue, upstream cost and profit statistics')}
          </p>
        </div>
        <div className='flex items-center gap-2'>
          <Badge variant='secondary' className='h-7 gap-1 pr-2 font-normal'>
            <span
              className={cn(
                'size-2 rounded-full',
                query.isError ? 'bg-rose-500' : 'bg-emerald-500'
              )}
            />
            {t('Last synced')}: {lastSyncText}
          </Badge>
          <Button
            variant='outline'
            size='sm'
            className='h-7'
            onClick={() => void query.refetch()}
            disabled={query.isFetching}
          >
            <RefreshCw
              className={cn('size-3.5', query.isFetching && 'animate-spin')}
            />
            {t('Refresh')}
          </Button>
        </div>
      </header>

      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex flex-wrap gap-1.5'>
          {(
            [
              ['7d', t('Last 7 days')],
              ['30d', t('Last 30 days')],
              ['month', t('This month')],
              ['lastMonth', t('Last month')],
              ['all', t('All time')],
            ] as [RangePreset, string][]
          ).map(([key, label]) => (
            <Button
              key={key}
              size='sm'
              variant={preset === key ? 'default' : 'secondary'}
              className='h-7 px-2.5 text-xs'
              onClick={() => applyPreset(key)}
            >
              {label}
            </Button>
          ))}
        </div>
        <span className='text-muted-foreground text-xs tabular-nums'>
          {range.start} ~ {range.end}
        </span>
      </div>

      {isInitialLoading ? (
        <div className='flex flex-col gap-3'>
          <div className='grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-4'>
            {SKELETON_CARDS.map((k) => (
              <Skeleton key={k} className='h-[104px] rounded-xl' />
            ))}
          </div>
          <Skeleton className='h-[340px] rounded-xl' />
        </div>
      ) : null}
      {isError && !isInitialLoading ? (
        <Card>
          <CardHeader>
            <CardTitle>{t('Failed to load cost center data')}</CardTitle>
            <CardDescription>
              {(query.error as Error)?.message || t('Please try again later')}
            </CardDescription>
          </CardHeader>
        </Card>
      ) : null}
      {data && !isInitialLoading ? (
        <>
          {data.meta.last_error ? (
            <Card className='border border-rose-500/40 bg-rose-500/5'>
              <CardContent className='text-sm text-rose-600 dark:text-rose-400'>
                {t('Last sync error')}: {data.meta.last_error}
              </CardContent>
            </Card>
          ) : null}

          <SummaryCards totals={data.totals} />

          <Tabs defaultValue='overview' className='gap-3'>
            <TabsList className='w-full sm:w-auto'>
              <TabsTrigger value='overview'>
                <LineChart className='size-3.5' /> {t('Trends')}
              </TabsTrigger>
              <TabsTrigger value='calendar'>
                <CalendarDays className='size-3.5' /> {t('Calendar')}
              </TabsTrigger>
              <TabsTrigger value='users'>
                <Table2 className='size-3.5' /> {t('Users')}
              </TabsTrigger>
              <TabsTrigger value='monthly'>
                <Table2 className='size-3.5' /> {t('Monthly')}
              </TabsTrigger>
            </TabsList>

            <TabsContent value='overview' className='flex flex-col gap-3'>
              <DailyTrendChart days={data.days} />
              <div className='grid grid-cols-1 gap-3 xl:grid-cols-2'>
                <MonthlyBarChart months={data.monthly} />
                <DailyAreaChart days={data.days} />
              </div>
              <DayDetailCard day={selectedRow} />
            </TabsContent>

            <TabsContent value='calendar' className='flex flex-col gap-3'>
              <div className='grid grid-cols-1 gap-3 xl:grid-cols-[minmax(0,1fr)_340px]'>
                <div className='min-w-0'>
                  <CalendarView
                    days={data.days}
                    month={calendarMonth}
                    onMonthChange={handleCalendarMonthChange}
                    selectedDay={selectedDay}
                    onSelectDay={(day) => setSelectedDay(day)}
                  />
                </div>
                <div className='flex flex-col gap-3'>
                  <DayDetailCard
                    day={(() => {
                      const row = data.days.find((d) => d.day === selectedDay)
                      if (row) return row
                      // Fall back to the selected calendar month's aggregate before a day is picked.
                      const monthRows = data.days.filter((d) =>
                        d.day.startsWith(calendarMonth)
                      )
                      if (monthRows.length === 0) return undefined
                      const revenue = monthRows.reduce((s, d) => s + d.revenue, 0)
                      const cost = monthRows.reduce((s, d) => s + d.cost, 0)
                      const requests = monthRows.reduce((s, d) => s + d.requests, 0)
                      return {
                        day: calendarMonth,
                        revenue,
                        cost,
                        profit: revenue - cost,
                        margin: revenue > 0 ? ((revenue - cost) / revenue) * 100 : 0,
                        requests,
                        sources: [],
                      }
                    })()}
                  />
                  <Card>
                    <CardHeader>
                      <CardTitle className='text-sm'>
                        {t('Data sources')}
                      </CardTitle>
                    </CardHeader>
                    <CardContent className='flex flex-col gap-2 text-xs'>
                      {data.meta.sources.map((s) => (
                        <div
                          key={s.source}
                          className='flex items-center justify-between gap-2'
                        >
                          <Badge variant='outline'>{s.source}</Badge>
                          <span className='text-muted-foreground tabular-nums'>
                            {s.first_day && s.last_day
                              ? `${s.first_day} ~ ${s.last_day} · ${s.users} ${t('users')}`
                              : t('No data')}
                          </span>
                        </div>
                      ))}
                    </CardContent>
                  </Card>
                </div>
              </div>
            </TabsContent>

            <TabsContent value='users'>
              <UsersTable users={data.users} />
            </TabsContent>

            <TabsContent value='monthly' className='flex flex-col gap-3'>
              <MonthlyTable months={data.monthly} />
            </TabsContent>
          </Tabs>
          <p className='text-muted-foreground text-xs'>
            {t('Amounts are shown in USD')}
          </p>
        </>
      ) : null}
    </div>
  )
}
