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
import { api } from '@/lib/http-client'

export type UpgradePhase =
  | 'idle'
  | 'downloading'
  | 'staged'
  | 'restarting'
  | 'failed'

export type UpgradeJournal = {
  binary: string
  previous: string
  previous_sha256: string
  candidate_sha256: string
  target_version: string
  requested_by: string
  requested_at: string
  completed_at?: string
  rolled_back?: boolean
  rollback_reason?: string
  previous_version: string
  asset_name: string
  asset_downloaded_at?: string
}

export type UpgradeStatus = {
  supported: boolean
  reason: string
  mode: 'binary' | 'container' | 'unsupported'
  binary_path: string
  current_version: string
  writable: boolean
  journal?: UpgradeJournal
  phase: UpgradePhase
  last_error?: string
}

type Envelope<T> = { success: boolean; message?: string; data: T }

function unwrap<T>(body: Envelope<T>): T {
  if (!body?.success) throw new Error(body?.message || 'Request failed')
  return body.data
}

export async function getUpgradeStatus(): Promise<UpgradeStatus> {
  const { data } = await api.get<Envelope<UpgradeStatus>>('/api/upgrade/status')
  return unwrap(data)
}

export async function installUpgrade(version: string): Promise<void> {
  const { data } = await api.post<
    Envelope<{ version: string; staged: boolean }>
  >('/api/upgrade/install', { version })
  unwrap(data)
}

export async function restartForUpgrade(): Promise<void> {
  const { data } = await api.post<Envelope<{ restarting: boolean }>>(
    '/api/upgrade/restart'
  )
  unwrap(data)
}

export async function rollbackUpgrade(reason?: string): Promise<void> {
  const { data } = await api.post<Envelope<{ rolled_back: boolean }>>(
    '/api/upgrade/rollback',
    { reason }
  )
  unwrap(data)
}

export async function confirmUpgradeReady(): Promise<UpgradeStatus> {
  const { data } = await api.post<Envelope<UpgradeStatus>>('/api/upgrade/confirm')
  return unwrap(data)
}
