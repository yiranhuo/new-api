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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CalendarDays, LineChart, RefreshCw, Table2 } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import dayjs from '@/lib/dayjs'
import { cn } from '@/lib/utils'

import {
  createCostCenterExpense,
  deleteCostCenterExpense,
  getCostCenterOverview,
} from './api'
import { CalendarView, type CalendarMode } from './components/calendar-view'
import {
  DayDetailCard,
  MonthlyTable,
  UsersTable,
} from './components/detail-tables'
import { ExpenseManager } from './components/expense-manager'
import { SummaryCards } from './components/summary-cards'
import {
  DailyAreaChart,
  DailyTrendChart,
  MonthlyBarChart,
} from './components/trend-charts'

type RangePreset =
  | 'today'
  | 'yesterday'
  | 'week'
  | 'month'
  | 'lastMonth'
  | 'year'
  | 'all'
  | 'custom'

const SKELETON_CARDS = ['sk-card-1', 'sk-card-2', 'sk-card-3', 'sk-card-4']
const HISTORY_START = '2026-09-01'

function rangeForPreset(preset: RangePreset): { start: string; end: string } {
  const now = dayjs()
  const today = now.format('YYYY-MM-DD')
  const monday = now.subtract((now.day() + 6) % 7, 'day')
  switch (preset) {
    case 'today':
      return { start: today, end: today }
    case 'yesterday': {
      const yesterday = now.subtract(1, 'day').format('YYYY-MM-DD')
      return { start: yesterday, end: yesterday }
    }
    case 'week':
      return { start: monday.format('YYYY-MM-DD'), end: today }
    case 'month':
      return { start: now.startOf('month').format('YYYY-MM-DD'), end: today }
    case 'lastMonth': {
      const previous = now.subtract(1, 'month')
      return {
        start: previous.startOf('month').format('YYYY-MM-DD'),
        end: previous.endOf('month').format('YYYY-MM-DD'),
      }
    }
    case 'year':
      return { start: now.startOf('year').format('YYYY-MM-DD'), end: today }
    case 'all':
      return { start: HISTORY_START, end: today }
    case 'custom':
    default:
      return { start: today, end: today }
  }
}

