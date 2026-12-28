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
import { Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import dayjs from '@/lib/dayjs'
import { formatCurrencyUSD } from '@/lib/format'

import type { CostCenterExpense } from '../types'

interface ExpenseManagerProps {
  expenses: CostCenterExpense[]
  selectedDay?: string
  onCreate: (expense: {
    name: string
    day: string
    time?: string
    amount: number
    note?: string
  }) => Promise<void>
  onDelete: (id: number) => Promise<void>
}

export function ExpenseManager({
  expenses,
  selectedDay,
  onCreate,
  onDelete,
}: ExpenseManagerProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [name, setName] = useState('')
  const [dateTime, setDateTime] = useState(
    `${selectedDay ?? dayjs().format('YYYY-MM-DD')}T12:00:00`
  )
  const [amount, setAmount] = useState('')
  const [note, setNote] = useState('')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [deleteTarget, setDeleteTarget] = useState<
    CostCenterExpense | undefined
  >(undefined)

  const showDialog = () => {
    setName('')
    setDateTime(`${selectedDay ?? dayjs().format('YYYY-MM-DD')}T12:00:00`)
    setAmount('')
    setNote('')
    setError('')
    setOpen(true)
  }

  const save = async () => {
    const parsedAmount = Number(amount)
    if (
      !name.trim() ||
      !dateTime ||
      !Number.isFinite(parsedAmount) ||
      parsedAmount <= 0
    ) {
      setError(t('Enter an expense name, date and positive amount'))
      return
    }
    setPending(true)
    setError('')
    try {
      await onCreate({
        name: name.trim(),
        day: dateTime.slice(0, 10),
        time: dateTime.slice(11).padEnd(8, ':00:00').slice(0, 8),
        amount: parsedAmount,
        note: note.trim() || undefined,
      })
      setOpen(false)
    } catch (cause) {
      setError(
        cause instanceof Error ? cause.message : t('Failed to save expense')
      )
    } finally {
      setPending(false)
    }
  }

  const remove = async () => {
    if (!deleteTarget) return
    setPending(true)
    try {
      await onDelete(deleteTarget.id)
      setDeleteTarget(undefined)
    } catch (cause) {
      setError(
        cause instanceof Error ? cause.message : t('Failed to delete expense')
      )
    } finally {
      setPending(false)
    }
  }

  return (
    <>
      <div className='bg-card rounded-xl border p-3'>
        <div className='flex items-center justify-between gap-3'>
          <div>
            <h3 className='text-sm font-medium'>{t('Extra expenses')}</h3>
            <p className='text-muted-foreground mt-0.5 text-xs'>
              {t('Expenses reduce net profit on their selected date')}
            </p>
          </div>
          <Button size='sm' onClick={showDialog}>
            {t('Add expense')}
          </Button>
        </div>
        {expenses.length > 0 ? (
          <div className='mt-3 divide-y'>
            {expenses.slice(0, 12).map((expense) => (
              <div
                key={expense.id}
                className='flex items-center justify-between gap-3 py-2 text-sm'
              >
                <div className='min-w-0'>
                  <p className='truncate font-medium'>{expense.name}</p>
                  <p className='text-muted-foreground text-xs'>
                    {expense.day}
                    {expense.time ? ` ${expense.time}` : ''}
                    {expense.note ? ` · ${expense.note}` : ''}
                  </p>
                </div>
                <div className='flex shrink-0 items-center gap-2'>
                  <span className='font-medium tabular-nums'>
                    {formatCurrencyUSD(expense.amount)}
                  </span>
                  <Button
                    size='icon-sm'
                    variant='ghost'
                    aria-label={`${t('Delete expense')} ${expense.name}`}
                    onClick={() => setDeleteTarget(expense)}
                  >
                    <Trash2 className='size-4' />
                  </Button>
                </div>
              </div>
            ))}
          </div>
        ) : (
          <p className='text-muted-foreground mt-3 text-sm'>
            {t('No extra expenses for this period')}
          </p>
        )}
        {expenses.length > 12 && (
          <p className='text-muted-foreground mt-2 text-xs'>
            {t('Showing the latest 12 expenses')}
          </p>
        )}
        {error && !open && (
          <p role='alert' className='text-destructive mt-2 text-sm'>
            {error}
          </p>
        )}
      </div>
      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onOpenChange={(nextOpen) => {
          if (!nextOpen) setDeleteTarget(undefined)
        }}
        title={t('Delete expense')}
        desc={t('Delete this expense from the cost center?')}
        destructive
        isLoading={pending}
        confirmText={t('Delete')}
        handleConfirm={() => void remove()}
      />
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('Add expense')}</DialogTitle>
            <DialogDescription>
              {t('Record a one-time business cost in USD')}
            </DialogDescription>
          </DialogHeader>
          <div className='grid gap-3'>
            <div className='grid gap-1.5'>
              <Label htmlFor='cost-center-expense-name'>
                {t('Expense name')}
              </Label>
              <Input
                id='cost-center-expense-name'
                value={name}
                onChange={(event) => setName(event.target.value)}
                maxLength={100}
              />
            </div>
            <div className='grid gap-1.5'>
              <Label htmlFor='cost-center-expense-day'>{t('Date and time')}</Label>
              <Input
                id='cost-center-expense-day'
                type='datetime-local'
                step='1'
                value={dateTime}
                onChange={(event) => setDateTime(event.target.value)}
              />
            </div>
            <div className='grid gap-1.5'>
              <Label htmlFor='cost-center-expense-amount'>
                {t('Amount (USD)')}
              </Label>
              <Input
                id='cost-center-expense-amount'
                type='number'
                min='0.000001'
                step='0.000001'
                value={amount}
                onChange={(event) => setAmount(event.target.value)}
              />
            </div>
            <div className='grid gap-1.5'>
              <Label htmlFor='cost-center-expense-note'>
                {t('Note (optional)')}
              </Label>
              <Textarea
                id='cost-center-expense-note'
                value={note}
                onChange={(event) => setNote(event.target.value)}
                maxLength={500}
                rows={2}
              />
            </div>
            {error && (
              <p role='alert' className='text-destructive text-sm'>
                {error}
              </p>
            )}
          </div>
          <DialogFooter>
            <Button
              variant='outline'
              onClick={() => setOpen(false)}
              disabled={pending}
            >
              {t('Cancel')}
            </Button>
            <Button onClick={() => void save()} disabled={pending}>
              {pending ? t('Saving...') : t('Save')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
