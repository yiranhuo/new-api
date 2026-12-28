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
import { useQuery } from '@tanstack/react-query'
import { ChevronDown, Plus, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useFormContext } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { MultiSelect } from '@/components/multi-select'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { ComboboxInput } from '@/components/ui/combobox-input'
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { requireServerSuccess } from '@/lib/server-error-message'

import { getAllModels, getChannels } from '../../api'
import type { ChannelFormValues } from '../../lib/channel-form'
import { channelsQueryKeys } from '../../lib/channel-actions'

type JsonObject = Record<string, unknown>

function asJsonObject(value: unknown): JsonObject | null {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) {
    return null
  }
  return value as JsonObject
}

function parseSignatureSwapJson(text: string | undefined): JsonObject | null {
  if (!text || text.trim() === '') return {}
  try {
    return asJsonObject(JSON.parse(text))
  } catch {
    return null
  }
}

function asArray(value: unknown): JsonObject[] {
  if (!Array.isArray(value)) return []
  return value.filter((item): item is JsonObject => asJsonObject(item) !== null)
}

function splitModels(models: string | undefined): string[] {
  return (models ?? '')
    .split(',')
    .map((model) => model.trim())
    .filter(Boolean)
}

function toNumber(value: string): number | undefined {
  if (value.trim() === '') return undefined
  const parsed = Number(value)
  return Number.isFinite(parsed) ? parsed : undefined
}

