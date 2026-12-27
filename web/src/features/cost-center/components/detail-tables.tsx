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
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Progress } from '@/components/ui/progress'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { toIntlLocale } from '@/i18n/languages'
import { formatCurrencyUSD, formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import type {
  CostCenterDayRow,
  CostCenterMonthPoint,
  CostCenterUserPoint,
} from '../types'

export function UsersTable({
  users,
  title,
  sortBy = 'revenue',
}: {
  users: CostCenterUserPoint[]
  title?: string
  sortBy?: 'revenue' | 'profit'
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const maxRevenue = Math.max(1e-9, ...users.map((u) => Math.max(0, u.revenue)))
  const sorted = useMemo(
    () =>
      [...users].sort((a, b) =>
        sortBy === 'revenue'
          ? b.revenue - a.revenue || b.profit - a.profit
          : b.profit - a.profit || b.revenue - a.revenue
      ),
    [users, sortBy]
  )

  return (
    <Card className='min-w-0'>
      <CardHeader>
        <CardTitle>{title ?? t('User Breakdown')}</CardTitle>
        <CardDescription>
          {sortBy === 'profit'
            ? t('Ranked by gross profit before extra expenses')
            : t('Consumption ranked by total revenue')}
        </CardDescription>
      </CardHeader>
      <CardContent className='overflow-x-auto px-0'>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className='pl-4'>{t('User')}</TableHead>
              <TableHead>{t('Revenue')}</TableHead>
              <TableHead>{t('Cost')}</TableHead>
              <TableHead>{t('Gross profit')}</TableHead>
              <TableHead>{t('Margin')}</TableHead>
              <TableHead className='pr-4 text-right'>{t('Requests')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {sorted.map((u) => (
              <TableRow key={`${u.source}-${u.user_id}`}>
                <TableCell className='max-w-[180px] pl-4'>
                  <div className='truncate font-medium' title={u.username}>
                    {u.username || `user-${u.user_id}`}
                  </div>
                  <div className='text-muted-foreground flex items-center gap-1.5 text-xs'>
                    <span>#{u.user_id}</span>
                    <SourceBadge source={u.source} />
                  </div>
                </TableCell>
                <TableCell className='min-w-[120px]'>
                  <div className='font-medium tabular-nums'>
                    {formatCurrencyUSD(u.revenue)}
                  </div>
                  <Progress
                    value={(u.revenue / maxRevenue) * 100}
                    className='mt-1 h-1.5 w-24'
                  />
                </TableCell>
                <TableCell className='tabular-nums'>
                  {formatCurrencyUSD(u.cost)}
                </TableCell>
                <TableCell
                  className={cn(
                    'font-medium tabular-nums',
                    u.profit >= 0
                      ? 'text-foreground'
                      : 'text-rose-600 dark:text-rose-400'
                  )}
                >
                  {formatCurrencyUSD(u.profit)}
                </TableCell>
                <TableCell className='tabular-nums'>
                  {formatNumber(u.margin, locale)}%
                </TableCell>
                <TableCell className='pr-4 text-right tabular-nums'>
                  {formatNumber(u.requests, locale)}
                </TableCell>
              </TableRow>
            ))}
            {sorted.length === 0 && (
              <TableRow>
                <TableCell
                  colSpan={6}
                  className='text-muted-foreground py-8 text-center'
                >
                  {t('No data for this period')}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </CardContent>
    </Card>
  )
}

export function MonthlyTable({ months }: { months: CostCenterMonthPoint[] }) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const rows = [...months].reverse()
  return (
    <Card className='min-w-0'>
      <CardHeader>
        <CardTitle>{t('Monthly Statistics')}</CardTitle>
        <CardDescription>
          {t('Monthly summary for the selected period')}
        </CardDescription>
      </CardHeader>
      <CardContent className='overflow-x-auto px-0'>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className='pl-4'>{t('Month')}</TableHead>
              <TableHead>{t('Revenue')}</TableHead>
              <TableHead>{t('Cost')}</TableHead>
              <TableHead>{t('Extra expenses')}</TableHead>
              <TableHead>{t('Net Profit')}</TableHead>
              <TableHead>{t('Margin')}</TableHead>
              <TableHead>{t('Active Days')}</TableHead>
              <TableHead className='pr-4 text-right'>{t('Requests')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((m) => (
              <TableRow key={m.month}>
                <TableCell className='pl-4 font-medium'>{m.month}</TableCell>
                <TableCell className='tabular-nums'>
                  {formatCurrencyUSD(m.revenue)}
                </TableCell>
                <TableCell className='tabular-nums'>
                  {formatCurrencyUSD(m.cost)}
                </TableCell>
                <TableCell className='tabular-nums'>
                  {formatCurrencyUSD(m.expenses)}
                </TableCell>
                <TableCell
                  className={cn(
                    'font-medium tabular-nums',
                    m.profit >= 0
                      ? 'text-foreground'
                      : 'text-rose-600 dark:text-rose-400'
                  )}
                >
                  {formatCurrencyUSD(m.profit)}
                </TableCell>
                <TableCell className='tabular-nums'>
                  {formatNumber(m.margin, locale)}%
                </TableCell>
                <TableCell className='tabular-nums'>
                  {formatNumber(m.days, locale)}
                </TableCell>
                <TableCell className='pr-4 text-right tabular-nums'>
                  {formatNumber(m.requests, locale)}
                </TableCell>
              </TableRow>
            ))}
            {rows.length === 0 && (
              <TableRow>
                <TableCell
                  colSpan={8}
                  className='text-muted-foreground py-8 text-center'
                >
                  {t('No data')}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </CardContent>
    </Card>
  )
}

function SourceBadge({ source }: { source: string }) {
  return (
    <Badge variant='outline' className='h-4 px-1 text-[10px] font-normal'>
      {source}
    </Badge>
  )
}

export function DayDetailCard({ day }: { day: CostCenterDayRow | undefined }) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  if (!day) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>{t('Day Detail')}</CardTitle>
        </CardHeader>
        <CardContent>
          <p className='text-muted-foreground text-sm'>
            {t('Select a day in the calendar to view its detail')}
          </p>
        </CardContent>
      </Card>
    )
  }
  return (
    <Card>
      <CardHeader>
        <CardTitle>
          {t('Day Detail')} · {day.day}
        </CardTitle>
        <CardDescription>
          {t('Revenue')}: {formatCurrencyUSD(day.revenue)} · {t('Cost')}:{' '}
          {formatCurrencyUSD(day.cost)} · {t('Gross profit')}:{' '}
          {formatCurrencyUSD(day.gross_profit)} · {t('Extra expenses')}:{' '}
          {formatCurrencyUSD(day.expenses)} · {t('Net profit')}:{' '}
          {formatCurrencyUSD(day.profit)} · {t('Margin')}:{' '}
          {formatNumber(day.margin, locale)}% · {t('Requests')}:{' '}
          {formatNumber(day.requests, locale)}
        </CardDescription>
      </CardHeader>
      <CardContent className='px-0'>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className='pl-4'>{t('Source')}</TableHead>
              <TableHead>{t('Revenue')}</TableHead>
              <TableHead>{t('Cost')}</TableHead>
              <TableHead>{t('Gross profit')}</TableHead>
              <TableHead className='pr-4 text-right'>{t('Requests')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {day.sources.map((s) => (
              <TableRow key={s.source}>
                <TableCell className='pl-4'>
                  <SourceBadge source={s.source} />
                </TableCell>
                <TableCell className='tabular-nums'>
                  {formatCurrencyUSD(s.revenue)}
                </TableCell>
                <TableCell className='tabular-nums'>
                  {formatCurrencyUSD(s.cost)}
                </TableCell>
                <TableCell className='tabular-nums'>
                  {formatCurrencyUSD(s.profit)}
                </TableCell>
                <TableCell className='pr-4 text-right tabular-nums'>
                  {formatNumber(s.requests, locale)}
                </TableCell>
              </TableRow>
            ))}
            {day.sources.length === 0 && (
              <TableRow>
                <TableCell
                  colSpan={5}
                  className='text-muted-foreground py-6 text-center'
                >
                  {t('No data')}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </CardContent>
    </Card>
  )
}
