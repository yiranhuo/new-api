/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.
*/
import {
  Check,
  ChevronLeft,
  ChevronRight,
  Copy,
  Loader2,
  Search,
} from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { StatusBadge } from '@/components/status-badge'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { getAllLogs } from '@/features/usage-logs/api'
import type { UsageLog } from '@/features/usage-logs/data/schema'
import { describeQuotaLogEntry } from '@/features/usage-logs/lib/quota-log-entry'
import { useBillingHistory } from '@/features/wallet/hooks/use-billing-history'
import { getAdminBalanceHistory, isApiSuccess } from '@/features/wallet/api'
import {
  formatTimestamp,
  getPaymentMethodName,
  getStatusConfig,
} from '@/features/wallet/lib/billing'
import type { BalanceHistorySummary } from '@/features/wallet/types'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { formatCurrencyFromUSD, formatQuotaWithCurrency } from '@/lib/currency'
import {
  formatNumber,
  formatQuota,
  formatTimestampToDate,
} from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'

import { getUser } from '../../api'

export interface UserBillingHistoryTarget {
  id: number
  username: string
  display_name?: string
  quota?: number
  remark?: string
}

interface UserBillingHistoryDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  user: UserBillingHistoryTarget | null
}

export function UserBillingHistoryDialog({
  open,
  onOpenChange,
  user,
}: UserBillingHistoryDialogProps) {
  const { t } = useTranslation()
  const [activeTab, setActiveTab] = useState<'orders' | 'logs'>('orders')
  const [confirmTradeNo, setConfirmTradeNo] = useState<string | null>(null)
  const [profile, setProfile] = useState<UserBillingHistoryTarget | null>(user)
  const [rechargeSummary, setRechargeSummary] =
    useState<BalanceHistorySummary | null>(null)
  const { copyToClipboard, copiedText } = useCopyToClipboard({ notify: false })

  // Online top-up orders (top_ups table)
  const {
    records,
    total,
    summary,
    page,
    pageSize,
    keyword,
    loading,
    completing,
    isAdmin,
    handlePageChange,
    handleSearch,
    handleCompleteOrder,
  } = useBillingHistory({
    initialPageSize: 10,
    fixedUserId: user?.id ?? null,
    enabled: open && Boolean(user?.id),
  })

  // Unified historical recharge summary (admin quota adjustments + online
  // top-ups + redemption codes) so the header reflects real credited quota
  // instead of only successful online orders.
  useEffect(() => {
    if (!open || !user?.id || !isAdmin) {
      setRechargeSummary(null)
      return
    }
    let cancelled = false
    getAdminBalanceHistory(1, 1, { userId: user.id })
      .then((res) => {
        if (!cancelled && isApiSuccess(res) && res.data?.summary) {
          setRechargeSummary(res.data.summary)
        }
      })
      .catch(() => {
        /* ignore summary aggregation failure */
      })
    return () => {
      cancelled = true
    }
  }, [open, isAdmin, user?.id])

  // Top-up & balance adjustment logs (logs table, type = 1)
  const [logItems, setLogItems] = useState<UsageLog[]>([])
  const [logTotal, setLogTotal] = useState(0)
  const [logPage, setLogPage] = useState(1)
  const [logLoading, setLogLoading] = useState(false)

  useEffect(() => {
    setProfile(user)
    setActiveTab('orders')
    setLogPage(1)
    handleSearch('')
    if (!open || !user?.id) return
    if (user.quota != null) return
    let cancelled = false
    getUser(user.id)
      .then((res) => {
        if (!cancelled && res.success && res.data) {
          setProfile({
            id: res.data.id,
            username: res.data.username,
            display_name: res.data.display_name,
            quota: res.data.quota,
            remark: res.data.remark,
          })
        }
      })
      .catch(() => {
        /* ignore profile hydration failure */
      })
    return () => {
      cancelled = true
    }
  }, [handleSearch, open, user])

  const fetchTopupLogs = useCallback(async () => {
    if (!open || activeTab !== 'logs' || !user?.username) return
    setLogLoading(true)
    try {
      const res = await getAllLogs({
        type: 1,
        username: user.username,
        p: logPage,
        page_size: 10,
      })
      if (res.success && res.data) {
        setLogItems((res.data.items as UsageLog[]) || [])
        setLogTotal(res.data.total || 0)
      } else {
        handleServerError(res, t('Failed to load billing history'))
        setLogItems([])
        setLogTotal(0)
      }
    } catch (error) {
      handleServerError(error, t('Failed to load billing history'))
      setLogItems([])
      setLogTotal(0)
    } finally {
      setLogLoading(false)
    }
  }, [activeTab, logPage, open, t, user?.username])

  useEffect(() => {
    void fetchTopupLogs()
  }, [fetchTopupLogs])

  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const logTotalPages = Math.max(1, Math.ceil(logTotal / 10))

  const handleConfirmComplete = async () => {
    if (!confirmTradeNo) return
    const ok = await handleCompleteOrder(confirmTradeNo)
    if (ok) {
      setConfirmTradeNo(null)
    }
  }

  const displayName = profile?.username || user?.username || ''

  return (
    <>
      <Dialog
        open={open}
        onOpenChange={onOpenChange}
        title={t('User Billing History')}
        description={t(
          'View online top-up orders and balance adjustment logs for this user'
        )}
        contentClassName='flex max-h-(--dialog-available-height) flex-col max-sm:w-screen max-sm:max-w-none max-sm:rounded-none max-sm:p-4 sm:max-w-3xl'
        contentHeight='auto'
        bodyClassName='space-y-4'
      >
        {user && (
          <div className='space-y-4'>
            {/* Header Summary Card (ikun2api UserBalanceHistoryModal style) */}
            <div className='bg-muted/50 rounded-xl border p-4'>
              <div className='flex items-center justify-between gap-3'>
                <div className='flex min-w-0 items-center gap-3'>
                  <div className='bg-primary/10 text-primary flex size-10 shrink-0 items-center justify-center rounded-full text-base font-semibold'>
                    {displayName.charAt(0).toUpperCase() || '#'}
                  </div>
                  <div className='min-w-0'>
                    <div className='flex flex-wrap items-center gap-2'>
                      <span className='truncate font-semibold'>
                        {displayName}
                      </span>
                      {profile?.display_name &&
                        profile.display_name !== displayName && (
                          <span className='text-muted-foreground truncate text-xs'>
                            ({profile.display_name})
                          </span>
                        )}
                      <span className='text-muted-foreground font-mono text-xs'>
                        #{user.id}
                      </span>
                    </div>
                    {profile?.remark && (
                      <p className='text-muted-foreground mt-0.5 truncate text-xs'>
                        {t('Remark')}: {profile.remark}
                      </p>
                    )}
                  </div>
                </div>
                <div className='shrink-0 text-right'>
                  <div className='text-muted-foreground text-xs'>
                    {t('Current Balance')}
                  </div>
                  <div className='text-lg font-bold tabular-nums'>
                    {profile?.quota != null ? formatQuota(profile.quota) : '-'}
                  </div>
                </div>
              </div>
              <div className='mt-3 flex flex-wrap items-center justify-between gap-2 border-t pt-2.5 text-xs'>
                <span className='text-muted-foreground'>
                  {t('Completed Orders')}:{' '}
                  <strong className='text-foreground'>
                    {summary?.success_count ?? 0}
                  </strong>
                </span>
                <span className='text-muted-foreground text-right'>
                  {t('Total Recharged')}:{' '}
                  <strong className='font-semibold text-emerald-600 dark:text-emerald-400'>
                    {rechargeSummary
                      ? formatQuotaWithCurrency(
                          rechargeSummary.total_added_quota,
                          {
                            digitsLarge: 2,
                            digitsSmall: 2,
                            abbreviate: false,
                          }
                        )
                      : formatCurrencyFromUSD(summary?.total_amount ?? 0, {
                          digitsLarge: 2,
                          digitsSmall: 2,
                          abbreviate: false,
                        })}
                  </strong>
                  {rechargeSummary &&
                    rechargeSummary.total_added_quota > 0 && (
                      <span className='ml-2 inline-flex flex-wrap gap-x-2'>
                        {rechargeSummary.admin_add_quota > 0 && (
                          <span>
                            {t('Admin Add')}:{' '}
                            {formatQuotaWithCurrency(
                              rechargeSummary.admin_add_quota,
                              {
                                digitsLarge: 2,
                                digitsSmall: 2,
                                abbreviate: false,
                              }
                            )}
                          </span>
                        )}
                        {rechargeSummary.online_topup_quota > 0 && (
                          <span>
                            {t('Online Top-up')}:{' '}
                            {formatQuotaWithCurrency(
                              rechargeSummary.online_topup_quota,
                              {
                                digitsLarge: 2,
                                digitsSmall: 2,
                                abbreviate: false,
                              }
                            )}
                          </span>
                        )}
                        {rechargeSummary.redemption_quota > 0 && (
                          <span>
                            {t('Redemption')}:{' '}
                            {formatQuotaWithCurrency(
                              rechargeSummary.redemption_quota,
                              {
                                digitsLarge: 2,
                                digitsSmall: 2,
                                abbreviate: false,
                              }
                            )}
                          </span>
                        )}
                      </span>
                    )}
                  {summary && summary.total_money > 0 && (
                    <span className='ml-2'>
                      ({t('Payment')}: {formatNumber(summary.total_money)})
                    </span>
                  )}
                </span>
              </div>
            </div>

            <Tabs
              value={activeTab}
              onValueChange={(v) => setActiveTab(v as 'orders' | 'logs')}
            >
              <TabsList>
                <TabsTrigger value='orders'>
                  {t('Online Top-up Orders')} ({total})
                </TabsTrigger>
                <TabsTrigger value='logs'>
                  {t('Quota Top-up Logs')}
                </TabsTrigger>
              </TabsList>

              <TabsContent value='orders' className='mt-3 space-y-3'>
                <div className='relative'>
                  <Search className='text-muted-foreground absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2' />
                  <Input
                    placeholder={t('Search by order number...')}
                    value={keyword}
                    onChange={(e) => handleSearch(e.target.value)}
                    className='h-9 pl-10'
                  />
                </div>

                <div className='max-h-[min(46vh,420px)] space-y-2.5 overflow-y-auto pr-1'>
                  {loading && (
                    <div className='space-y-2.5'>
                      {[1, 2, 3].map((k) => (
                        <div key={k} className='rounded-lg border p-3'>
                          <Skeleton className='h-4 w-48' />
                          <div className='mt-2 grid grid-cols-3 gap-3'>
                            <Skeleton className='h-3 w-full' />
                            <Skeleton className='h-3 w-full' />
                            <Skeleton className='h-3 w-full' />
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                  {!loading && records.length === 0 && (
                    <div className='text-muted-foreground py-10 text-center text-sm'>
                      {t('No billing records found')}
                    </div>
                  )}
                  {!loading &&
                    records.map((record) => {
                      const statusConfig = getStatusConfig(record.status)
                      return (
                        <div
                          key={record.id}
                          className='rounded-lg border p-3 sm:p-3.5'
                        >
                          <div className='flex items-start justify-between gap-2'>
                            <div className='min-w-0 flex-1 space-y-0.5'>
                              <div className='flex items-center gap-1.5'>
                                <code className='truncate font-mono text-xs sm:text-sm'>
                                  {record.trade_no}
                                </code>
                                <Button
                                  variant='ghost'
                                  size='sm'
                                  className='h-5 w-5 p-0'
                                  onClick={() =>
                                    copyToClipboard(record.trade_no)
                                  }
                                >
                                  {copiedText === record.trade_no ? (
                                    <Check className='h-3 w-3' />
                                  ) : (
                                    <Copy className='h-3 w-3' />
                                  )}
                                </Button>
                              </div>
                              <div className='text-muted-foreground text-xs'>
                                {formatTimestamp(record.create_time)}
                              </div>
                            </div>
                            <StatusBadge
                              label={t(statusConfig.label)}
                              variant={statusConfig.variant}
                              showDot
                              copyable={false}
                            />
                          </div>
                          <div className='mt-2.5 grid grid-cols-3 gap-3 text-sm'>
                            <div>
                              <Label className='text-muted-foreground text-[11px]'>
                                {t('Payment Method')}
                              </Label>
                              <div className='font-medium'>
                                {getPaymentMethodName(record.payment_method, t)}
                              </div>
                            </div>
                            <div>
                              <Label className='text-muted-foreground text-[11px]'>
                                {t('Amount')}
                              </Label>
                              <div className='font-semibold'>
                                {formatCurrencyFromUSD(record.amount, {
                                  digitsLarge: 2,
                                  digitsSmall: 2,
                                  abbreviate: false,
                                })}
                              </div>
                            </div>
                            <div>
                              <Label className='text-muted-foreground text-[11px]'>
                                {t('Payment')}
                              </Label>
                              <div className='font-semibold text-red-600'>
                                {formatNumber(record.money)}
                              </div>
                            </div>
                          </div>
                          {isAdmin && record.status === 'pending' && (
                            <div className='mt-3 flex justify-end'>
                              <Button
                                size='sm'
                                variant='outline'
                                onClick={() =>
                                  setConfirmTradeNo(record.trade_no)
                                }
                                disabled={completing}
                              >
                                {t('Complete Order')}
                              </Button>
                            </div>
                          )}
                        </div>
                      )
                    })}
                </div>

                {!loading && total > pageSize && (
                  <div className='flex items-center justify-between border-t pt-3 text-xs'>
                    <span className='text-muted-foreground'>
                      {t('Showing')} {(page - 1) * pageSize + 1}-
                      {Math.min(page * pageSize, total)} {t('of')} {total}
                    </span>
                    <div className='flex items-center gap-2'>
                      <Button
                        variant='outline'
                        size='sm'
                        className='h-7 w-7 p-0'
                        disabled={page <= 1}
                        onClick={() => handlePageChange(page - 1)}
                      >
                        <ChevronLeft className='h-4 w-4' />
                      </Button>
                      <span>
                        {page} / {totalPages}
                      </span>
                      <Button
                        variant='outline'
                        size='sm'
                        className='h-7 w-7 p-0'
                        disabled={page >= totalPages}
                        onClick={() => handlePageChange(page + 1)}
                      >
                        <ChevronRight className='h-4 w-4' />
                      </Button>
                    </div>
                  </div>
                )}
              </TabsContent>

              <TabsContent value='logs' className='mt-3 space-y-3'>
                <div className='max-h-[min(48vh,440px)] space-y-2 overflow-y-auto pr-1'>
                  {logLoading && (
                    <div className='text-muted-foreground flex items-center justify-center gap-2 py-10 text-sm'>
                      <Loader2 className='size-4 animate-spin' />
                      {t('Loading...')}
                    </div>
                  )}
                  {!logLoading && logItems.length === 0 && (
                    <div className='text-muted-foreground py-10 text-center text-sm'>
                      {t('No quota top-up logs found')}
                    </div>
                  )}
                  {!logLoading &&
                    logItems.map((item) => {
                      const row = describeQuotaLogEntry(item, t)
                      return (
                        <div
                          key={item.id}
                          className='flex items-start justify-between gap-3 rounded-lg border p-3'
                        >
                          <div className='min-w-0 flex-1 space-y-1'>
                            <div className='text-sm break-words'>
                              {row.title}
                            </div>
                            {row.detail && (
                              <div className='text-muted-foreground text-xs break-words'>
                                {row.detail}
                              </div>
                            )}
                            <div className='text-muted-foreground text-xs'>
                              {formatTimestampToDate(item.created_at)}
                              {row.operator
                                ? ` · ${t('Operator')}: ${row.operator}`
                                : ''}
                            </div>
                          </div>
                          {row.delta !== 0 && (
                            <div
                              className={`shrink-0 text-sm font-semibold tabular-nums ${
                                row.delta > 0
                                  ? 'text-emerald-600 dark:text-emerald-400'
                                  : 'text-red-600 dark:text-red-400'
                              }`}
                            >
                              {row.delta > 0 ? '+' : '-'}
                              {formatQuota(Math.abs(row.delta))}
                            </div>
                          )}
                        </div>
                      )
                    })}
                </div>

                {!logLoading && logTotal > 10 && (
                  <div className='flex items-center justify-between border-t pt-3 text-xs'>
                    <span className='text-muted-foreground'>
                      {t('Showing')} {(logPage - 1) * 10 + 1}-
                      {Math.min(logPage * 10, logTotal)} {t('of')} {logTotal}
                    </span>
                    <div className='flex items-center gap-2'>
                      <Button
                        variant='outline'
                        size='sm'
                        className='h-7 w-7 p-0'
                        disabled={logPage <= 1}
                        onClick={() => setLogPage((p) => p - 1)}
                      >
                        <ChevronLeft className='h-4 w-4' />
                      </Button>
                      <span>
                        {logPage} / {logTotalPages}
                      </span>
                      <Button
                        variant='outline'
                        size='sm'
                        className='h-7 w-7 p-0'
                        disabled={logPage >= logTotalPages}
                        onClick={() => setLogPage((p) => p + 1)}
                      >
                        <ChevronRight className='h-4 w-4' />
                      </Button>
                    </div>
                  </div>
                )}
              </TabsContent>
            </Tabs>
          </div>
        )}
      </Dialog>

      <AlertDialog
        open={!!confirmTradeNo}
        onOpenChange={(nextOpen) => !nextOpen && setConfirmTradeNo(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('Complete Order')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t(
                'Are you sure you want to manually complete this order? The user will be credited with the corresponding quota.'
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={completing}>
              {t('Cancel')}
            </AlertDialogCancel>
            <AlertDialogAction
              onClick={handleConfirmComplete}
              disabled={completing}
            >
              {completing ? t('Processing...') : t('Confirm')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}
