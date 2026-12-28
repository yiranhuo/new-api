export interface CostCenterSourcePoint {
  source: string
  revenue: number
  cost: number
  profit: number
  requests: number
}

export interface CostCenterExpense {
  id: number
  name: string
  day: string
  time?: string
  amount: number
  note: string
  created_by: number
  created_at: number
}

export interface CostCenterDayRow {
  day: string
  revenue: number
  cost: number
  profit: number
  gross_profit: number
  expenses: number
  margin: number
  requests: number
  sources: CostCenterSourcePoint[]
}

export interface CostCenterTotals {
  gross_profit: number
  expenses: number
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
  expenses: number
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
  legacy_start: string
  legacy_end: string
  legacy_user_detail_start: string
  sources: CostCenterSourceMeta[]
}

export interface CostCenterOverview {
  start: string
  selected_day: string
  end: string
  days: CostCenterDayRow[]
  totals: CostCenterTotals
  monthly: CostCenterMonthPoint[]
  users: CostCenterUserPoint[]
  selected_day_users: CostCenterUserPoint[]
  expenses: CostCenterExpense[]
  meta: CostCenterMeta
}
