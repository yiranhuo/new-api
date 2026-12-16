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
import {
  ChevronLeft,
  ChevronRight,
  Loader2,
  Trash2,
  UserPlus,
  Users,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { AdminUserCombobox } from '@/components/admin-user-combobox'
import { Dialog } from '@/components/dialog'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import type { User } from '@/features/users/types'
import { handleServerError } from '@/lib/handle-server-error'

import {
  clearGroupRateMultipliers,
  getGroupRateMultipliers,
  setGroupRateMultipliers,
} from '../api'

const PAGE_SIZE = 10

type LocalEntry = {
  user_id: number
  username: string
  display_name?: string
  email?: string
  group?: string
  status?: number
  remark?: string
  /** Draft input string so decimals like 0.8 can be typed freely. */
  rate: string
}

type GroupRateMultipliersDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  group: string
  groupRatio: number
}

function parseRate(value: string): number {
  const trimmed = value.trim()
  if (trimmed === '') return 0
  const parsed = Number(trimmed)
  if (!Number.isFinite(parsed) || parsed <= 0) return 0
  return parsed
}

export function GroupRateMultipliersDialog({
  open,
  onOpenChange,
  group,
  groupRatio,
}: GroupRateMultipliersDialogProps) {
  const { t } = useTranslation()
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [serverEntries, setServerEntries] = useState<LocalEntry[]>([])
  const [localEntries, setLocalEntries] = useState<LocalEntry[]>([])
  const [search, setSearch] = useState('')
  const [searchUserText, setSearchUserText] = useState('')
  const [selectedUser, setSelectedUser] = useState<User | null>(null)
  const [newRate, setNewRate] = useState('')
  const [batchFactor, setBatchFactor] = useState('')
  const [page, setPage] = useState(1)

  const loadEntries = useCallback(async () => {
    if (!group) return
    setLoading(true)
    try {
      const res = await getGroupRateMultipliers(group)
      if (res.success && res.data) {
        const entries = (res.data.entries || []).map((e) => ({
          user_id: e.user_id,
          username: e.username,
          display_name: e.display_name,
          email: e.email,
          group: e.group,
          status: e.status,
          remark: e.remark,
          rate: String(e.rate_multiplier),
        }))
        setServerEntries(entries)
        setLocalEntries(entries)
      } else {
        handleServerError(res, t('Failed to load'))
      }
    } catch (error) {
      handleServerError(error, t('Failed to load'))
    } finally {
      setLoading(false)
    }
  }, [group, t])

  useEffect(() => {
    if (!open) return
    setSearch('')
    setSearchUserText('')
    setSelectedUser(null)
    setNewRate('')
    setBatchFactor('')
    setPage(1)
    void loadEntries()
  }, [open, group, loadEntries])

  const isDirty = useMemo(() => {
    if (serverEntries.length !== localEntries.length) return true
    const serverMap = new Map(serverEntries.map((e) => [e.user_id, e.rate]))
    for (const entry of localEntries) {
      const serverRate = serverMap.get(entry.user_id)
      if (serverRate === undefined) return true
      if (parseRate(serverRate) !== parseRate(entry.rate)) return true
    }
    return false
  }, [serverEntries, localEntries])

  const filteredEntries = useMemo(() => {
    const q = search.trim().toLowerCase()
    if (!q) return localEntries
    return localEntries.filter(
      (e) =>
        e.username.toLowerCase().includes(q) ||
        (e.email || '').toLowerCase().includes(q) ||
        (e.display_name || '').toLowerCase().includes(q) ||
        String(e.user_id).includes(q)
    )
  }, [localEntries, search])

  const totalPages = Math.max(1, Math.ceil(filteredEntries.length / PAGE_SIZE))
  const currentPage = Math.min(page, totalPages)
  const pageEntries = filteredEntries.slice(
    (currentPage - 1) * PAGE_SIZE,
    currentPage * PAGE_SIZE
  )

  const handleSelectUser = (username: string, user?: User | null) => {
    setSearchUserText(username)
    setSelectedUser(user ?? null)
  }

  const handleAddUser = () => {
    if (!selectedUser) {
      toast.error(t('Please select a user'))
      return
    }
    const rate = parseRate(newRate)
    if (rate <= 0) {
      toast.error(t('Rate must be greater than 0'))
      return
    }
    setLocalEntries((prev) => {
      const existing = prev.find((e) => e.user_id === selectedUser.id)
      if (existing) {
        return prev.map((e) =>
          e.user_id === selectedUser.id ? { ...e, rate: String(rate) } : e
        )
      }
      return [
        {
          user_id: selectedUser.id,
          username: selectedUser.username,
          display_name: selectedUser.display_name,
          email: selectedUser.email,
          group: selectedUser.group,
          status: selectedUser.status,
          remark: selectedUser.remark,
          rate: String(rate),
        },
        ...prev,
      ]
    })
    setSelectedUser(null)
    setSearchUserText('')
    setNewRate('')
    setPage(1)
  }

  const handleRateChange = (userId: number, value: string) => {
    setLocalEntries((prev) =>
      prev.map((e) => (e.user_id === userId ? { ...e, rate: value } : e))
    )
  }

  const handleRemove = (userId: number) => {
    setLocalEntries((prev) => prev.filter((e) => e.user_id !== userId))
  }

  const handleBatchMultiplier = () => {
    const factor = Number(batchFactor)
    if (!Number.isFinite(factor) || factor <= 0) {
      toast.error(t('Rate must be greater than 0'))
      return
    }
    if (localEntries.length === 0) return
    setLocalEntries((prev) =>
      prev.map((e) => {
        const base = parseRate(e.rate) || groupRatio || 1
        const next = Math.round(base * factor * 1e6) / 1e6
        return { ...e, rate: String(next) }
      })
    )
  }

  const handleRevert = () => {
    setLocalEntries(serverEntries)
    setPage(1)
  }

  const handleClearAll = () => {
    setLocalEntries([])
    setPage(1)
  }

  const handleSave = async () => {
    if (!group) return
    const invalid = localEntries.find((e) => parseRate(e.rate) <= 0)
    if (invalid) {
      toast.error(
        t('Rate must be greater than 0 for user {{username}}', {
          username: invalid.username || `#${invalid.user_id}`,
        })
      )
      return
    }
    setSaving(true)
    try {
      const entries = localEntries.map((e) => ({
        user_id: e.user_id,
        rate_multiplier: parseRate(e.rate),
      }))
      const res =
        entries.length === 0
          ? await clearGroupRateMultipliers(group)
          : await setGroupRateMultipliers(group, entries)
      if (res.success) {
        toast.success(t('Rate multipliers saved'))
        onOpenChange(false)
      } else {
        handleServerError(res, t('Save failed'))
      }
    } catch (error) {
      handleServerError(error, t('Save failed'))
    } finally {
      setSaving(false)
    }
  }

  const formatRateInput = (value: string) => value

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('User Rate Multipliers')}
      description={t(
        'Set a per-user price ratio override for this group. The override replaces the group ratio for that user only.'
      )}
      contentClassName='sm:max-w-4xl'
      contentHeight='auto'
      bodyClassName='space-y-4'
      footer={
        <div className='flex w-full flex-wrap items-center justify-between gap-2'>
          <div className='flex items-center gap-2'>
            {isDirty && (
              <>
                <span className='text-warning text-xs font-medium'>
                  {t('Unsaved changes')}
                </span>
                <Button
                  type='button'
                  variant='ghost'
                  size='sm'
                  onClick={handleRevert}
                  disabled={saving}
                >
                  {t('Revert changes')}
                </Button>
              </>
            )}
          </div>
          <div className='flex items-center gap-2'>
            <Button
              type='button'
              variant='outline'
              onClick={() => onOpenChange(false)}
              disabled={saving}
            >
              {t('Close')}
            </Button>
            <Button
              type='button'
              onClick={handleSave}
              disabled={loading || saving}
            >
              {saving && <Loader2 className='mr-2 size-4 animate-spin' />}
              {t('Save')}
            </Button>
          </div>
        </div>
      }
    >
      {/* Group info bar */}
      <div className='bg-muted/50 flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-sm'>
        <div className='flex items-center gap-2'>
          <Users className='text-muted-foreground size-4' />
          <span className='font-medium'>{group}</span>
        </div>
        <span className='text-muted-foreground text-xs'>
          {t('Group default ratio')}:{' '}
          <span className='text-foreground font-mono'>{groupRatio}x</span>
        </span>
      </div>

      {/* Add user */}
      <div className='space-y-2'>
        <Label className='text-xs font-medium'>{t('Add User')}</Label>
        <div className='flex flex-col gap-2 sm:flex-row sm:items-center'>
          <div className='min-w-0 flex-1'>
            <AdminUserCombobox
              value={searchUserText}
              selectedUserId={selectedUser?.id ?? null}
              onChange={handleSelectUser}
              placeholder={t('Search users...')}
            />
          </div>
          <Input
            type='number'
            min={0}
            step={0.001}
            value={newRate}
            onChange={(e) => setNewRate(e.target.value)}
            placeholder={t('Rate', { defaultValue: 'Rate' })}
            className='w-full sm:w-28'
            aria-label={t('Rate multiplier')}
          />
          <Button
            type='button'
            variant='outline'
            onClick={handleAddUser}
            disabled={!selectedUser || parseRate(newRate) <= 0}
          >
            <UserPlus className='mr-1 size-4' />
            {t('Add')}
          </Button>
        </div>
      </div>

      {/* Batch adjust */}
      {localEntries.length > 0 && (
        <div className='flex flex-wrap items-center gap-2'>
          <Input
            type='number'
            min={0}
            step={0.1}
            value={batchFactor}
            onChange={(e) => setBatchFactor(e.target.value)}
            placeholder='1'
            className='w-28'
            aria-label={t('Batch factor')}
          />
          <Button
            type='button'
            variant='outline'
            size='sm'
            onClick={handleBatchMultiplier}
            disabled={parseRate(batchFactor) <= 0}
          >
            {t('Apply multiplier')}
          </Button>
          <Button
            type='button'
            variant='ghost'
            size='sm'
            className='text-destructive hover:text-destructive ml-auto'
            onClick={handleClearAll}
          >
            <Trash2 className='mr-1 size-4' />
            {t('Clear All')}
          </Button>
        </div>
      )}

      {/* Search within entries */}
      <Input
        value={search}
        onChange={(e) => {
          setSearch(e.target.value)
          setPage(1)
        }}
        placeholder={t('Filter configured users...')}
        className='max-w-sm'
      />

      {/* Entries table */}
      {loading && (
        <div className='flex items-center justify-center py-8'>
          <Loader2 className='text-muted-foreground size-5 animate-spin' />
        </div>
      )}
      {!loading && localEntries.length === 0 && (
        <div className='text-muted-foreground rounded-lg border border-dashed py-8 text-center text-sm'>
          {t('No users configured. All users use the group default ratio.')}
        </div>
      )}
      {!loading && localEntries.length > 0 && (
        <div className='overflow-x-auto rounded-lg border'>
          <table className='w-full text-sm'>
            <thead className='bg-muted/40 text-muted-foreground text-xs'>
              <tr>
                <th className='px-3 py-2 text-left font-medium'>
                  {t('Username')}
                </th>
                <th className='px-3 py-2 text-left font-medium'>
                  {t('Email')}
                </th>
                <th className='px-3 py-2 text-left font-medium'>
                  {t('Group')}
                </th>
                <th className='px-3 py-2 text-left font-medium'>
                  {t('Status')}
                </th>
                <th className='w-32 px-3 py-2 text-left font-medium'>
                  {t('Rate multiplier')}
                </th>
                <th className='w-14 px-3 py-2' />
              </tr>
            </thead>
            <tbody>
              {pageEntries.map((entry) => (
                <tr key={entry.user_id} className='border-t'>
                  <td className='px-3 py-2'>
                    <div className='flex flex-col'>
                      <span className='font-medium'>{entry.username}</span>
                      <span className='text-muted-foreground font-mono text-xs'>
                        #{entry.user_id}
                        {entry.remark ? ` · ${entry.remark}` : ''}
                      </span>
                    </div>
                  </td>
                  <td className='text-muted-foreground px-3 py-2 text-xs'>
                    {entry.email || '-'}
                  </td>
                  <td className='px-3 py-2 text-xs'>
                    {entry.group ? (
                      <StatusBadge
                        label={entry.group}
                        variant='neutral'
                        size='sm'
                        copyable={false}
                      />
                    ) : (
                      '-'
                    )}
                  </td>
                  <td className='px-3 py-2'>
                    {entry.status === 1 ? (
                      <StatusBadge
                        label={t('Enabled')}
                        variant='success'
                        size='sm'
                        copyable={false}
                      />
                    ) : (
                      <StatusBadge
                        label={t('Disabled')}
                        variant='neutral'
                        size='sm'
                        copyable={false}
                      />
                    )}
                  </td>
                  <td className='px-3 py-2'>
                    <Input
                      type='number'
                      min={0}
                      step={0.001}
                      value={formatRateInput(entry.rate)}
                      onChange={(e) =>
                        handleRateChange(entry.user_id, e.target.value)
                      }
                      aria-label={t('Rate multiplier')}
                      className='h-8 w-24'
                    />
                  </td>
                  <td className='px-3 py-2 text-right'>
                    <Button
                      type='button'
                      variant='ghost'
                      size='icon-sm'
                      aria-label={t('Delete')}
                      onClick={() => handleRemove(entry.user_id)}
                    >
                      <Trash2 className='size-3.5' />
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {/* Pagination */}
      {filteredEntries.length > PAGE_SIZE && (
        <div className='flex items-center justify-between text-xs'>
          <span className='text-muted-foreground'>
            {t('Showing {{from}}-{{to}} of {{total}}', {
              from: (currentPage - 1) * PAGE_SIZE + 1,
              to: Math.min(currentPage * PAGE_SIZE, filteredEntries.length),
              total: filteredEntries.length,
            })}
          </span>
          <div className='flex items-center gap-1'>
            <Button
              type='button'
              variant='outline'
              size='icon-sm'
              disabled={currentPage <= 1}
              onClick={() => setPage(currentPage - 1)}
              aria-label={t('Previous page')}
            >
              <ChevronLeft className='size-4' />
            </Button>
            <span className='px-2 tabular-nums'>
              {currentPage} / {totalPages}
            </span>
            <Button
              type='button'
              variant='outline'
              size='icon-sm'
              disabled={currentPage >= totalPages}
              onClick={() => setPage(currentPage + 1)}
              aria-label={t('Next page')}
            >
              <ChevronRight className='size-4' />
            </Button>
          </div>
        </div>
      )}
    </Dialog>
  )
}
