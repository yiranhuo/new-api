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

/**
 * react-hook-form treats a dotted `name` as a nested path, so the form state is
 * modelled with nested objects and flattened again right before saving. The
 * server stores the flat `force_upstream_stream.<field>` keys.
 */
const forceStreamSchema = z.object({
  force_upstream_stream: z.object({
    enabled: z.boolean(),
    exclude_channels: z.string(),
    include_models: z.string(),
  }),
})

type ForceStreamFormInput = z.input<typeof forceStreamSchema>
type ForceStreamFormValues = z.output<typeof forceStreamSchema>

type FlatForceStreamDefaults = {
  'force_upstream_stream.enabled': boolean
  'force_upstream_stream.exclude_channels': number[]
  'force_upstream_stream.include_models': string[]
}

const toListText = (values: number[] | string[] | undefined): string =>
  (values ?? []).join(', ')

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
  defaults: FlatForceStreamDefaults
): ForceStreamFormInput => ({
  force_upstream_stream: {
    enabled: defaults['force_upstream_stream.enabled'],
    exclude_channels: toListText(
      defaults['force_upstream_stream.exclude_channels']
    ),
    include_models: toListText(defaults['force_upstream_stream.include_models']),
  },
})

const normalizeFormValues = (
  values: ForceStreamFormValues
): FlatForceStreamDefaults => ({
  'force_upstream_stream.enabled': values.force_upstream_stream.enabled,
  'force_upstream_stream.exclude_channels': parseNumberList(
    values.force_upstream_stream.exclude_channels
  ),
  'force_upstream_stream.include_models': parseTextList(
    values.force_upstream_stream.include_models
  ),
})

interface Props {
  defaultValues: FlatForceStreamDefaults
}

export function ForceUpstreamStreamSection(props: Props) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()

  const formDefaults = useMemo(
    () => buildFormDefaults(props.defaultValues),
    [props.defaultValues]
  )

  const form = useForm<ForceStreamFormInput, unknown, ForceStreamFormValues>({
    resolver: zodResolver(forceStreamSchema),
    defaultValues: formDefaults,
  })

  const baselineRef = useRef<FlatForceStreamDefaults>(props.defaultValues)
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

  const onSubmit = async (values: ForceStreamFormValues) => {
    const normalized = normalizeFormValues(values)
    const changedKeys = (
      Object.keys(normalized) as Array<keyof FlatForceStreamDefaults>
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
      // Slice fields travel as a JSON array string; the scalar option handler
      // would otherwise stringify them with Go's %v and store "[1 5]".
      await updateOption.mutateAsync({
        key,
        value: Array.isArray(value) ? JSON.stringify(value) : value,
      })
    }

    baselineRef.current = normalized
    baselineSerializedRef.current = JSON.stringify(normalized)
    form.reset(buildFormDefaults(normalized))
  }

  return (
    <SettingsSection title={t('Pre-stream compatibility')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOption.isPending}
          />
          <FormField
            control={form.control}
            name='force_upstream_stream.enabled'
            render={({ field }) => (
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <FormLabel>{t('Stream upstream, aggregate downstream')}</FormLabel>
                  <FormDescription>
                    {t(
                      'Send non-stream chat requests to the upstream as SSE, then fold the chunks back into one synchronous JSON reply. Use it when an upstream sits behind a proxy that drops long silent requests (Cloudflare 524 after about 100 seconds). The client still receives a normal non-stream response.'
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
            name='force_upstream_stream.exclude_channels'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Excluded channel IDs')}</FormLabel>
                <FormControl>
                  <Input
                    placeholder='1, 5, 12'
                    {...field}
                    disabled={!form.watch('force_upstream_stream.enabled')}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Comma-separated channel IDs that keep the caller\'s own stream choice. Leave empty to apply to every channel.'
                  )}
                </FormDescription>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='force_upstream_stream.include_models'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Model patterns')}</FormLabel>
                <FormControl>
                  <Input
                    placeholder='claude-*, gpt-*'
                    {...field}
                    disabled={!form.watch('force_upstream_stream.enabled')}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Comma-separated patterns matched against the requested and upstream model name. Supports a leading or trailing "*". Leave empty to match every model.'
                  )}
                </FormDescription>
              </FormItem>
            )}
          />
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
