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
import { ChevronLeft, ChevronRight, RefreshCw, Search } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { AdminUserCombobox } from '@/components/admin-user-combobox'
import { Dialog } from '@/components/dialog'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { formatNumber } from '@/lib/format'

import { useAdminBalanceHistory } from '../../hooks/use-admin-balance-history'
import { formatTimestamp } from '../../lib/billing'
import type { BalanceHistoryEntry } from '../../types'

interface BalanceHistoryDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
}

const SOURCE_OPTIONS = [
  { value: 'all', label: 'All Sources' },
  { value: 'admin_add', label: 'Admin Add' },
  { value: 'admin_subtract', label: 'Admin Subtract' },
  { value: 'admin_override', label: 'Admin Override' },
  { value: 'online_topup', label: 'Online Top-up' },
  { value: 'redemption', label: 'Redemption' },
  { value: 'other', label: 'Other' },
]

function getSourceLabel(source: string) {
  switch (source) {
    case 'admin_add':
      return { label: 'Admin Add', variant: 'success' as const }
    case 'admin_subtract':
      return { label: 'Admin Subtract', variant: 'warning' as const }
    case 'admin_override':
      return { label: 'Admin Override', variant: 'info' as const }
    case 'online_topup':
      return { label: 'Online Top-up', variant: 'success' as const }
    case 'redemption':
      return { label: 'Redemption', variant: 'info' as const }
    default:
      return { label: 'Other', variant: 'neutral' as const }
  }
}

