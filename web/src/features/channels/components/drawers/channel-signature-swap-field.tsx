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
import { useFormContext } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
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

import type { ChannelFormValues } from '../../lib/channel-form'

/** Per-channel Claude thinking-signature swap settings. */
export function ChannelSignatureSwapField(props: { disabled?: boolean }) {
  const { t } = useTranslation()
  const form = useFormContext<ChannelFormValues>()

  return (
    <div className='space-y-3 border-t pt-4'>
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
                { value: 'math', label: t('Math question bank') },
                { value: 'user', label: t('Last user message') },
              ]}
              onValueChange={field.onChange}
              value={field.value ?? 'math'}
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
                'What the mint request asks the source to think about. The math question bank picks a random question per tier; the last user message sends the text of the final user turn, falling back to the math bank when it is too short, and skips minting when it exceeds the token limit.'
              )}
            </FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />
      <FormField
        control={form.control}
        name='signature_swap_json'
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t('Signature swap configuration (JSON)')}</FormLabel>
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
    </div>
  )
}
