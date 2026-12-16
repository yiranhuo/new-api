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
import { toast } from 'sonner'

import { useIsAdmin } from '@/hooks/use-admin'
import { useDebounce } from '@/hooks/use-debounce'
import { handleServerError } from '@/lib/handle-server-error'

import {
  getUserBillingHistory,
  getAllBillingHistory,
  completeOrder,
  isApiSuccess,
} from '../api'
import type { TopupRecord, TopupSummary } from '../types'

// ============================================================================
// Billing History Hook
// ============================================================================

interface UseBillingHistoryOptions {
  /** Initial page number */
  initialPage?: number
  /** Initial page size */
  initialPageSize?: number
  /** Lock query to a specific user (admin per-user billing modal) */
  fixedUserId?: number | null
  /** Whether fetching is active (default true) */
  enabled?: boolean
}

export function useBillingHistory(options: UseBillingHistoryOptions = {}) {
  const {
    initialPage = 1,
    initialPageSize = 10,
    fixedUserId = null,
    enabled = true,
  } = options
  const isAdmin = useIsAdmin()

  const [records, setRecords] = useState<TopupRecord[]>([])
  const [total, setTotal] = useState(0)
  const [summary, setSummary] = useState<TopupSummary | null>(null)
  const [page, setPage] = useState(initialPage)
  const [pageSize, setPageSize] = useState(initialPageSize)
  const [keyword, setKeyword] = useState('')
  const [userFilterText, setUserFilterText] = useState('')
  const [selectedUserId, setSelectedUserId] = useState<number | null>(
    fixedUserId
  )
  const debouncedKeyword = useDebounce(keyword)
  const debouncedUserText = useDebounce(userFilterText)
  const requestIdRef = useRef(0)
  const [loading, setLoading] = useState(false)
  const [completing, setCompleting] = useState(false)

  useEffect(() => {
    setSelectedUserId(fixedUserId)
    setPage(1)
  }, [fixedUserId])

  const effectiveUserId = fixedUserId ?? selectedUserId
  // When a concrete user is selected, the username is redundant and would
  // trigger a second request once the debounced text settles.
  const effectiveUsername =
    fixedUserId || selectedUserId ? '' : debouncedUserText

  /**
   * Fetch billing history
   */
  const fetchBillingHistory = useCallback(async () => {
    if (!enabled) return
    const requestId = ++requestIdRef.current
    setLoading(true)
    try {
      const response =
        isAdmin || fixedUserId != null
          ? await getAllBillingHistory(page, pageSize, debouncedKeyword, {
              userId: effectiveUserId,
              username: effectiveUsername,
            })
          : await getUserBillingHistory(page, pageSize, debouncedKeyword)

      if (requestId !== requestIdRef.current) return

      if (isApiSuccess(response) && response.data) {
        setRecords(response.data.items || [])
        setTotal(response.data.total || 0)
        setSummary(response.data.summary ?? null)
      } else {
        handleServerError(response, i18next.t('Failed to load billing history'))
        setRecords([])
        setTotal(0)
        setSummary(null)
      }
    } catch (error) {
      if (requestId !== requestIdRef.current) return
      handleServerError(error, i18next.t('Failed to load billing history'))
      setRecords([])
      setTotal(0)
      setSummary(null)
    } finally {
      if (requestId === requestIdRef.current) {
        setLoading(false)
      }
    }
  }, [
    debouncedKeyword,
    effectiveUserId,
    effectiveUsername,
    enabled,
    fixedUserId,
    isAdmin,
    page,
    pageSize,
  ])

  /**
   * Complete a pending order (admin only)
   */
  const handleCompleteOrder = useCallback(
    async (tradeNo: string) => {
      if (!isAdmin) {
        toast.error(i18next.t('Admin access required'))
        return false
      }

      setCompleting(true)
      try {
        const response = await completeOrder({ trade_no: tradeNo })
        if (isApiSuccess(response)) {
          toast.success(i18next.t('Order completed successfully'))
          // Refresh the list
          await fetchBillingHistory()
          return true
        } else {
          handleServerError(response, i18next.t('Failed to complete order'))
          return false
        }
      } catch (error) {
        handleServerError(error, i18next.t('Failed to complete order'))
        return false
      } finally {
        setCompleting(false)
      }
    },
    [isAdmin, fetchBillingHistory]
  )

  /**
   * Change page
   */
  const handlePageChange = useCallback((newPage: number) => {
    setPage(newPage)
  }, [])

  /**
   * Change page size
   */
  const handlePageSizeChange = useCallback((newPageSize: number) => {
    setPageSize(newPageSize)
    setPage(1) // Reset to first page when changing page size
  }, [])

  /**
   * Search by keyword
   */
  const handleSearch = useCallback((newKeyword: string) => {
    requestIdRef.current += 1
    setKeyword(newKeyword)
    setPage(1) // Reset to first page when searching
  }, [])

  /**
   * Filter by user (admin only)
   */
  const handleUserFilterChange = useCallback(
    (username: string, userId?: number | null) => {
      requestIdRef.current += 1
      setUserFilterText(username)
      setSelectedUserId(userId ?? null)
      setPage(1)
    },
    []
  )

  // Fetch data after the search draft has settled.
  useEffect(() => {
    if (!enabled) return
    if (keyword !== debouncedKeyword) return
    // Allow plain username searches (admin typed a name without picking a
    // user from the combobox); only wait while the debounced value is stale.
    if (
      !fixedUserId &&
      !selectedUserId &&
      userFilterText.trim() !== '' &&
      userFilterText !== debouncedUserText
    )
      return

    fetchBillingHistory()
  }, [
    debouncedKeyword,
    debouncedUserText,
    enabled,
    fetchBillingHistory,
    fixedUserId,
    keyword,
    selectedUserId,
    userFilterText,
  ])

  return {
    records,
    total,
    summary,
    page,
    pageSize,
    keyword,
    userFilterText,
    selectedUserId,
    loading,
    completing,
    isAdmin,
    handlePageChange,
    handlePageSizeChange,
    handleSearch,
    handleUserFilterChange,
    handleCompleteOrder,
    refresh: fetchBillingHistory,
  }
}
