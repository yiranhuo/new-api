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
import i18next from 'i18next'
import { useState, useEffect, useCallback, useRef } from 'react'

import { useDebounce } from '@/hooks/use-debounce'
import { handleServerError } from '@/lib/handle-server-error'

import { getAdminBalanceHistory, isApiSuccess } from '../api'
import type {
  BalanceHistoryEntry,
  BalanceHistorySummary,
} from '../types'

interface UseAdminBalanceHistoryOptions {
  /** Whether fetching is active (default true) */
  enabled?: boolean
  /** Initial page size */
  initialPageSize?: number
}

/**
 * Admin-only unified balance history: admin quota adjustments, online top-up
 * orders and redemption codes, filterable by user / source / keyword.
 */
export function useAdminBalanceHistory(
  options: UseAdminBalanceHistoryOptions = {}
) {
  const { enabled = true, initialPageSize = 10 } = options

  const [items, setItems] = useState<BalanceHistoryEntry[]>([])
  const [total, setTotal] = useState(0)
  const [summary, setSummary] = useState<BalanceHistorySummary | null>(null)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(initialPageSize)
  const [keyword, setKeyword] = useState('')
  const [source, setSource] = useState('all')
  const [userFilterText, setUserFilterText] = useState('')
  const [selectedUserId, setSelectedUserId] = useState<number | null>(null)
  const debouncedKeyword = useDebounce(keyword)
  const debouncedUserText = useDebounce(userFilterText)
  const requestIdRef = useRef(0)
  const [loading, setLoading] = useState(false)

  const effectiveUsername = selectedUserId ? '' : debouncedUserText

  const fetchHistory = useCallback(async () => {
    if (!enabled) return
    const requestId = ++requestIdRef.current
    setLoading(true)
    try {
      const response = await getAdminBalanceHistory(page, pageSize, {
        userId: selectedUserId,
        username: effectiveUsername,
        source: source === 'all' ? '' : source,
        keyword: debouncedKeyword,
      })
      if (requestId !== requestIdRef.current) return
      if (isApiSuccess(response) && response.data) {
        setItems(response.data.items || [])
        setTotal(response.data.total || 0)
        setSummary(response.data.summary ?? null)
      } else {
        handleServerError(
          response,
          i18next.t('Failed to load balance history')
        )
        setItems([])
        setTotal(0)
        setSummary(null)
      }
    } catch (error) {
      if (requestId !== requestIdRef.current) return
      handleServerError(error, i18next.t('Failed to load balance history'))
      setItems([])
      setTotal(0)
      setSummary(null)
    } finally {
      if (requestId === requestIdRef.current) {
        setLoading(false)
      }
    }
  }, [
    debouncedKeyword,
    effectiveUsername,
    enabled,
    page,
    pageSize,
    selectedUserId,
    source,
  ])

  useEffect(() => {
    if (!enabled) return
    if (keyword !== debouncedKeyword) return
    if (
      !selectedUserId &&
      userFilterText.trim() !== '' &&
      userFilterText !== debouncedUserText
    ) {
      return
    }
    fetchHistory()
  }, [
    debouncedKeyword,
    debouncedUserText,
    enabled,
    fetchHistory,
    keyword,
    selectedUserId,
    userFilterText,
  ])

  const handleSearch = useCallback((next: string) => {
    requestIdRef.current += 1
    setKeyword(next)
    setPage(1)
  }, [])

  const handleSourceChange = useCallback((next: string) => {
    requestIdRef.current += 1
    setSource(next)
    setPage(1)
  }, [])

  const handleUserFilterChange = useCallback(
    (username: string, userId?: number | null) => {
      requestIdRef.current += 1
      setUserFilterText(username)
      setSelectedUserId(userId ?? null)
      setPage(1)
    },
    []
  )

  const handlePageChange = useCallback((next: number) => {
    setPage(next)
  }, [])

  const handlePageSizeChange = useCallback((next: number) => {
    setPageSize(next)
    setPage(1)
  }, [])

  const reset = useCallback(() => {
    requestIdRef.current += 1
    setKeyword('')
    setSource('all')
    setUserFilterText('')
    setSelectedUserId(null)
    setPage(1)
  }, [])

  return {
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
    refresh: fetchHistory,
    reset,
  }
}
