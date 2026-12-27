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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  Area,
  AreaChart,
  Bar,
  BarChart,
  CartesianGrid,
  ComposedChart,
  Line,
  XAxis,
  YAxis,
} from 'recharts'

import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  ChartContainer,
  ChartLegend,
  ChartLegendContent,
  ChartTooltip,
  ChartTooltipContent,
  type ChartConfig,
} from '@/components/ui/chart'
import { Checkbox } from '@/components/ui/checkbox'
import { formatCurrencyUSD } from '@/lib/format'

import type { CostCenterDayRow, CostCenterMonthPoint } from '../types'

// Revenue and cost stay pinned to fixed palette colors because the theme
// presets remap --chart-1..5 to greens/teals. Profit uses the normal text
// color (black in the light theme) so it is never tinted green or violet.
const CHART_COLORS = {
  revenue: 'var(--color-blue-500)',
  cost: 'var(--color-amber-500)',
  profit: 'var(--foreground)',
}

export function DailyTrendChart({ days }: { days: CostCenterDayRow[] }) {
  const { t } = useTranslation()
  const [visible, setVisible] = useState({
    revenue: true,
    cost: true,
    profit: true,
  })
  const config = {
    revenue: { label: t('Total Revenue'), color: CHART_COLORS.revenue },
    cost: { label: t('Total Cost'), color: CHART_COLORS.cost },
    profit: { label: t('Net Profit'), color: CHART_COLORS.profit },
  } satisfies ChartConfig

  return (
    <Card className='min-w-0'>
      <CardHeader>
        <CardTitle>{t('Daily Trend')}</CardTitle>
        <CardDescription>
          {t('Revenue, cost and profit by day')}
        </CardDescription>
      </CardHeader>
      <CardContent className='px-2 sm:px-4'>
        <div className='mb-2 flex flex-wrap gap-x-4 gap-y-2'>
          {(Object.keys(config) as (keyof typeof config)[]).map((key) => (
            <label
              key={key}
              className='flex cursor-pointer items-center gap-2 text-xs'
            >
              <Checkbox
                checked={visible[key]}
                onCheckedChange={(checked) =>
                  setVisible((previous) => ({
                    ...previous,
                    [key]: checked === true,
                  }))
                }
                aria-label={`${t('Show series')} ${config[key].label}`}
              />
              <span>{config[key].label}</span>
            </label>
          ))}
        </div>
        <ChartContainer
          config={config}
          className='aspect-auto h-[300px] w-full'
        >
          <ComposedChart
            data={days}
            margin={{ top: 8, right: 8, left: 0, bottom: 0 }}
          >
            <defs>
              <linearGradient id='cc-revenue' x1='0' y1='0' x2='0' y2='1'>
                <stop
                  offset='5%'
                  stopColor={CHART_COLORS.revenue}
                  stopOpacity={0.28}
                />
                <stop
                  offset='95%'
                  stopColor={CHART_COLORS.revenue}
                  stopOpacity={0.02}
                />
              </linearGradient>
            </defs>
            <CartesianGrid vertical={false} strokeDasharray='4 4' />
            <XAxis
              dataKey='day'
              tickLine={false}
              axisLine={false}
              tickMargin={8}
              minTickGap={28}
              tickFormatter={(value: string) => value.slice(5)}
            />
            <YAxis
              tickLine={false}
              axisLine={false}
              width={64}
              tickFormatter={(value: number) => formatCurrencyUSD(value)}
            />
            <ChartTooltip
              content={
                <ChartTooltipContent
                  labelFormatter={(_, payload) => {
                    const item = payload?.[0]?.payload as
                      | CostCenterDayRow
                      | undefined
                    return item?.day ?? ''
                  }}
                  formatter={(value, name) => (
                    <div className='flex w-full items-center justify-between gap-4'>
                      <span className='text-muted-foreground'>
                        {config[name as keyof typeof config]?.label ?? name}
                      </span>
                      <span className='font-mono font-medium tabular-nums'>
                        {formatCurrencyUSD(Number(value))}
                      </span>
                    </div>
                  )}
                />
              }
            />
            <ChartLegend content={<ChartLegendContent />} />
            {visible.revenue && (
              <Area
                type='monotone'
                dataKey='revenue'
                stroke={CHART_COLORS.revenue}
                strokeWidth={2}
                fill='url(#cc-revenue)'
                dot={false}
                activeDot={{ r: 3 }}
              />
            )}
            {visible.cost && (
              <Line
                type='monotone'
                dataKey='cost'
                stroke={CHART_COLORS.cost}
                strokeWidth={2}
                dot={false}
                activeDot={{ r: 3 }}
              />
            )}
            {visible.profit && (
              <Line
                type='monotone'
                dataKey='profit'
                stroke={CHART_COLORS.profit}
                strokeWidth={2}
                dot={false}
                activeDot={{ r: 3 }}
              />
            )}
          </ComposedChart>
        </ChartContainer>
        <p className='text-muted-foreground mt-1 px-2 text-xs sm:px-0'>
          {t('Peak daily revenue')}:{' '}
          {formatCurrencyUSD(
            days.reduce((max, d) => Math.max(max, d.revenue), 0)
          )}
        </p>
      </CardContent>
    </Card>
  )
}

