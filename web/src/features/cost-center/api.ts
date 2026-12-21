import { api } from '@/lib/api'

import type { CostCenterOverview } from './types'

export async function getCostCenterOverview(params: {
  start?: string
  end?: string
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
