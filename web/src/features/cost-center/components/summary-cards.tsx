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
import { Coins, Receipt, TrendingUp, Wallet } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Card, CardContent } from '@/components/ui/card'
import { toIntlLocale } from '@/i18n/languages'
import { formatCurrencyUSD, formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import type { CostCenterTotals } from '../types'

interface SummaryCardsProps {
  totals: CostCenterTotals
}

const percentFormatter = (locale: string | undefined) =>
  new Intl.NumberFormat(locale, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  })

export function SummaryCards({ totals }: SummaryCardsProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const percent = percentFormatter(locale)
  const profitPositive = totals.profit >= 0

  const cards = [
    {
      key: 'revenue',
      label: t('Total Revenue'),
      value: formatCurrencyUSD(totals.revenue),
      hint: `${t('Total Requests')}: ${formatNumber(totals.requests, locale)}`,
      icon: Wallet,
      accent: 'text-blue-600 dark:text-blue-400',
      bg: 'bg-blue-500/10',
    },
    {
      key: 'cost',
      label: t('Total Cost'),
      value: formatCurrencyUSD(totals.cost),
      hint: t('Upstream purchase cost'),
      icon: Receipt,
      accent: 'text-amber-600 dark:text-amber-400',
      bg: 'bg-amber-500/10',
    },
    {
      key: 'profit',
      label: t('Net Profit'),
      value: formatCurrencyUSD(totals.profit),
      hint: `${t('Gross profit')}: ${formatCurrencyUSD(totals.gross_profit)}`,
      icon: TrendingUp,
      accent: profitPositive
        ? 'text-foreground'
        : 'text-rose-600 dark:text-rose-400',
      bg: profitPositive ? 'bg-foreground/10' : 'bg-rose-500/10',
    },
    {
      key: 'expenses',
      label: t('Extra expenses'),
      value: formatCurrencyUSD(totals.expenses),
      hint: t('Deducted from gross profit'),
      icon: Receipt,
      accent: 'text-amber-600 dark:text-amber-400',
      bg: 'bg-amber-500/10',
    },
    {
      key: 'margin',
      label: t('Profit Margin'),
      value: `${profitPositive ? '' : '-'}${percent.format(Math.abs(totals.margin))}%`,
      hint: `${t('Active Days')}: ${formatNumber(totals.days, locale)}`,
      icon: Coins,
      accent: 'text-foreground',
      bg: 'bg-foreground/10',
    },
  ]

  return (
    <div className='grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-5'>
      {cards.map((card) => (
        <Card key={card.key} size='sm' className='relative'>
          <CardContent className='flex items-start justify-between gap-3 px-4'>
            <div className='min-w-0'>
              <p className='text-muted-foreground text-xs font-medium tracking-wide uppercase'>
                {card.label}
              </p>
              <p
                className={cn(
                  'mt-1.5 truncate text-2xl font-semibold tabular-nums',
                  card.key === 'profit' && card.accent
                )}
              >
                {card.value}
              </p>
              <p className='text-muted-foreground mt-1 truncate text-xs'>
                {card.hint}
              </p>
            </div>
            <span
              className={cn(
                'flex size-9 shrink-0 items-center justify-center rounded-lg',
                card.bg,
                card.accent
              )}
            >
              <card.icon className='size-4.5' />
            </span>
          </CardContent>
        </Card>
      ))}
    </div>
  )
}