export function BalanceHistoryDialog({
  open,
  onOpenChange,
}: BalanceHistoryDialogProps) {
  const { t } = useTranslation()
  const {
    items,
    total,
    summary,
    page,
    pageSize,
    keyword,
    source,
    userFilterText,
    selectedUserId,
    loading,
    handleSearch,
    handleSourceChange,
    handleUserFilterChange,
    handlePageChange,
    handlePageSizeChange,
    refresh,
  } = useAdminBalanceHistory({ enabled: open })

  const totalPages = Math.max(1, Math.ceil(total / pageSize))

  const renderEntry = (entry: BalanceHistoryEntry) => {
    const sourceConfig = getSourceLabel(entry.source)
    const positive = entry.quota_delta >= 0
    return (
      <div key={entry.id} className='rounded-lg border p-3 sm:p-4'>
        <div className='flex items-start justify-between gap-2'>
          <div className='min-w-0 flex-1 space-y-1'>
            <div className='flex min-w-0 flex-wrap items-center gap-2'>
              <StatusBadge
                label={t(sourceConfig.label)}
                variant={sourceConfig.variant}
                size='sm'
              />
              <StatusBadge
                label={
                  entry.username
                    ? `${entry.username} (#${entry.user_id})`
                    : `${t('User ID')}: ${entry.user_id}`
                }
                variant='neutral'
                size='sm'
                copyText={entry.username || String(entry.user_id)}
              />
              <span className='text-muted-foreground text-xs'>
                {formatTimestamp(entry.created_at)}
              </span>
            </div>
            {(entry.trade_no || entry.content) && (
              <div className='text-muted-foreground truncate text-xs'>
                {entry.trade_no ? (
                  <code className='font-mono'>{entry.trade_no}</code>
                ) : null}
                {entry.trade_no && entry.content ? ' · ' : null}
                {entry.content ? (
                  <span className='wrap-anywhere'>{entry.content}</span>
                ) : null}
              </div>
            )}
          </div>
          <div className='text-right'>
            <div
              className={
                positive
                  ? 'text-sm font-semibold text-emerald-600 dark:text-emerald-400'
                  : 'text-sm font-semibold text-red-600 dark:text-red-400'
              }
            >
              {positive ? '+' : '-'}
              {formatNumber(Math.abs(entry.quota_delta))}
            </div>
            <div className='text-muted-foreground text-[11px]'>
              {t('Quota')}
            </div>
          </div>
        </div>

        <div className='mt-3 grid grid-cols-2 gap-3 sm:grid-cols-4 sm:gap-4'>
          <div className='space-y-1'>
            <div className='text-muted-foreground text-xs'>
              {t('Balance Before')}
            </div>
            <div className='text-sm font-medium'>
              {entry.balance_before != null
                ? formatNumber(entry.balance_before)
                : '-'}
            </div>
          </div>
          <div className='space-y-1'>
            <div className='text-muted-foreground text-xs'>
              {t('Balance After')}
            </div>
            <div className='text-sm font-medium'>
              {entry.balance_after != null
                ? formatNumber(entry.balance_after)
                : '-'}
            </div>
          </div>
          <div className='space-y-1'>
            <div className='text-muted-foreground text-xs'>{t('Operator')}</div>
            <div className='text-sm font-medium'>
              {entry.operator_username || '-'}
            </div>
          </div>
          <div className='space-y-1'>
            <div className='text-muted-foreground text-xs'>
              {t('Payment Method')}
            </div>
            <div className='text-sm font-medium'>
              {entry.money != null && entry.money > 0
                ? `${formatNumber(entry.money)}`
                : entry.payment_method || '-'}
            </div>
          </div>
        </div>
      </div>
    )
  }

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('Balance History')}
      description={t(
        'Admin quota adjustments, online top-ups and redemption codes across all users'
      )}
      contentClassName='flex max-h-(--dialog-available-height) flex-col max-sm:w-screen max-sm:max-w-none max-sm:rounded-none max-sm:p-4 sm:max-w-4xl'
      contentHeight='auto'
      bodyClassName='space-y-3'
    >
      <div className='min-h-0 space-y-3'>
        <div className='flex flex-wrap items-center gap-2'>
          <div className='relative min-w-[180px] flex-1'>
            <Search className='text-muted-foreground absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2' />
            <Input
              placeholder={t('Search by user, order number or note...')}
              value={keyword}
              onChange={(e) => handleSearch(e.target.value)}
              className='h-9 pl-10'
            />
          </div>
          <AdminUserCombobox
            value={userFilterText}
            selectedUserId={selectedUserId}
            onChange={(username, user) =>
              handleUserFilterChange(username, user?.id ?? null)
            }
            placeholder={t('Filter by user...')}
            className='w-full sm:w-52'
            inputClassName='h-9'
          />
          <Select
            items={SOURCE_OPTIONS.map((option) => ({
              value: option.value,
              label: t(option.label),
            }))}
            value={source}
            onValueChange={(value) =>
              value !== null && handleSourceChange(value)
            }
          >
            <SelectTrigger className='h-9 w-[130px] sm:w-40'>
              <SelectValue />
            </SelectTrigger>
            <SelectContent alignItemWithTrigger={false}>
              <SelectGroup>
                {SOURCE_OPTIONS.map((option) => (
                  <SelectItem key={option.value} value={option.value}>
                    {t(option.label)}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
          <Select
            items={[
              { value: '10', label: t('10 / page') },
              { value: '20', label: t('20 / page') },
              { value: '50', label: t('50 / page') },
            ]}
            value={pageSize.toString()}
            onValueChange={(value) =>
              value !== null && handlePageSizeChange(Number.parseInt(value))
            }
          >
            <SelectTrigger className='h-9 w-[92px] sm:w-32'>
              <SelectValue />
            </SelectTrigger>
            <SelectContent alignItemWithTrigger={false}>
              <SelectGroup>
                <SelectItem value='10'>{t('10 / page')}</SelectItem>
                <SelectItem value='20'>{t('20 / page')}</SelectItem>
                <SelectItem value='50'>{t('50 / page')}</SelectItem>
              </SelectGroup>
            </SelectContent>
          </Select>
          <Button
            variant='outline'
            size='sm'
            className='h-9'
            onClick={() => void refresh()}
            disabled={loading}
          >
            <RefreshCw className='h-4 w-4' />
          </Button>
        </div>

        {summary && summary.record_count > 0 && (
          <div className='bg-muted/50 text-muted-foreground flex flex-wrap items-center gap-x-4 gap-y-1 rounded-lg border px-3 py-2 text-xs'>
            <span>
              {t('Records')}:{' '}
              <strong className='text-foreground'>
                {summary.record_count}
              </strong>
            </span>
            <span>
              {t('Total Added')}:{' '}
              <strong className='text-emerald-600 dark:text-emerald-400'>
                {formatNumber(summary.total_added_quota)}
              </strong>
            </span>
            <span>
              {t('Total Subtracted')}:{' '}
              <strong className='text-red-600 dark:text-red-400'>
                {formatNumber(summary.total_subtracted_quota)}
              </strong>
            </span>
            <span>
              {t('Net Recharged')}:{' '}
              <strong className='text-foreground'>
                {formatNumber(summary.net_recharged_quota)}
              </strong>
            </span>
            <span>
              {t('Online Top-up')}:{' '}
              <strong className='text-foreground'>
                {formatNumber(summary.online_topup_money)}
              </strong>
            </span>
          </div>
        )}

        <div className='max-h-[min(52vh,520px)] overflow-y-auto pr-1'>
          {loading && (
            <div className='space-y-3'>
              {['first', 'second', 'third', 'fourth'].map((placeholder) => (
                <div
                  key={placeholder}
                  className='rounded-lg border p-3 sm:p-4'
                >
                  <div className='flex items-start justify-between'>
                    <div className='flex-1 space-y-2'>
                      <Skeleton className='h-4 w-48' />
                      <Skeleton className='h-3 w-32' />
                    </div>
                    <Skeleton className='h-5 w-16' />
                  </div>
                  <div className='mt-3 grid grid-cols-2 gap-3 sm:grid-cols-4 sm:gap-4'>
                    <Skeleton className='h-3 w-full' />
                    <Skeleton className='h-3 w-full' />
                    <Skeleton className='h-3 w-full' />
                    <Skeleton className='h-3 w-full' />
                  </div>
                </div>
              ))}
            </div>
          )}
          {!loading && items.length === 0 && (
            <div className='text-muted-foreground flex min-h-40 flex-col items-center justify-center py-10 text-center'>
              <p className='text-sm font-medium'>
                {t('No balance history found')}
              </p>
              <p className='mt-1 text-xs'>
                {t('Try adjusting your search')}
              </p>
            </div>
          )}
          {!loading && items.length > 0 && (
            <div className='space-y-3'>{items.map(renderEntry)}</div>
          )}
        </div>

        {!loading && items.length > 0 && (
          <div className='flex flex-col items-center gap-3 border-t pt-4 sm:flex-row sm:items-center sm:justify-between'>
            <div className='text-muted-foreground text-xs sm:text-sm'>
              {t('Showing')} {(page - 1) * pageSize + 1}-
              {Math.min(page * pageSize, total)} {t('of')} {total}
            </div>
            <div className='flex items-center gap-2'>
              <Button
                variant='outline'
                size='sm'
                onClick={() => handlePageChange(page - 1)}
                disabled={page <= 1}
                className='h-8 w-8 p-0'
              >
                <ChevronLeft className='h-4 w-4' />
              </Button>
              <div className='text-muted-foreground flex items-center gap-1 text-sm'>
                <span className='font-medium'>{page}</span>
                <span>/</span>
                <span>{totalPages}</span>
              </div>
              <Button
                variant='outline'
                size='sm'
                onClick={() => handlePageChange(page + 1)}
                disabled={page >= totalPages}
                className='h-8 w-8 p-0'
              >
                <ChevronRight className='h-4 w-4' />
              </Button>
            </div>
          </div>
        )}
      </div>
    </Dialog>
  )
}
