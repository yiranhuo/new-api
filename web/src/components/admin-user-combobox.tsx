/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.
*/
import { Loader2, Search, X } from 'lucide-react'
import * as React from 'react'
import { useTranslation } from 'react-i18next'

import { Input } from '@/components/ui/input'
import { searchUsers } from '@/features/users/api'
import type { User } from '@/features/users/types'
import { useDebounce } from '@/hooks/use-debounce'
import { cn } from '@/lib/utils'

interface AdminUserComboboxProps {
  value: string
  selectedUserId?: number | null
  onChange: (username: string, user?: User | null) => void
  onKeyDown?: React.KeyboardEventHandler<HTMLInputElement>
  placeholder?: string
  className?: string
  inputClassName?: string
  disabled?: boolean
}

export function AdminUserCombobox({
  value,
  selectedUserId,
  onChange,
  onKeyDown,
  placeholder,
  className,
  inputClassName,
  disabled = false,
}: AdminUserComboboxProps) {
  const { t } = useTranslation()
  const containerRef = React.useRef<HTMLDivElement>(null)
  const requestIdRef = React.useRef(0)
  const [open, setOpen] = React.useState(false)
  const [loading, setLoading] = React.useState(false)
  const [users, setUsers] = React.useState<User[]>([])
  const debouncedQuery = useDebounce(value, 250)

  React.useEffect(() => {
    if (!open || disabled) return
    const reqId = ++requestIdRef.current
    setLoading(true)
    searchUsers({
      keyword: debouncedQuery.trim(),
      p: 1,
      page_size: 20,
    })
      .then((res) => {
        if (reqId !== requestIdRef.current) return
        if (res.success && res.data?.items) {
          setUsers(res.data.items)
        } else {
          setUsers([])
        }
      })
      .catch(() => {
        if (reqId !== requestIdRef.current) return
        setUsers([])
      })
      .finally(() => {
        if (reqId === requestIdRef.current) {
          setLoading(false)
        }
      })
  }, [open, debouncedQuery, disabled])

  React.useEffect(() => {
    if (!open) return
    const handlePointerDown = (event: MouseEvent) => {
      if (
        containerRef.current &&
        !containerRef.current.contains(event.target as Node)
      ) {
        setOpen(false)
      }
    }
    document.addEventListener('mousedown', handlePointerDown)
    return () => document.removeEventListener('mousedown', handlePointerDown)
  }, [open])

  const handleSelect = (user: User) => {
    onChange(user.username, user)
    setOpen(false)
  }

  const handleClear = (e: React.MouseEvent) => {
    e.stopPropagation()
    onChange('', null)
  }

  return (
    <div ref={containerRef} className={cn('relative min-w-0', className)}>
      <Search className='text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2' />
      <Input
        value={value}
        disabled={disabled}
        placeholder={placeholder ?? t('Search username / ID...')}
        className={cn('pr-7 pl-8', inputClassName)}
        onFocus={() => setOpen(true)}
        onChange={(e) => {
          onChange(e.target.value, null)
          if (!open) setOpen(true)
        }}
        onKeyDown={(e) => {
          if (e.key === 'Escape') {
            setOpen(false)
            return
          }
          if (e.key === 'Enter') {
            setOpen(false)
          }
          onKeyDown?.(e)
        }}
      />
      {(value || selectedUserId) && !disabled && (
        <button
          type='button'
          aria-label={t('Clear')}
          onClick={handleClear}
          className='text-muted-foreground hover:text-foreground absolute top-1/2 right-2 -translate-y-1/2 rounded-sm p-0.5'
        >
          <X className='size-3.5' />
        </button>
      )}
      {open && !disabled && (
        <div className='bg-popover text-popover-foreground absolute z-50 mt-1 max-h-60 w-full min-w-[220px] overflow-y-auto rounded-md border p-1 shadow-md'>
          {loading && (
            <div className='text-muted-foreground flex items-center justify-center gap-2 py-4 text-xs'>
              <Loader2 className='size-3.5 animate-spin' />
              {t('Loading...')}
            </div>
          )}
          {!loading && users.length === 0 && (
            <div className='text-muted-foreground py-4 text-center text-xs'>
              {t('No matching users')}
            </div>
          )}
          {!loading &&
            users.map((u) => {
              const isSelected =
                (selectedUserId != null && selectedUserId === u.id) ||
                (selectedUserId == null && value === u.username)
              return (
                <button
                  key={u.id}
                  type='button'
                  onMouseDown={(e) => {
                    e.preventDefault()
                    handleSelect(u)
                  }}
                  className={cn(
                    'hover:bg-accent hover:text-accent-foreground flex w-full items-center justify-between gap-2 rounded-sm px-2.5 py-1.5 text-left text-xs transition-colors',
                    isSelected && 'bg-accent/70 font-medium'
                  )}
                >
                  <div className='min-w-0 flex-1'>
                    <div className='truncate font-medium'>{u.username}</div>
                    {u.display_name && u.display_name !== u.username && (
                      <div className='text-muted-foreground truncate text-[11px]'>
                        {u.display_name}
                      </div>
                    )}
                  </div>
                  <div className='text-muted-foreground flex shrink-0 items-center gap-1.5 font-mono text-[11px]'>
                    {u.group && (
                      <span className='bg-muted rounded px-1 py-0.5 font-sans text-[10px]'>
                        {u.group}
                      </span>
                    )}
                    <span>#{u.id}</span>
                  </div>
                </button>
              )
            })}
        </div>
      )}
    </div>
  )
}
