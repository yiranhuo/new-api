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
 * server stores the flat `gateway_signature.<field>` keys.
 */
const signatureSchema = z.object({
  gateway_signature: z.object({
    enabled: z.boolean(),
    profile: z.string(),
    groups: z.string(),
    channels: z.string(),
  }),
})

type SignatureFormInput = z.input<typeof signatureSchema>
type SignatureFormValues = z.output<typeof signatureSchema>

type FlatSignatureDefaults = {
  'gateway_signature.enabled': boolean
  'gateway_signature.profile': string
  'gateway_signature.groups': string[]
  'gateway_signature.channels': number[]
}

const PROFILE_OPTIONS = [
  { value: 'claude', label: 'Claude Code (default)' },
  { value: 'chrome', label: 'Chrome' },
  { value: 'firefox', label: 'Firefox' },
  { value: 'safari', label: 'Safari' },
  { value: 'node', label: 'Node.js / SDK' },
]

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
  defaults: FlatSignatureDefaults
): SignatureFormInput => ({
  gateway_signature: {
    enabled: defaults['gateway_signature.enabled'],
    profile: defaults['gateway_signature.profile'] || 'claude',
    groups: (defaults['gateway_signature.groups'] ?? []).join(', '),
    channels: (defaults['gateway_signature.channels'] ?? []).join(', '),
  },
})

const normalizeFormValues = (
  values: SignatureFormValues
): FlatSignatureDefaults => ({
  'gateway_signature.enabled': values.gateway_signature.enabled,
  'gateway_signature.profile': values.gateway_signature.profile || 'claude',
  'gateway_signature.groups': parseTextList(values.gateway_signature.groups),
  'gateway_signature.channels': parseNumberList(
    values.gateway_signature.channels
  ),
})

interface Props {
  defaultValues: FlatSignatureDefaults
}

export function GatewaySignatureSection(props: Props) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()

  const formDefaults = useMemo(
    () => buildFormDefaults(props.defaultValues),
    [props.defaultValues]
  )

  const form = useForm<SignatureFormInput, unknown, SignatureFormValues>({
    resolver: zodResolver(signatureSchema),
    defaultValues: formDefaults,
  })

  const baselineRef = useRef<FlatSignatureDefaults>(props.defaultValues)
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

  const onSubmit = async (values: SignatureFormValues) => {
    const normalized = normalizeFormValues(values)
    const changedKeys = (
      Object.keys(normalized) as Array<keyof FlatSignatureDefaults>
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
      // would otherwise stringify them with Go's %v and store "[svip vip]".
      await updateOption.mutateAsync({
        key,
        value: Array.isArray(value) ? JSON.stringify(value) : value,
      })
    }

    baselineRef.current = normalized
    baselineSerializedRef.current = JSON.stringify(normalized)
    form.reset(buildFormDefaults(normalized))
  }

  const enabled = form.watch('gateway_signature.enabled')

  return (
    <SettingsSection title={t('Gateway signature')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updatePolicyPending(updateOption)}
          />
          <FormField
            control={form.control}
            name='gateway_signature.enabled'
            render={({ field }) => (
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <FormLabel>{t('Impersonate a client TLS fingerprint')}</FormLabel>
                  <FormDescription>
                    {t(
                      'Present a captured browser or SDK TLS handshake to the upstream instead of Go\'s default one. Upstreams that fingerprint JA3/JA4 stop treating the gateway as a bot. Off by default: it only matters for upstreams that fingerprint.'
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
            name='gateway_signature.profile'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Fingerprint profile')}</FormLabel>
                <FormControl>
                  <select
                    className='border-input h-9 w-full rounded-md border bg-transparent px-3 text-sm'
                    {...field}
                    disabled={!enabled}
                  >
                    {PROFILE_OPTIONS.map((option) => (
                      <option key={option.value} value={option.value}>
                        {option.label}
                      </option>
                    ))}
                  </select>
                </FormControl>
                <FormDescription>
                  {t(
                    'Which client to look like. A channel can override this in its own settings, and "off" disables impersonation for that channel.'
                  )}
                </FormDescription>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='gateway_signature.groups'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Groups')}</FormLabel>
                <FormControl>
                  <Input placeholder='svip, vip' {...field} disabled={!enabled} />
                </FormControl>
                <FormDescription>
                  {t(
                    'Comma-separated user groups this applies to. Leave empty to apply to every group.'
                  )}
                </FormDescription>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='gateway_signature.channels'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Channel IDs')}</FormLabel>
                <FormControl>
                  <Input placeholder='1, 5, 12' {...field} disabled={!enabled} />
                </FormControl>
                <FormDescription>
                  {t(
                    'Comma-separated channel IDs this applies to. Leave empty to apply to every channel.'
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

function updatePolicyPending(updateOption: { isPending: boolean }): boolean {
  return updateOption.isPending
}