export function CostCenter() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [preset, setPreset] = useState<RangePreset>('all')
  const [range, setRange] = useState<{ start: string; end: string }>(() =>
    rangeForPreset('all')
  )
  const [draftStart, setDraftStart] = useState(range.start)
  const [draftEnd, setDraftEnd] = useState(range.end)
  const [calendarMonth, setCalendarMonth] = useState(() =>
    dayjs().format('YYYY-MM')
  )
  const [calendarMode, setCalendarMode] = useState<CalendarMode>('month')
  const [selectedDay, setSelectedDay] = useState(() =>
    dayjs().format('YYYY-MM-DD')
  )

  useEffect(() => {
    setDraftStart(range.start)
    setDraftEnd(range.end)
  }, [range.start, range.end])

  const query = useQuery({
    queryKey: [
      'cost-center',
      'overview',
      range.start,
      range.end,
      selectedDay,
      preset === 'all',
    ],
    queryFn: () =>
      getCostCenterOverview({
        ...range,
        all: preset === 'all',
        user_day: selectedDay,
      }),
    refetchInterval: 60_000,
    placeholderData: (previous) => previous,
  })

  const createExpense = useMutation({
    mutationFn: createCostCenterExpense,
    onSuccess: async () => {
      toast.success(t('Expense added'))
      await queryClient.invalidateQueries({ queryKey: ['cost-center'] })
    },
    onError: (error) => toast.error(error.message),
  })
  const removeExpense = useMutation({
    mutationFn: deleteCostCenterExpense,
    onSuccess: async () => {
      toast.success(t('Expense deleted'))
      await queryClient.invalidateQueries({ queryKey: ['cost-center'] })
    },
    onError: (error) => toast.error(error.message),
  })

  const data = query.data
  const allTimeStart = data?.start
  const visibleStart =
    preset === 'all' && allTimeStart ? allTimeStart : range.start
  useEffect(() => {
    if (preset === 'all' && allTimeStart) setDraftStart(allTimeStart)
  }, [preset, allTimeStart])
  const selectedRow = useMemo(
    () => data?.days.find((day) => day.day === selectedDay),
    [data, selectedDay]
  )
  const selectedDayUsers =
    data?.selected_day === selectedDay ? data.selected_day_users : []

  const applyPreset = (next: RangePreset) => {
    const nextRange = rangeForPreset(next)
    setPreset(next)
    setRange(nextRange)
    setDraftStart(nextRange.start)
    setDraftEnd(nextRange.end)
    setCalendarMonth(nextRange.end.slice(0, 7))
    setSelectedDay(nextRange.end)
  }

  const applyCustomRange = () => {
    if (!draftStart || !draftEnd) return
    const nextRange =
      draftStart <= draftEnd
        ? { start: draftStart, end: draftEnd }
        : { start: draftEnd, end: draftStart }
    setPreset('custom')
    setRange(nextRange)
    setCalendarMonth(nextRange.end.slice(0, 7))
    setSelectedDay(nextRange.end)
  }

  const handleCalendarModeChange = (nextMode: CalendarMode) => {
    setCalendarMode(nextMode)
    const selected = dayjs(selectedDay)
    const mondayOffset = (selected.day() + 6) % 7
    let requiredStart = `${calendarMonth}-01`
    let requiredEnd = dayjs(`${calendarMonth}-01`)
      .endOf('month')
      .format('YYYY-MM-DD')
    if (nextMode === 'year') {
      requiredStart = `${selected.format('YYYY')}-01-01`
      requiredEnd = `${selected.format('YYYY')}-12-31`
    } else if (nextMode === 'week') {
      requiredStart = selected
        .subtract(mondayOffset, 'day')
        .format('YYYY-MM-DD')
      requiredEnd = selected.add(6 - mondayOffset, 'day').format('YYYY-MM-DD')
    }
    if (requiredStart < range.start || requiredEnd > range.end) {
      setPreset('custom')
      setRange((previous) => ({
        start: requiredStart < previous.start ? requiredStart : previous.start,
        end: requiredEnd > previous.end ? requiredEnd : previous.end,
      }))
    }
  }

  const handleCalendarMonthChange = (nextMonth: string) => {
    setCalendarMonth(nextMonth)
    const yearStart = `${nextMonth.slice(0, 4)}-01-01`
    const yearEnd = `${nextMonth.slice(0, 4)}-12-31`
    const monthStart = `${nextMonth}-01`
    const monthEnd = dayjs(monthStart).endOf('month').format('YYYY-MM-DD')
    const nextRange =
      calendarMode === 'year'
        ? { start: yearStart, end: yearEnd }
        : { start: monthStart, end: monthEnd }
    if (nextRange.start < range.start || nextRange.end > range.end) {
      setPreset('custom')
      setRange((previous) => ({
        start:
          nextRange.start < previous.start ? nextRange.start : previous.start,
        end: nextRange.end > previous.end ? nextRange.end : previous.end,
      }))
    }
  }

  const handleSelectDay = (day: string) => {
    setSelectedDay(day)
    setCalendarMonth(day.slice(0, 7))
    const selected = dayjs(day)
    const weekStart = selected
      .subtract((selected.day() + 6) % 7, 'day')
      .format('YYYY-MM-DD')
    const weekEnd = selected
      .add(7 - ((selected.day() + 6) % 7) - 1, 'day')
      .format('YYYY-MM-DD')
    const requiredStart = calendarMode === 'week' ? weekStart : day
    const requiredEnd = calendarMode === 'week' ? weekEnd : day
    if (requiredStart < range.start || requiredEnd > range.end) {
      setPreset('custom')
      setRange((previous) => ({
        start: requiredStart < previous.start ? requiredStart : previous.start,
        end: requiredEnd > previous.end ? requiredEnd : previous.end,
      }))
    }
  }

  const isInitialLoading = query.isLoading && !data
  const lastSyncText = data?.meta.last_sync_at
    ? dayjs.unix(data.meta.last_sync_at).format('YYYY-MM-DD HH:mm:ss')
    : '-'

  return (
    <div className='mx-auto flex min-h-0 w-full max-w-[1400px] flex-1 flex-col gap-4 overflow-y-auto p-3 sm:p-4'>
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

      <div className='flex flex-col gap-2'>
        <div className='flex flex-wrap items-center gap-1.5'>
          {(
            [
              ['today', t('Today')],
              ['yesterday', t('Yesterday')],
              ['week', t('This week')],
              ['month', t('This month')],
              ['lastMonth', t('Last month')],
              ['year', t('This year')],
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
          <span className='text-muted-foreground ml-auto text-xs tabular-nums'>
            {visibleStart} ~ {range.end}
          </span>
        </div>
        <div className='flex flex-wrap items-end gap-2'>
          <label className='grid gap-1 text-xs'>
            <span className='text-muted-foreground'>{t('Start date')}</span>
            <Input
              type='date'
              value={draftStart}
              onChange={(event) => setDraftStart(event.target.value)}
              className='h-8 w-40'
            />
          </label>
          <label className='grid gap-1 text-xs'>
            <span className='text-muted-foreground'>{t('End date')}</span>
            <Input
              type='date'
              value={draftEnd}
              onChange={(event) => setDraftEnd(event.target.value)}
              className='h-8 w-40'
            />
          </label>
          <Button
            size='sm'
            variant={preset === 'custom' ? 'default' : 'outline'}
            onClick={applyCustomRange}
          >
            {t('Apply range')}
          </Button>
        </div>
      </div>

      {isInitialLoading && (
        <div className='flex flex-col gap-3'>
          <div className='grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-5'>
            {SKELETON_CARDS.map((key) => (
              <Skeleton key={key} className='h-[104px] rounded-xl' />
            ))}
          </div>
          <Skeleton className='h-[340px] rounded-xl' />
        </div>
      )}
      {query.isError && !isInitialLoading && (
        <Card>
          <CardHeader>
            <CardTitle>{t('Failed to load cost center data')}</CardTitle>
            <CardDescription>
              {(query.error as Error)?.message || t('Please try again later')}
            </CardDescription>
          </CardHeader>
        </Card>
      )}
      {data && !isInitialLoading && (
        <>
          {data.meta.last_error && (
            <Card className='border border-rose-500/40 bg-rose-500/5'>
              <CardContent className='text-sm text-rose-600 dark:text-rose-400'>
                {t('Last sync error')}: {data.meta.last_error}
              </CardContent>
            </Card>
          )}
          <SummaryCards totals={data.totals} />
          <ExpenseManager
            expenses={data.expenses}
            selectedDay={selectedDay}
            onCreate={async (expense) => {
              await createExpense.mutateAsync(expense)
            }}
            onDelete={async (id) => {
              await removeExpense.mutateAsync(id)
            }}
          />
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
              <div className='grid grid-cols-1 gap-3 xl:grid-cols-2'>
                <UsersTable
                  users={selectedDayUsers}
                  title={t('Daily consumption ranking')}
                  sortBy='revenue'
                />
                <UsersTable
                  users={selectedDayUsers}
                  title={t('Daily gross profit ranking')}
                  sortBy='profit'
                />
              </div>
            </TabsContent>
            <TabsContent value='calendar' className='flex flex-col gap-3'>
              <div className='grid grid-cols-1 gap-3 xl:grid-cols-[minmax(0,1fr)_340px]'>
                <div className='min-w-0'>
                  <CalendarView
                    days={data.days}
                    month={calendarMonth}
                    mode={calendarMode}
                    onModeChange={handleCalendarModeChange}
                    onMonthChange={handleCalendarMonthChange}
                    selectedDay={selectedDay}
                    onSelectDay={handleSelectDay}
                  />
                </div>
                <div className='flex flex-col gap-3'>
                  <DayDetailCard day={selectedRow} />
                  <Card>
                    <CardHeader>
                      <CardTitle className='text-sm'>
                        {t('Data sources')}
                      </CardTitle>
                    </CardHeader>
                    <CardContent className='flex flex-col gap-2 text-xs'>
                      {data.meta.sources.map((source) => (
                        <div
                          key={source.source}
                          className='flex items-center justify-between gap-2'
                        >
                          <Badge variant='outline'>{source.source}</Badge>
                          <span className='text-muted-foreground tabular-nums'>
                            {source.first_day && source.last_day
                              ? `${source.first_day} ~ ${source.last_day} · ${source.users} ${t('users')}`
                              : t('No data')}
                          </span>
                        </div>
                      ))}
                      <p className='text-muted-foreground mt-1'>
                        {t(
                          'Ikun2api totals are frozen from September 1 through December 14, 2026. User-level detail starts September 23.'
                        )}
                      </p>
                    </CardContent>
                  </Card>
                </div>
              </div>
              {selectedDay &&
                selectedDay < data.meta.legacy_user_detail_start && (
                  <p className='text-muted-foreground text-sm'>
                    {t(
                      'Ikun2api has daily totals for this date, but no user-level detail before September 23, 2026.'
                    )}
                  </p>
                )}
              <div className='grid grid-cols-1 gap-3 xl:grid-cols-2'>
                <UsersTable
                  users={selectedDayUsers}
                  title={t('Daily consumption ranking')}
                  sortBy='revenue'
                />
                <UsersTable
                  users={selectedDayUsers}
                  title={t('Daily gross profit ranking')}
                  sortBy='profit'
                />
              </div>
            </TabsContent>
            <TabsContent value='users'>
              <UsersTable users={data.users} />
            </TabsContent>
            <TabsContent value='monthly'>
              <MonthlyTable months={data.monthly} />
            </TabsContent>
          </Tabs>
          <p className='text-muted-foreground text-xs'>
            {t('Amounts are shown in USD')}
          </p>
        </>
      )}
    </div>
  )
}
