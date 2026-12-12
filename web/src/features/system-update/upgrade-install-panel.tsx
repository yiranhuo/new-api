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

/**
 * In-place upgrade panel.
 *
 * The dialog above this panel only knows how to point at a release page. This
 * adds the three steps an operator actually wants: install the release the
 * checker already found, restart into it, and come back to a running server.
 *
 * Failures are shown inline rather than as toasts because the interesting ones
 * (read-only program directory, container deploy, missing checksum) are states,
 * not events.
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/spinner'

import { statusQueryOptions } from '@/lib/status-query'

import {
  confirmUpgradeReady,
  getUpgradeStatus,
  installUpgrade,
  restartForUpgrade,
  rollbackUpgrade,
  type UpgradeStatus,
} from './upgrade-api'

const UPGRADE_STATUS_QUERY_KEY = ['system-upgrade-status'] as const

export function useUpgradeStatus() {
  return useQuery({
    queryKey: UPGRADE_STATUS_QUERY_KEY,
    queryFn: getUpgradeStatus,
    staleTime: 15_000,
    refetchOnWindowFocus: true,
  })
}

/**
 * Waits for the server to answer with a version different from the one running
 * when the upgrade started. Polling beats a fixed sleep because the swap takes
 * a few hundred milliseconds on a fast host and much longer on a cold start.
 */
async function waitForRestart(previousVersion: string): Promise<string | null> {
  const deadline = Date.now() + 120_000
  while (Date.now() < deadline) {
    await new Promise((resolve) => setTimeout(resolve, 2000))
    try {
      const status = await getUpgradeStatus()
      if (status.current_version && status.current_version !== previousVersion) {
        return status.current_version
      }
      // Same version but a finished journal means we are talking to the new
      // process already (e.g. a rebuild that kept the version string).
      if (status.journal?.completed_at) return status.current_version
    } catch {
      // Expected while the process is down.
    }
  }
  return null
}

type UpgradeInstallPanelProps = {
  /** The release tag the update checker found. */
  targetVersion?: string | null
  className?: string
}

export function UpgradeInstallPanel(props: UpgradeInstallPanelProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const statusQuery = useUpgradeStatus()
  const [waitingForRestart, setWaitingForRestart] = useState(false)
  const status = statusQuery.data
  const target = props.targetVersion?.trim() || ''
  const staged = status?.journal && !status.journal.completed_at
  const stagedVersion = staged ? status.journal?.target_version : undefined
  const restarting = waitingForRestart || status?.phase === 'restarting'

  const installMutation = useMutation({
    mutationFn: (version: string) => installUpgrade(version),
    onSuccess: (_data, version) => {
      toast.success(t('Version {{version}} downloaded and verified', { version }))
      void queryClient.invalidateQueries({ queryKey: UPGRADE_STATUS_QUERY_KEY })
    },
    onError: (error: Error) => toast.error(error.message),
  })

  const restartMutation = useMutation({
    mutationFn: async () => {
      const before = status?.current_version ?? ''
      setWaitingForRestart(true)
      await restartForUpgrade()
      const after = await waitForRestart(before)
      setWaitingForRestart(false)
      if (!after) {
        throw new Error(
          t(
            'The server did not come back within two minutes. Check the container or service logs, and roll back if needed.'
          )
        )
      }
      // The new process is serving: tell it the upgrade is confirmed so it can
      // drop the retained previous binary.
      await confirmUpgradeReady().catch(() => undefined)
      return after
    },
    onSuccess: (version) => {
      toast.success(t('Upgraded to {{version}}', { version }))
      void queryClient.invalidateQueries({ queryKey: UPGRADE_STATUS_QUERY_KEY })
      void queryClient.invalidateQueries({ queryKey: statusQueryOptions.queryKey })
    },
    onError: (error: Error) => {
      setWaitingForRestart(false)
      toast.error(error.message)
    },
  })

  const rollbackMutation = useMutation({
    mutationFn: () => rollbackUpgrade(t('Rolled back from the upgrade panel')),
    onSuccess: () => {
      toast.success(t('Restored the previous build'))
      void queryClient.invalidateQueries({ queryKey: UPGRADE_STATUS_QUERY_KEY })
    },
    onError: (error: Error) => toast.error(error.message),
  })

  if (statusQuery.isLoading) {
    return (
      <div className='text-muted-foreground flex items-center gap-2 text-sm'>
        <Spinner aria-hidden='true' />
        {t('Checking upgrade support...')}
      </div>
    )
  }

  if (!status) {
    return (
      <Alert variant='destructive'>
        <AlertDescription>
          {t('Could not read the upgrade status.')}
        </AlertDescription>
      </Alert>
    )
  }

  return (
    <div className='space-y-3'>
      <dl className='grid gap-2 text-sm sm:grid-cols-3'>
        <div>
          <dt className='text-muted-foreground'>{t('Runs from')}</dt>
          <dd className='font-mono text-xs break-all'>
            {status.binary_path || t('Unknown')}
          </dd>
        </div>
        <div>
          <dt className='text-muted-foreground'>{t('Install mode')}</dt>
          <dd>{describeMode(status, t)}</dd>
        </div>
        <div>
          <dt className='text-muted-foreground'>{t('Program directory')}</dt>
          <dd>
            {status.writable ? t('Writable') : t('Read-only')}
          </dd>
        </div>
      </dl>

      {!status.supported && (
        <Alert variant='destructive'>
          <AlertDescription>{status.reason}</AlertDescription>
        </Alert>
      )}
      {status.supported && status.mode === 'container' && (
        <Alert>
          <AlertDescription>{status.reason}</AlertDescription>
        </Alert>
      )}
      {status.last_error && (
        <Alert variant='destructive'>
          <AlertDescription>{status.last_error}</AlertDescription>
        </Alert>
      )}
      {staged && (
        <Alert>
          <AlertDescription>
            {t('Version {{version}} is downloaded and verified, waiting for a restart.', {
              version: stagedVersion ?? '',
            })}
          </AlertDescription>
        </Alert>
      )}

      <div className='flex flex-wrap items-center gap-2'>
        {target && (
          <Button
            type='button'
            disabled={!status.supported || installMutation.isPending || restarting}
            onClick={() => installMutation.mutate(target)}
          >
            {installMutation.isPending
              ? t('Downloading...')
              : t('Download {{version}}', { version: target })}
          </Button>
        )}
        <Button
          type='button'
          variant={staged ? 'default' : 'outline'}
          disabled={!staged || restarting}
          onClick={() => restartMutation.mutate()}
        >
          {restarting ? (
            <>
              <Spinner data-icon='inline-start' aria-hidden='true' />
              {t('Restarting...')}
            </>
          ) : (
            t('Restart into it')
          )}
        </Button>
        <Button
          type='button'
          variant='ghost'
          disabled={!status.journal?.completed_at || rollbackMutation.isPending}
          onClick={() => rollbackMutation.mutate()}
        >
          {t('Roll back')}
        </Button>
      </div>
      <p className='text-muted-foreground text-xs'>
        {t(
          'The new build is swapped in only after its checksum matches the published checksums file. The previous build is kept as *.upgrade-previous until the new process reports ready.'
        )}
      </p>
    </div>
  )
}

function describeMode(
  status: UpgradeStatus,
  t: (key: string) => string
): string {
  switch (status.mode) {
    case 'binary':
      return t('Direct binary')
    case 'container':
      return t('Container')
    default:
      return t('Unsupported')
  }
}
