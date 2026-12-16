/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.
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
  FormLabel,
} from '@/components/ui/form'
import { Switch } from '@/components/ui/switch'

import {
  SettingsForm,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'

const userChannelRoutingSchema = z.object({
  user_channel_routing: z.object({
    fallback_to_default: z.boolean(),
  }),
})

type FormInput = z.input<typeof userChannelRoutingSchema>
type FormValues = z.output<typeof userChannelRoutingSchema>

type FlatDefaults = {
  'user_channel_routing.fallback_to_default': boolean
}

const buildDefaults = (defaults: FlatDefaults): FormInput => ({
  user_channel_routing: {
    fallback_to_default: defaults['user_channel_routing.fallback_to_default'],
  },
})

interface Props {
  defaultValues: FlatDefaults
}

export function UserChannelRoutingSection(props: Props) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()

  const formDefaults = useMemo(
    () => buildDefaults(props.defaultValues),
    [props.defaultValues]
  )

  const form = useForm<FormInput, unknown, FormValues>({
    resolver: zodResolver(userChannelRoutingSchema),
    defaultValues: formDefaults,
  })

  const baselineRef = useRef<FlatDefaults>(props.defaultValues)
  const baselineSerializedRef = useRef<string>(
    JSON.stringify(props.defaultValues)
  )

  useEffect(() => {
    const serialized = JSON.stringify(props.defaultValues)
    if (serialized === baselineSerializedRef.current) return
    baselineRef.current = props.defaultValues
    baselineSerializedRef.current = serialized
    form.reset(buildDefaults(props.defaultValues))
  }, [props.defaultValues, form])

  const onSubmit = async (values: FormValues) => {
    const nextValue = values.user_channel_routing.fallback_to_default
    if (
      nextValue === baselineRef.current['user_channel_routing.fallback_to_default']
    ) {
      toast.info(t('No changes to save'))
      return
    }

    await updateOption.mutateAsync({
      key: 'user_channel_routing.fallback_to_default',
      value: nextValue,
    })

    const nextDefaults: FlatDefaults = {
      'user_channel_routing.fallback_to_default': nextValue,
    }
    baselineRef.current = nextDefaults
    baselineSerializedRef.current = JSON.stringify(nextDefaults)
    form.reset(buildDefaults(nextDefaults))
  }

  return (
    <SettingsSection title={t('User Channel Routing')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOption.isPending}
          />
          <FormField
            control={form.control}
            name='user_channel_routing.fallback_to_default'
            render={({ field }) => (
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <FormLabel>
                    {t('Fallback to default pool when assigned channels are unavailable')}
                  </FormLabel>
                  <FormDescription>
                    {t(
                      'When off (strict mode), users with assigned channels receive 503 if all of their assigned channels are disabled or unavailable. When on, requests fall back to non-exclusive channels in the same group.'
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
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