/** Per-channel Claude thinking-signature swap settings. */
export function ChannelSignatureSwapField(props: { disabled?: boolean }) {
  const { t } = useTranslation()
  const form = useFormContext<ChannelFormValues>()
  const [advancedOpen, setAdvancedOpen] = useState(false)

  const rawJson = form.watch('signature_swap_json')
  const data = parseSignatureSwapJson(rawJson)
  const invalidJson = data === null

  const channelsQuery = useQuery({
    queryKey: channelsQueryKeys.list({ page_size: 200 }),
    queryFn: async () => {
      const response = requireServerSuccess(
        await getChannels({ page_size: 200 })
      )
      return Array.isArray(response.data?.items) ? response.data.items : []
    },
  })
  const channels = channelsQuery.data ?? []

  const modelsQuery = useQuery({
    queryKey: ['channel_models'],
    queryFn: async () => requireServerSuccess(await getAllModels()),
  })
  const allModels = useMemo(
    () =>
      (modelsQuery.data?.data ?? [])
        .map((model) => model.id)
        .filter((id): id is string => Boolean(id)),
    [modelsQuery.data]
  )

  function writeSignatureSwap(next: JsonObject) {
    form.setValue('signature_swap_json', JSON.stringify(next, null, 2), {
      shouldDirty: true,
      shouldValidate: true,
    })
  }

  function updateSignatureSwap(patch: JsonObject) {
    if (!data) return
    writeSignatureSwap({ ...data, ...patch })
  }

  const sources = data ? asArray(data.sources) : []
  const tiers = data ? asArray(data.tiers) : []
  const configuredModels = data && Array.isArray(data.models) ? data.models : []
  const swappedModels = configuredModels.filter(
    (model): model is string => typeof model === 'string'
  )
  const modelOptions = [...new Set([...allModels, ...swappedModels])].map(
    (model) => ({ value: model, label: model })
  )

  function updateSource(index: number, patch: JsonObject) {
    const next = sources.map((source, sourceIndex) =>
      sourceIndex === index ? { ...source, ...patch } : source
    )
    updateSignatureSwap({ sources: next })
  }

  function updateTier(index: number, patch: JsonObject) {
    const next = tiers.map((tier, tierIndex) =>
      tierIndex === index ? { ...tier, ...patch } : tier
    )
    updateSignatureSwap({ tiers: next })
  }

  function addSource() {
    const firstChannel = channels[0]?.id
    updateSignatureSwap({
      sources: [
        ...sources,
        firstChannel
          ? { channel_id: firstChannel, priority: 100 }
          : { priority: 100 },
      ],
    })
  }

  function addTier() {
    updateSignatureSwap({
      tiers: [...tiers, { max_input_tokens: 0, max_tokens: 0 }],
    })
  }

  return (
    <div className='space-y-4'>
      <FormField
        control={form.control}
        name='signature_swap_enabled'
        render={({ field }) => (
          <FormItem className='flex items-center justify-between gap-4 px-4 py-3'>
            <div className='space-y-0.5'>
              <FormLabel>{t('Signature swap')}</FormLabel>
              <FormDescription>
                {t(
                  'Replace Claude thinking signatures with signatures minted by the source channels below, and restore the original signature when the client sends them back.'
                )}
              </FormDescription>
            </div>
            <FormControl>
              <Switch
                disabled={props.disabled}
                checked={field.value === true}
                onCheckedChange={field.onChange}
                onBlur={field.onBlur}
                name={field.name}
                ref={field.ref}
              />
            </FormControl>
          </FormItem>
        )}
      />
      <FormField
        control={form.control}
        name='signature_swap_prompt_source'
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t('Mint prompt source')}</FormLabel>
            <Select
              disabled={props.disabled}
              items={[
                { value: 'user', label: t('Last user message') },
                { value: 'math', label: t('Math question bank') },
              ]}
              onValueChange={field.onChange}
              value={field.value ?? 'user'}
            >
              <FormControl>
                <SelectTrigger aria-label={t('Mint prompt source')}>
                  <SelectValue />
                </SelectTrigger>
              </FormControl>
              <SelectContent alignItemWithTrigger={false}>
                <SelectGroup>
                  <SelectItem value='math'>
                    {t('Math question bank')}
                  </SelectItem>
                  <SelectItem value='user'>
                    {t('Last user message')}
                  </SelectItem>
                </SelectGroup>
              </SelectContent>
            </Select>
            <FormDescription>
              {t(
                'What the mint request asks the source to think about. The last user message sends the text of the final user turn; the math question bank picks a random question per tier. Minting is skipped when a user message exceeds the token limit.'
              )}
            </FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />
      {invalidJson ? (
        <p className='text-destructive text-sm'>
          {t('Fix the JSON to edit these settings.')}
        </p>
      ) : (
        <>
          <div className='space-y-2'>
            <Label>{t('Models to swap')}</Label>
            <MultiSelect
              options={modelOptions}
              selected={swappedModels}
              onChange={(models) => updateSignatureSwap({ models })}
              disabled={props.disabled}
              allowCreate
              createLabel={t('Add custom model "{{value}}"')}
              placeholder={t('Select models to swap')}
            />
            <p className='text-muted-foreground text-sm'>
              {t('Empty means every Claude model.')}
            </p>
          </div>
          <div className='space-y-2'>
            <div className='flex items-center justify-between'>
              <Label>{t('Source channels')}</Label>
            </div>
            <div className='space-y-2'>
              {sources.map((source, index) => {
                const channelId =
                  typeof source.channel_id === 'number'
                    ? source.channel_id
                    : undefined
                const selectedChannel = channels.find(
                  (channel) => channel.id === channelId
                )
                const sourceModels = splitModels(selectedChannel?.models)
                const modelOptionsForSource = [
                  ...new Set([
                    ...sourceModels,
                    typeof source.model === 'string' ? source.model : '',
                  ]),
                ].filter(Boolean)
                return (
                  <div
                    // eslint-disable-next-line react/no-array-index-key -- Rows are positional JSON entries; edits keep row identity by index.
                    key={`source-${index}-${String(source.channel_id ?? '')}`}
                    className='bg-muted/30 space-y-2 rounded-lg border p-3'
                  >
                    <div className='grid gap-2 sm:grid-cols-2'>
                      <Select
                        disabled={props.disabled}
                        items={channels.map((channel) => ({
                          value: String(channel.id),
                          label: `${channel.name} (#${channel.id})`,
                        }))}
                        value={channelId ? String(channelId) : undefined}
                        onValueChange={(value) =>
                          updateSource(index, {
                            channel_id: Number(value),
                          })
                        }
                      >
                        <SelectTrigger
                          className='w-full'
                          aria-label={t('Source channel')}
                        >
                          <SelectValue placeholder={t('Select a channel')} />
                        </SelectTrigger>
                        <SelectContent alignItemWithTrigger={false}>
                          <SelectGroup>
                            {channels.map((channel) => (
                              <SelectItem
                                key={channel.id}
                                value={String(channel.id)}
                              >
                                {channel.name} (#{channel.id})
                              </SelectItem>
                            ))}
                          </SelectGroup>
                        </SelectContent>
                      </Select>
                      <ComboboxInput
                        aria-label={t('Source model')}
                        options={modelOptionsForSource.map((model) => ({
                          value: model,
                          label: model,
                        }))}
                        value={
                          typeof source.model === 'string'
                            ? source.model
                            : ''
                        }
                        onValueChange={(value) =>
                          updateSource(index, { model: value })
                        }
                        placeholder={t('Empty uses the requested model')}
                        allowCustomValue
                        disabled={props.disabled}
                      />
                    </div>
                    <div className='flex flex-wrap items-end gap-3'>
                      <label className='flex flex-col gap-1 text-xs'>
                        <span className='text-muted-foreground'>
                          {t('Source priority')}
                        </span>
                        <Input
                          type='number'
                          className='w-24'
                          disabled={props.disabled}
                          value={
                            typeof source.priority === 'number'
                              ? source.priority
                              : 0
                          }
                          onChange={(event) =>
                            updateSource(index, {
                              priority: toNumber(event.target.value) ?? 0,
                            })
                          }
                        />
                      </label>
                      <label className='flex flex-col gap-1 text-xs'>
                        <span className='text-muted-foreground'>
                          {t('Source weight')}
                        </span>
                        <Input
                          type='number'
                          className='w-24'
                          disabled={props.disabled}
                          value={
                            typeof source.weight === 'number'
                              ? source.weight
                              : 0
                          }
                          onChange={(event) =>
                            updateSource(index, {
                              weight: toNumber(event.target.value) ?? 0,
                            })
                          }
                        />
                      </label>
                      <label className='flex flex-col gap-1 text-xs'>
                        <span className='text-muted-foreground'>
                          {t('Source max tokens')}
                        </span>
                        <Input
                          type='number'
                          className='w-28'
                          disabled={props.disabled}
                          value={
                            typeof source.max_tokens === 'number'
                              ? source.max_tokens
                              : 0
                          }
                          onChange={(event) =>
                            updateSource(index, {
                              max_tokens: toNumber(event.target.value) ?? 0,
                            })
                          }
                        />
                      </label>
                      <Button
                        type='button'
                        variant='ghost'
                        size='icon-sm'
                        className='ml-auto'
                        aria-label={t('Remove source')}
                        disabled={props.disabled}
                        onClick={() =>
                          updateSignatureSwap({
                            sources: sources.filter(
                              (_, sourceIndex) => sourceIndex !== index
                            ),
                          })
                        }
                      >
                        <Trash2 className='size-4' />
                      </Button>
                    </div>
                  </div>
                )
              })}
            </div>
            <Button
              type='button'
              variant='outline'
              size='sm'
              className='w-full'
              disabled={props.disabled}
              onClick={addSource}
            >
              <Plus className='mr-2 size-4' />
              {t('Add source')}
            </Button>
          </div>
          <div className='space-y-2'>
            <Label>{t('Tiers')}</Label>
            <div className='space-y-2'>
              {tiers.map((tier, index) => (
                <div
                  // eslint-disable-next-line react/no-array-index-key -- Rows are positional JSON entries; edits keep row identity by index.
                  key={`tier-${index}-${String(tier.max_input_tokens ?? '')}`}
                  className='bg-muted/30 space-y-2 rounded-lg border p-3'
                >
                  <div className='flex flex-wrap items-end gap-3'>
                    <label className='flex flex-col gap-1 text-xs'>
                      <span className='text-muted-foreground'>
                        {t('Max input tokens')}
                      </span>
                      <Input
                        type='number'
                        className='w-28'
                        disabled={props.disabled}
                        value={
                          typeof tier.max_input_tokens === 'number'
                            ? tier.max_input_tokens
                            : 0
                        }
                        onChange={(event) =>
                          updateTier(index, {
                            max_input_tokens:
                              toNumber(event.target.value) ?? 0,
                          })
                        }
                      />
                    </label>
                    <label className='flex flex-col gap-1 text-xs'>
                      <span className='text-muted-foreground'>
                        {t('Max tokens')}
                      </span>
                      <Input
                        type='number'
                        className='w-28'
                        disabled={props.disabled}
                        value={
                          typeof tier.max_tokens === 'number'
                            ? tier.max_tokens
                            : 0
                        }
                        onChange={(event) =>
                          updateTier(index, {
                            max_tokens: toNumber(event.target.value) ?? 0,
                          })
                        }
                      />
                    </label>
                    <Button
                      type='button'
                      variant='ghost'
                      size='icon-sm'
                      className='ml-auto'
                      aria-label={t('Remove tier')}
                      disabled={props.disabled}
                      onClick={() =>
                        updateSignatureSwap({
                          tiers: tiers.filter(
                            (_, tierIndex) => tierIndex !== index
                          ),
                        })
                      }
                    >
                      <Trash2 className='size-4' />
                    </Button>
                  </div>
                  <label className='flex flex-col gap-1 text-xs'>
                    <span className='text-muted-foreground'>
                      {t('Tier prompt')}
                    </span>
                    <Textarea
                      rows={2}
                      className='text-xs'
                      disabled={props.disabled}
                      value={typeof tier.prompt === 'string' ? tier.prompt : ''}
                      onChange={(event) =>
                        updateTier(index, { prompt: event.target.value })
                      }
                    />
                  </label>
                </div>
              ))}
            </div>
            <Button
              type='button'
              variant='outline'
              size='sm'
              className='w-full'
              disabled={props.disabled}
              onClick={addTier}
            >
              <Plus className='mr-2 size-4' />
              {t('Add tier')}
            </Button>
          </div>
        </>
      )}
      <Collapsible
        open={advancedOpen || invalidJson}
        onOpenChange={setAdvancedOpen}
      >
        <CollapsibleTrigger
          render={
            <Button
              type='button'
              variant='ghost'
              size='sm'
              className='w-full justify-start'
              disabled={props.disabled}
            />
          }
        >
          <ChevronDown className='mr-2 size-4' />
          {t('Advanced JSON')}
        </CollapsibleTrigger>
        <CollapsibleContent className='space-y-3 pt-2'>
          <FormField
            control={form.control}
            name='signature_swap_json'
            render={({ field }) => (
              <FormItem>
                <FormLabel>
                  {t('Signature swap configuration (JSON)')}
                </FormLabel>
                <FormControl>
                  <Textarea
                    placeholder='{"models":[],"sources":[{"channel_id":1,"model":"claude-opus-4-8","priority":100}],"tiers":[{"max_input_tokens":1024,"max_tokens":800}]}'
                    rows={8}
                    className='font-mono text-xs'
                    disabled={props.disabled}
                    {...field}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Sources are source channels used to mint signatures, ordered by priority then weight. Tiers pick the mint prompt and max_tokens by estimated input size. Empty models means every Claude model.'
                  )}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
        </CollapsibleContent>
      </Collapsible>
    </div>
  )
}
