import { api } from '@/lib/api'

import type { CostCenterExpense, CostCenterOverview } from './types'

export async function getCostCenterOverview(params: {
  all?: boolean
  start?: string
  end?: string
  user_day?: string
}): Promise<CostCenterOverview> {
  const res = await api.get('/api/cost-center/overview', { params })
  const body = res.data as {
    success: boolean
    message?: string
    data: CostCenterOverview
  }
  if (!body?.success) {
    throw new Error(body?.message || 'Failed to load cost center data')
  }
  return body.data
}

export async function createCostCenterExpense(input: {
  name: string
  day: string
  time?: string
  amount: number
  note?: string
}): Promise<CostCenterExpense> {
  const response = await api.post('/api/cost-center/expenses', input)
  if (!response.data?.success) {
    throw new Error(response.data?.message || 'Failed to add expense')
  }
  return response.data.data as CostCenterExpense
}

export async function deleteCostCenterExpense(id: number): Promise<void> {
  const response = await api.delete(`/api/cost-center/expenses/${id}`)
  if (!response.data?.success) {
    throw new Error(response.data?.message || 'Failed to delete expense')
  }
}