export function MonthlyBarChart({
  months,
}: {
  months: CostCenterMonthPoint[]
}) {
  const { t } = useTranslation()
  const config = {
    revenue: { label: t('Total Revenue'), color: CHART_COLORS.revenue },
    cost: { label: t('Total Cost'), color: CHART_COLORS.cost },
    profit: { label: t('Net Profit'), color: CHART_COLORS.profit },
  } satisfies ChartConfig
  const data = months.map((m) => ({
    ...m,
    label: m.month,
  }))

  return (
    <Card className='min-w-0'>
      <CardHeader>
        <CardTitle>{t('Monthly Breakdown')}</CardTitle>
        <CardDescription>
          {t('Revenue, cost and profit by month')}
        </CardDescription>
      </CardHeader>
      <CardContent className='px-2 sm:px-4'>
        <ChartContainer
          config={config}
          className='aspect-auto h-[300px] w-full'
        >
          <BarChart
            data={data}
            margin={{ top: 8, right: 8, left: 0, bottom: 0 }}
          >
            <CartesianGrid vertical={false} strokeDasharray='4 4' />
            <XAxis
              dataKey='label'
              tickLine={false}
              axisLine={false}
              tickMargin={8}
            />
            <YAxis
              tickLine={false}
              axisLine={false}
              width={64}
              tickFormatter={(value: number) => formatCurrencyUSD(value)}
            />
            <ChartTooltip
              content={
                <ChartTooltipContent
                  formatter={(value, name) => (
                    <div className='flex w-full items-center justify-between gap-4'>
                      <span className='text-muted-foreground'>
                        {config[name as keyof typeof config]?.label ?? name}
                      </span>
                      <span className='font-mono font-medium tabular-nums'>
                        {formatCurrencyUSD(Number(value))}
                      </span>
                    </div>
                  )}
                />
              }
            />
            <ChartLegend content={<ChartLegendContent />} />
            <Bar
              dataKey='revenue'
              fill={CHART_COLORS.revenue}
              radius={[4, 4, 0, 0]}
              maxBarSize={28}
            />
            <Bar
              dataKey='cost'
              fill={CHART_COLORS.cost}
              radius={[4, 4, 0, 0]}
              maxBarSize={28}
            />
            <Bar
              dataKey='profit'
              fill={CHART_COLORS.profit}
              radius={[4, 4, 0, 0]}
              maxBarSize={28}
            />
          </BarChart>
        </ChartContainer>
      </CardContent>
    </Card>
  )
}

export function DailyAreaChart({ days }: { days: CostCenterDayRow[] }) {
  const { t } = useTranslation()
  const config = {
    revenue: { label: t('Total Revenue'), color: CHART_COLORS.revenue },
    cost: { label: t('Total Cost'), color: CHART_COLORS.cost },
  } satisfies ChartConfig
  return (
    <Card className='min-w-0'>
      <CardHeader>
        <CardTitle>{t('Daily Revenue vs Cost')}</CardTitle>
        <CardDescription>
          {t('Compare revenue against upstream cost')}
        </CardDescription>
      </CardHeader>
      <CardContent className='px-2 sm:px-4'>
        <ChartContainer
          config={config}
          className='aspect-auto h-[260px] w-full'
        >
          <AreaChart
            data={days}
            margin={{ top: 8, right: 8, left: 0, bottom: 0 }}
          >
            <CartesianGrid vertical={false} strokeDasharray='4 4' />
            <XAxis
              dataKey='day'
              tickLine={false}
              axisLine={false}
              tickMargin={8}
              minTickGap={28}
              tickFormatter={(value: string) => value.slice(5)}
            />
            <YAxis
              tickLine={false}
              axisLine={false}
              width={64}
              tickFormatter={(value: number) => formatCurrencyUSD(value)}
            />
            <ChartTooltip content={<ChartTooltipContent />} />
            <ChartLegend content={<ChartLegendContent />} />
            <Area
              type='monotone'
              dataKey='revenue'
              stroke={CHART_COLORS.revenue}
              fill={CHART_COLORS.revenue}
              fillOpacity={0.18}
              strokeWidth={2}
              dot={false}
            />
            <Area
              type='monotone'
              dataKey='cost'
              stroke={CHART_COLORS.cost}
              fill={CHART_COLORS.cost}
              fillOpacity={0.14}
              strokeWidth={2}
              dot={false}
            />
          </AreaChart>
        </ChartContainer>
      </CardContent>
    </Card>
  )
}
