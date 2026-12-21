export interface CostCenterSourcePoint {
  source: string
  revenue: number
  cost: number
  profit: number
  requests: number
}

export interface CostCenterDayRow {
  day: string
  revenue: number
  cost: number
  profit: number
  margin: number
  requests: number
  sources: CostCenterSourcePoint[]
}

export interface CostCenterTotals {
  revenue: number
  cost: number
  profit: number
  margin: number
  requests: number
  days: number
}

export interface CostCenterMonthPoint {
  month: string
  revenue: number
  cost: number
  profit: number
  margin: number
  requests: number
  days: number
}

export interface CostCenterUserPoint {
  user_id: number
  source: string
  username: string
  revenue: number
  cost: number
  profit: number
  margin: number
  requests: number
}

export interface CostCenterSourceMeta {
  source: string
  first_day: string
  last_day: string
  users: number
  days: number
}

export interface CostCenterMeta {
  last_sync_at: number
  backfill_done: boolean
  last_error: string
  sources: CostCenterSourceMeta[]
}

export interface CostCenterOverview {
  start: string
  end: string
  days: CostCenterDayRow[]
  totals: CostCenterTotals
  monthly: CostCenterMonthPoint[]
  users: CostCenterUserPoint[]
  meta: CostCenterMeta
}
