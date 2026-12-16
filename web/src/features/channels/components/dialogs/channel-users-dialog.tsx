/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.
*/
import { useQueryClient } from '@tanstack/react-query'
import { Loader2, Lock, Users, X } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { AdminUserCombobox } from '@/components/admin-user-combobox'
import { Dialog } from '@/components/dialog'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import type { User } from '@/features/users/types'
import { handleServerError } from '@/lib/handle-server-error'

import {
  getChannelUserRoutes,
  updateChannelUserRoutes,
  type ChannelAssignedUserSummary,
} from '../../api'
import { channelsQueryKeys } from '../../lib'
import type { Channel } from '../../types'

interface ChannelUsersDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  channel: Pick<Channel, 'id' | 'name' | 'group'> | null
}

export function ChannelUsersDialog({
  open,
  onOpenChange,
  channel,
}: ChannelUsersDialogProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [assignedUsers, setAssignedUsers] = useState<
    ChannelAssignedUserSummary[]
  >([])
  const [exclusiveUsersOnly, setExclusiveUsersOnly] = useState(false)
  const [searchText, setSearchText] = useState('')

  const loadRoutes = useCallback(
    async (channelId: number) => {
      setLoading(true)
      try {
        const res = await getChannelUserRoutes(channelId)
        if (res.success && res.data) {
          setAssignedUsers(res.data.users || [])
          setExclusiveUsersOnly(Boolean(res.data.exclusive_users_only))
        } else {
          handleServerError(res, t('Failed to load'))
        }
      } catch (error) {
        handleServerError(error, t('Failed to load'))
      } finally {
        setLoading(false)
      }
    },
    [t]
  )

  useEffect(() => {
    if (open && channel?.id) {
      setSearchText('')
      void loadRoutes(channel.id)
    }
  }, [open, channel?.id, loadRoutes])

  const handleAddUser = (username: string, user?: User | null) => {
    setSearchText(username)
    if (!user) return
    setAssignedUsers((prev) => {
      if (prev.some((item) => item.id === user.id)) return prev
      return [
        ...prev,
        {
          id: user.id,
          username: user.username,
          display_name: user.display_name,
          group: user.group,
          status: user.status,
        },
      ]
    })
    setSearchText('')
  }

  const handleRemoveUser = (userId: number) => {
    setAssignedUsers((prev) => prev.filter((item) => item.id !== userId))
  }

  const handleSave = async () => {
    if (!channel?.id) return
    setSaving(true)
    try {
      const res = await updateChannelUserRoutes(channel.id, {
        user_ids: assignedUsers.map((u) => u.id),
        exclusive_users_only: exclusiveUsersOnly,
      })
      if (res.success) {
        toast.success(t('Channel user routing saved'))
        queryClient.invalidateQueries({ queryKey: channelsQueryKeys.lists() })
        onOpenChange(false)
      } else {
        handleServerError(res, t('Update failed'))
      }
    } catch (error) {
      handleServerError(error, t('Update failed'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('Assigned Users')}
      description={
        channel
          ? t('Configure user-level routing for channel #{{id}} ({{name}})', {
              id: channel.id,
              name: channel.name,
            })
          : undefined
      }
      contentClassName='sm:max-w-lg'
      contentHeight='auto'
      bodyClassName='space-y-4'
      footer={
        <div className='flex justify-end gap-2'>
          <Button
            variant='outline'
            onClick={() => onOpenChange(false)}
            disabled={saving}
          >
            {t('Cancel')}
          </Button>
          <Button onClick={handleSave} disabled={loading || saving}>
            {saving && <Loader2 className='mr-2 size-4 animate-spin' />}
            {t('Save')}
          </Button>
        </div>
      }
    >
      {loading ? (
        <div className='flex items-center justify-center py-8'>
          <Loader2 className='text-muted-foreground size-5 animate-spin' />
        </div>
      ) : (
        <div className='space-y-4'>
          {/* Exclusive toggle */}
          <div className='flex items-start justify-between gap-3 rounded-lg border p-3'>
            <div className='space-y-1'>
              <Label className='flex items-center gap-1.5 text-sm font-medium'>
                <Lock className='size-3.5' />
                {t('Exclusive to assigned users only')}
              </Label>
              <p className='text-muted-foreground text-xs leading-relaxed'>
                {t(
                  'When enabled, users not assigned to this channel will skip it during routing. When disabled, unassigned users may still use it normally.'
                )}
              </p>
              {exclusiveUsersOnly && assignedUsers.length === 0 && (
                <p className='text-amber-600 dark:text-amber-400 text-xs'>
                  {t(
                    'No users are currently assigned; enabling exclusive mode will prevent all users from routing to this channel.'
                  )}
                </p>
              )}
            </div>
            <Switch
              checked={exclusiveUsersOnly}
              onCheckedChange={setExclusiveUsersOnly}
            />
          </div>

          {/* Search & Add User */}
          <div className='space-y-1.5'>
            <Label className='text-xs font-medium'>{t('Add User')}</Label>
            <AdminUserCombobox
              value={searchText}
              onChange={handleAddUser}
              placeholder={t('Search and select a user to assign...')}
            />
          </div>

          {/* Assigned Users List */}
          <div className='space-y-2'>
            <div className='flex items-center justify-between'>
              <Label className='flex items-center gap-1.5 text-xs font-medium'>
                <Users className='size-3.5' />
                {t('Assigned Users')} ({assignedUsers.length})
              </Label>
              {assignedUsers.length > 0 && (
                <Button
                  type='button'
                  variant='ghost'
                  size='sm'
                  className='h-6 px-2 text-xs'
                  onClick={() => setAssignedUsers([])}
                >
                  {t('Clear All')}
                </Button>
              )}
            </div>
            {assignedUsers.length === 0 ? (
              <div className='text-muted-foreground rounded-lg border border-dashed py-6 text-center text-xs'>
                {t(
                  'No users assigned. Requests follow standard group routing.'
                )}
              </div>
            ) : (
              <div className='max-h-56 space-y-1.5 overflow-y-auto pr-1'>
                {assignedUsers.map((u) => (
                  <div
                    key={u.id}
                    className='flex items-center justify-between gap-2 rounded-md border px-2.5 py-1.5 text-sm'
                  >
                    <div className='flex min-w-0 items-center gap-2'>
                      <span className='truncate font-medium'>{u.username}</span>
                      {u.display_name && u.display_name !== u.username && (
                        <span className='text-muted-foreground truncate text-xs'>
                          ({u.display_name})
                        </span>
                      )}
                      <span className='text-muted-foreground font-mono text-xs'>
                        #{u.id}
                      </span>
                      {u.group && (
                        <StatusBadge
                          label={u.group}
                          variant='neutral'
                          size='sm'
                          copyable={false}
                        />
                      )}
                    </div>
                    <Button
                      type='button'
                      variant='ghost'
                      size='icon-sm'
                      aria-label={t('Remove')}
                      onClick={() => handleRemoveUser(u.id)}
                    >
                      <X className='size-3.5' />
                    </Button>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>
      )}
    </Dialog>
  )
}
