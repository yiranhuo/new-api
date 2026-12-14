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
import { zodResolver } from '@hookform/resolvers/zod'
import { useEffect, useMemo, useRef } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as z from 'zod'

import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'

import {
  SettingsForm,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'

const requestDumpSchema = z.object({
  request_dump: z.object({
    enabled: z.boolean(),
    directory: z.string(),
    channels: z.string(),
    groups: z.string(),
    max_body_bytes: z.coerce.number().int().min(1024),
    include_usage: z.boolean(),
    retention_days: z.coerce.number().int().min(0),
  }),
})

type RequestDumpFormInput = z.input<typeof requestDumpSchema>
type RequestDumpFormValues = z.output<typeof requestDumpSchema>

type FlatRequestDumpDefaults = {
  'request_dump.enabled': boolean
  'request_dump.directory': string
  'request_dump.channels': number[]
  'request_dump.groups': string[]
  'request_dump.max_body_bytes': number
  'request_dump.include_usage': boolean
  'request_dump.retention_days': number
}

const parseNumberList = (raw: string): number[] =>
  raw
    .split(/[\s,，]+/)
    .map((item) => item.trim())
    .filter(Boolean)
    .map((item) => Number(item))
    .filter((item) => Number.isInteger(item) && item > 0)

const parseTextList = (raw: string): string[] =>
  raw
    .split(/[\s,，]+/)
    .map((item) => item.trim())
    .filter(Boolean)

const buildFormDefaults = (
  defaults: FlatRequestDumpDefaults
): RequestDumpFormInput => ({
  request_dump: {
    enabled: defaults['request_dump.enabled'],
    directory: defaults['request_dump.directory'],
    channels: (defaults['request_dump.channels'] ?? []).join(', '),
    groups: (defaults['request_dump.groups'] ?? []).join(', '),
    max_body_bytes: defaults['request_dump.max_body_bytes'],
    include_usage: defaults['request_dump.include_usage'],
    retention_days: defaults['request_dump.retention_days'],
  },
})

const normalizeFormValues = (
  values: RequestDumpFormValues
): FlatRequestDumpDefaults => ({
  'request_dump.enabled': values.request_dump.enabled,
  'request_dump.directory': values.request_dump.directory,
  'request_dump.channels': parseNumberList(values.request_dump.channels),
  'request_dump.groups': parseTextList(values.request_dump.groups),
  'request_dump.max_body_bytes': values.request_dump.max_body_bytes,
  'request_dump.include_usage': values.request_dump.include_usage,
  'request_dump.retention_days': values.request_dump.retention_days,
})

interface Props {
  defaultValues: FlatRequestDumpDefaults
}

export function RequestDumpSection(props: Props) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()

  const formDefaults = useMemo(
    () => buildFormDefaults(props.defaultValues),
    [props.defaultValues]
  )

  const form = useForm<RequestDumpFormInput, unknown, RequestDumpFormValues>({
    resolver: zodResolver(requestDumpSchema),
    defaultValues: formDefaults,
  })

  const baselineRef = useRef<FlatRequestDumpDefaults>(props.defaultValues)
  const baselineSerializedRef = useRef<string>(
    JSON.stringify(props.defaultValues)
  )

  useEffect(() => {
    const serialized = JSON.stringify(props.defaultValues)
    if (serialized === baselineSerializedRef.current) return
    baselineRef.current = props.defaultValues
    baselineSerializedRef.current = serialized
    form.reset(buildFormDefaults(props.defaultValues))
  }, [props.defaultValues, form])

  const onSubmit = async (values: RequestDumpFormValues) => {
    const normalized = normalizeFormValues(values)
    const changedKeys = (
      Object.keys(normalized) as Array<keyof FlatRequestDumpDefaults>
    ).filter(
      (key) =>
        JSON.stringify(normalized[key]) !==
        JSON.stringify(baselineRef.current[key])
    )

    if (changedKeys.length === 0) {
      toast.info(t('No changes to save'))
      return
    }

    for (const key of changedKeys) {
      const value = normalized[key]
      await updateOption.mutateAsync({
        key,
        value: Array.isArray(value) ? JSON.stringify(value) : value,
      })
    }

    baselineRef.current = normalized
    baselineSerializedRef.current = JSON.stringify(normalized)
    form.reset(buildFormDefaults(normalized))
  }

  const enabled = form.watch('request_dump.enabled')

  return (
    <SettingsSection title={t('Request archive')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOption.isPending}
          />
          <FormField
            control={form.control}
            name='request_dump.enabled'
            render={({ field }) => (
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <FormLabel>{t('Archive every exchange to disk')}</FormLabel>
                  <FormDescription>
                    {t(
                      'Write the prompt the user sent, the reply the model produced, and the token breakdown to one JSON file per request. Useful for auditing and for replaying a conversation; off by default because it stores user content.'
                    )}
                  </FormDescription>
                </SettingsSwitchContent>
                <FormControl>
                  <Switch
                    checked={field.value}
                    onCheckedChange={field.onChange}
                  />
                </FormControl>
              </SettingsSwitchItem>
            )}
          />
          <FormField
            control={form.control}
            name='request_dump.directory'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Directory')}</FormLabel>
                <FormControl>
                  <Input placeholder='./logs/request-dump' {...field} disabled={!enabled} />
                </FormControl>
                <FormDescription>
                  {t(
                    'Absolute path, or relative to the process working directory. In the official container /data is the persistent volume.'
                  )}
                </FormDescription>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='request_dump.max_body_bytes'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Max body size (bytes)')}</FormLabel>
                <FormControl>
                  <Input
                  type='number'
                  value={String(field.value ?? '')}
                  onChange={(event) => field.onChange(event.target.value)}
                  onBlur={field.onBlur}
                  name={field.name}
                  ref={field.ref}
                  disabled={!enabled}
                />
                </FormControl>
                <FormDescription>
                  {t(
                    'Bodies larger than this are truncated in the file and flagged rather than dropped, so one huge prompt cannot fill the disk.'
                  )}
                </FormDescription>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='request_dump.retention_days'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Keep for (days)')}</FormLabel>
                <FormControl>
                  <Input
                    type='number'
                    value={String(field.value ?? '')}
                    onChange={(event) => field.onChange(event.target.value)}
                    onBlur={field.onBlur}
                    name={field.name}
                    ref={field.ref}
                    disabled={!enabled}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Archived files older than this are deleted once an hour. 0 keeps everything forever, which fills the disk if nobody prunes it.'
                  )}
                </FormDescription>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='request_dump.groups'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Groups')}</FormLabel>
                <FormControl>
                  <Input placeholder='svip, vip' {...field} disabled={!enabled} />
                </FormControl>
                <FormDescription>
                  {t('Leave empty to archive every group.')}
                </FormDescription>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='request_dump.channels'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Channel IDs')}</FormLabel>
                <FormControl>
                  <Input placeholder='1, 5, 12' {...field} disabled={!enabled} />
                </FormControl>
                <FormDescription>
                  {t('Leave empty to archive every channel.')}
                </FormDescription>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='request_dump.include_usage'
            render={({ field }) => (
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <FormLabel>{t('Include token usage')}</FormLabel>
                  <FormDescription>
                    {t('Record prompt, completion and cache token counts with each entry.')}
                  </FormDescription>
                </SettingsSwitchContent>
                <FormControl>
                  <Switch
                    checked={field.value}
                    onCheckedChange={field.onChange}
                    disabled={!enabled}
                  />
                </FormControl>
              </SettingsSwitchItem>
            )}
          />
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
