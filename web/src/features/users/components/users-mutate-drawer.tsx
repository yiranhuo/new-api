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
import { useQuery } from '@tanstack/react-query'
import { Pencil, Search, X } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  SideDrawerSection,
  sideDrawerContentClassName,
  sideDrawerFooterClassName,
  sideDrawerFormClassName,
  sideDrawerHeaderClassName,
} from '@/components/drawer-layout'
import { PasswordInput } from '@/components/password-input'
import { PasswordStrength } from '@/components/password-strength'
import { PermissionMatrix } from '@/components/permission-matrix'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Combobox } from '@/components/ui/combobox'
import {
  Form,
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
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Textarea } from '@/components/ui/textarea'
import { getChannels } from '@/features/channels/api'
import { CHANNEL_STATUS } from '@/features/channels/constants'
import type { Channel } from '@/features/channels/types'
import { DraftNumberInput } from '@/features/system-settings/models/draft-number-input'
import {
  ADMIN_PERMISSION_ACTIONS,
  ADMIN_PERMISSION_RESOURCES,
  EMPTY_PERMISSION_CATALOG,
  hasPermission,
  normalizeAdminPermissions,
  type AdminPermissionMatrix,
} from '@/lib/admin-permissions'
import { getCurrencyDisplay, getCurrencyLabel } from '@/lib/currency'
import { formatNumber, formatQuota, parseQuotaFromDollars } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { accountPasswordSchema } from '@/lib/password-policy'
import { ROLE } from '@/lib/roles'
import { AuthOperationError } from '@/lib/secure-verification'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import {
  createUser,
  updateUser,
  getUser,
  getGroups,
  getPermissionCatalog,
  getUserChannelRoutes,
  updateUserChannelRoutes,
  type UserChannelRouteChannelSummary,
} from '../api'
import {
  BINDING_FIELDS,
  DEFAULT_GROUP,
  ERROR_MESSAGES,
  SUCCESS_MESSAGES,
} from '../constants'
import {
  userFormSchema,
  type UserFormValues,
  USER_FORM_DEFAULT_VALUES,
  transformFormDataToPayload,
  transformUserToFormDefaults,
} from '../lib'
import type { User } from '../types'
import { UserQuotaDialog } from './user-quota-dialog'
import { useUsers } from './users-provider'

type UsersMutateDrawerProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  currentRow?: User
}

export function UsersMutateDrawer({
  open,
  onOpenChange,
  currentRow,
}: UsersMutateDrawerProps) {
  const { t } = useTranslation()
  const isUpdate = !!currentRow
  const { triggerRefresh, requestVerification } = useUsers()
  const currentUser = useAuthStore((s) => s.auth.user)
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [quotaDialogOpen, setQuotaDialogOpen] = useState(false)
  const [userGroupAccessSupported, setUserGroupAccessSupported] =
    useState(false)
  const [userGroupDefaultRates, setUserGroupDefaultRates] = useState<
    Record<string, number>
  >({})
  // Channel routing state (user -> assigned channels)
  const [selectedChannelIds, setSelectedChannelIds] = useState<number[]>([])
  const [initialChannelIds, setInitialChannelIds] = useState<number[]>([])
  const [assignedChannelSummaries, setAssignedChannelSummaries] = useState<
    Record<number, UserChannelRouteChannelSummary>
  >({})
  const [channelGroupFilter, setChannelGroupFilter] = useState<string>('all')
  const [channelSearch, setChannelSearch] = useState('')
  const [candidateChannels, setCandidateChannels] = useState<Channel[]>([])
  const [loadingChannels, setLoadingChannels] = useState(false)
  // Matrix as loaded from the server; an unchanged matrix is not resubmitted so
  // routine edits of an administrator do not require step-up verification.
  const loadedPermissions = useRef<AdminPermissionMatrix | undefined>(undefined)

  // Fetch groups
  const { data: groupsData, refetch: refetchGroups } = useQuery({
    queryKey: ['groups'],
    queryFn: async () => requireServerSuccess(await getGroups()),
    staleTime: 5 * 60 * 1000,
  })

  const groups = groupsData?.data || []

  useEffect(() => {
    if (open) void refetchGroups()
  }, [open, refetchGroups])

  // Permission catalog is owned by the backend; fetched once and reused.
  const { data: permissionCatalog = EMPTY_PERMISSION_CATALOG } = useQuery({
    queryKey: ['admin-permission-catalog'],
    queryFn: async () => requireServerSuccess(await getPermissionCatalog()),
    staleTime: 5 * 60 * 1000,
  })

  const form = useForm<UserFormValues>({
    resolver: zodResolver(userFormSchema),
    defaultValues: USER_FORM_DEFAULT_VALUES,
  })

  // Load existing data when updating
  useEffect(() => {
    if (open && isUpdate && currentRow) {
      setUserGroupAccessSupported(false)
      setUserGroupDefaultRates({})
      setChannelSearch('')
      setChannelGroupFilter(currentRow.group || 'all')
      // For update, fetch fresh data
      getUser(currentRow.id)
        .then((result) => {
          if (result.success && result.data) {
            loadedPermissions.current = result.data.admin_permissions
            setUserGroupAccessSupported(
              result.data.group_access_supported === true
            )
            setUserGroupDefaultRates(result.data.group_default_rates ?? {})
            form.reset(transformUserToFormDefaults(result.data))
            if (result.data.group) {
              setChannelGroupFilter(result.data.group)
            }
          } else {
            handleServerError(result, t('Failed to load'))
          }
        })
        .catch((error) => handleServerError(error, t('Failed to load')))

      getUserChannelRoutes(currentRow.id)
        .then((res) => {
          if (res?.success && res.data) {
            const ids = res.data.channel_ids || []
            setSelectedChannelIds(ids)
            setInitialChannelIds(ids)
            const map: Record<number, UserChannelRouteChannelSummary> = {}
            for (const ch of res.data.channels || []) {
              map[ch.id] = ch
            }
            setAssignedChannelSummaries(map)
          } else {
            setSelectedChannelIds([])
            setInitialChannelIds([])
            setAssignedChannelSummaries({})
          }
        })
        .catch(() => {
          setSelectedChannelIds([])
          setInitialChannelIds([])
          setAssignedChannelSummaries({})
        })
    } else if (open && !isUpdate) {
      // For create, reset to defaults
      setUserGroupAccessSupported(false)
      setUserGroupDefaultRates({})
      form.reset(USER_FORM_DEFAULT_VALUES)
      setSelectedChannelIds([])
      setInitialChannelIds([])
      setAssignedChannelSummaries({})
    }
  }, [open, isUpdate, currentRow, form, t])

  // Load candidate channels for the selected group in update mode
  useEffect(() => {
    if (!open || !isUpdate) return
    let cancelled = false
    setLoadingChannels(true)
    void getChannels({
      group: channelGroupFilter === 'all' ? undefined : channelGroupFilter,
      p: 1,
      page_size: 200,
    })
      .then((res) => {
        if (cancelled) return
        if (res?.success && res.data?.items) {
          setCandidateChannels(res.data.items)
        } else {
          setCandidateChannels([])
        }
      })
      .catch(() => {
        if (!cancelled) setCandidateChannels([])
      })
      .finally(() => {
        if (!cancelled) setLoadingChannels(false)
      })
    return () => {
      cancelled = true
    }
  }, [open, isUpdate, channelGroupFilter])

  const filteredCandidateChannels = useMemo(() => {
    const kw = channelSearch.trim().toLowerCase()
    if (!kw) return candidateChannels
    return candidateChannels.filter(
      (ch) =>
        ch.name.toLowerCase().includes(kw) ||
        String(ch.id).includes(kw) ||
        (ch.group || '').toLowerCase().includes(kw)
    )
  }, [candidateChannels, channelSearch])

  const channelRoutesDirty = useMemo(() => {
    const a = [...selectedChannelIds].sort((x, y) => x - y)
    const b = [...initialChannelIds].sort((x, y) => x - y)
    if (a.length !== b.length) return true
    return a.some((val, idx) => val !== b[idx])
  }, [selectedChannelIds, initialChannelIds])

  const toggleAssignedChannel = (ch: {
    id: number
    name: string
    type: number
    group: string
    status: number
  }) => {
    setSelectedChannelIds((prev) =>
      prev.includes(ch.id)
        ? prev.filter((id) => id !== ch.id)
        : [...prev, ch.id]
    )
    setAssignedChannelSummaries((prev) => ({
      ...prev,
      [ch.id]: prev[ch.id] ?? {
        id: ch.id,
        name: ch.name,
        type: ch.type,
        group: ch.group,
        status: ch.status,
      },
    }))
  }

  const { meta: currencyMeta } = getCurrencyDisplay()
  const currencyLabel = getCurrencyLabel()
  const tokensOnly = currencyMeta.kind === 'tokens'

  const selectedPrimaryGroup = form.watch('group') ?? DEFAULT_GROUP
  const inheritedUserGroups =
    groupsData?.inherited_groups?.[selectedPrimaryGroup] ?? []
  const selectedUserGroups = form.watch('allowed_groups') ?? []
  const userGroupRates = form.watch('group_rates') ?? {}
  const currentQuotaRaw = form.watch('quota_dollars') || 0
  const selectedRole = form.watch('role')
  const canEditAdminPermissions = currentUser?.role === ROLE.SUPER_ADMIN
  const targetIsAdmin = (selectedRole ?? currentRow?.role ?? 0) >= ROLE.ADMIN

  const onSubmit = async (data: UserFormValues) => {
    if (!isUpdate || data.password) {
      if (!accountPasswordSchema.safeParse(data.password ?? '').success) {
        form.setError('password', {
          type: 'manual',
          message: t('Password must contain between 8 and 128 characters.'),
        })
        return
      }
    }

    setIsSubmitting(true)
    try {
      const payload = transformFormDataToPayload(
        data,
        currentRow?.id,
        permissionCatalog
      )
      if (
        isUpdate &&
        payload.admin_permissions &&
        JSON.stringify(payload.admin_permissions) ===
          JSON.stringify(
            normalizeAdminPermissions(
              loadedPermissions.current,
              permissionCatalog
            )
          )
      ) {
        delete payload.admin_permissions
      }
      // Resetting a password, rewriting admin permissions, or creating an
      // administrator changes who can sign in or what they may do.
      let proofToken: string | undefined
      if (isUpdate && currentRow) {
        if (payload.password || payload.admin_permissions) {
          const proof = await requestVerification({
            scope: 'admin.user.update',
            context: { user_id: currentRow.id },
            title: t('Verify to update user credentials'),
            description: t(
              'Confirm your identity before changing the account {{username}}.',
              { username: currentRow.username }
            ),
          })
          if (!proof) return
          proofToken = proof.proof_token
        }
      } else if ((payload.role ?? 0) >= ROLE.ADMIN) {
        const proof = await requestVerification({
          scope: 'admin.user.create',
          context: { role: payload.role ?? ROLE.ADMIN },
          title: t('Verify to create administrator'),
          description: t(
            'Confirm your identity before creating an administrator account.'
          ),
        })
        if (!proof) return
        proofToken = proof.proof_token
      }
      const result = isUpdate
        ? await updateUser(
            payload as typeof payload & { id: number },
            proofToken
          )
        : await createUser(payload, proofToken)

      if (result.success) {
        if (isUpdate && currentRow && channelRoutesDirty) {
          const routeRes = await updateUserChannelRoutes(
            currentRow.id,
            selectedChannelIds
          )
          if (!routeRes.success) {
            handleServerError(
              routeRes,
              t('Failed to update user channel routing')
            )
            // The user record itself was already saved; refresh so the table
            // reflects the updated fields and the drawer can be retried.
            triggerRefresh()
            return
          }
        }
        toast.success(
          isUpdate
            ? t(SUCCESS_MESSAGES.USER_UPDATED)
            : t(SUCCESS_MESSAGES.USER_CREATED)
        )
        onOpenChange(false)
        triggerRefresh()
      } else {
        handleServerError(result, t(ERROR_MESSAGES.CREATE_FAILED))
      }
    } catch (error) {
      handleServerError(
        AuthOperationError.from(error),
        t(ERROR_MESSAGES.UNEXPECTED)
      )
    } finally {
      setIsSubmitting(false)
    }
  }

  const refreshUserData = async () => {
    if (!currentRow) return
    try {
      const result = requireServerSuccess(await getUser(currentRow.id))
      if (result.success && result.data) {
        loadedPermissions.current = result.data.admin_permissions
        form.reset(transformUserToFormDefaults(result.data))
      }
      triggerRefresh()
    } catch (error) {
      handleServerError(error, t('Failed to load'))
    }
  }

  return (
    <>
      <Sheet
        open={open}
        onOpenChange={(v) => {
          onOpenChange(v)
          if (!v) {
            form.reset()
          }
        }}
      >
        <SheetContent
          className={sideDrawerContentClassName('sm:max-w-[600px]')}
        >
          <SheetHeader className={sideDrawerHeaderClassName()}>
            <SheetTitle>
              {isUpdate ? t('Update') : t('Create')} {t('User')}
            </SheetTitle>
            <SheetDescription>
              {isUpdate
                ? t('Update the user by providing necessary info.')
                : t('Add a new user by providing necessary info.')}
            </SheetDescription>
          </SheetHeader>
          <Form {...form}>
            <form
              id='user-form'
              onSubmit={form.handleSubmit(onSubmit)}
              className={sideDrawerFormClassName()}
            >
              {/* Basic Information */}
              <SideDrawerSection>
                <h3 className='text-sm font-medium'>
                  {t('Basic Information')}
                </h3>

                <FormField
                  control={form.control}
                  name='username'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Username')}</FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          placeholder={t('Enter username')}
                          disabled={isUpdate}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                {!isUpdate && (
                  <FormField
                    control={form.control}
                    name='role'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Role')}</FormLabel>
                        <Select
                          items={[
                            { value: '1', label: t('Common User') },
                            { value: '10', label: t('Admin') },
                          ]}
                          onValueChange={(value) =>
                            value !== null &&
                            field.onChange(Number.parseInt(value))
                          }
                          value={String(field.value)}
                        >
                          <FormControl>
                            <SelectTrigger>
                              <SelectValue placeholder={t('Select a role')} />
                            </SelectTrigger>
                          </FormControl>
                          <SelectContent alignItemWithTrigger={false}>
                            <SelectGroup>
                              <SelectItem value='1'>
                                {t('Common User')}
                              </SelectItem>
                              <SelectItem value='10'>{t('Admin')}</SelectItem>
                            </SelectGroup>
                          </SelectContent>
                        </Select>
                        <FormDescription>
                          {t("Set the user's role (cannot be Root)")}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                )}

                <FormField
                  control={form.control}
                  name='display_name'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Display Name')}</FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          placeholder={t('Enter display name')}
                        />
                      </FormControl>
                      <FormDescription>
                        {t('Leave empty to use username')}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='password'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Password')}</FormLabel>
                      <FormControl
                        describedBy={
                          !isUpdate || field.value
                            ? 'user-password-strength'
                            : undefined
                        }
                      >
                        <PasswordInput
                          {...field}
                          value={field.value ?? ''}
                          autoComplete='new-password'
                          placeholder={
                            isUpdate
                              ? t('Leave empty to keep unchanged')
                              : t('Enter password (8–128 characters)')
                          }
                        />
                      </FormControl>
                      <PasswordStrength
                        id='user-password-strength'
                        value={field.value ?? ''}
                        quietWhenEmpty={isUpdate}
                      />
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </SideDrawerSection>

              {/* Group & Quota Settings (Update only) */}
              {isUpdate && (
                <SideDrawerSection>
                  <h3 className='text-sm font-medium'>{t('Group & Quota')}</h3>

                  <FormField
                    control={form.control}
                    name='group'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Group')}</FormLabel>
                        <FormControl>
                          <Combobox
                            options={groups.map((group) => ({
                              value: group,
                              label: group,
                            }))}
                            onValueChange={field.onChange}
                            value={field.value}
                            className='w-full'
                            placeholder={t('Select a group')}
                          />
                        </FormControl>
                        <FormDescription>
                          {t(
                            'The primary group controls inherited access and default billing ratios. Additional group grants are listed below.'
                          )}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='price_ratio'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('User Price Ratio')}</FormLabel>
                        <FormControl>
                          <DraftNumberInput
                            min={0}
                            step='any'
                            value={
                              field.value && field.value > 0 ? field.value : ''
                            }
                            onValueChange={(next) => {
                              field.onChange(next >= 0 ? next : 0)
                            }}
                            onBlur={field.onBlur}
                            placeholder={t('Follow group default (0)')}
                          />
                        </FormControl>
                        <FormDescription>
                          {t(
                            'Overrides the group billing ratio for this user (e.g. 1.5 means 1.5x). Leave empty or 0 to use the group default.'
                          )}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  {userGroupAccessSupported && (
                    <div className='space-y-3'>
                      <div>
                        <Label>{t('User group access')}</Label>
                        <p className='text-muted-foreground mt-1 text-sm'>
                          {t(
                            'Checked groups are available to this user. Access inherited from public or primary-group rules is checked and locked. Change those rules to revoke inherited access. Other checkboxes manage direct user grants.'
                          )}
                        </p>
                      </div>
                      <div className='max-h-56 space-y-2 overflow-y-auto rounded-md border p-3'>
                        {groups
                          .filter((group) => group !== 'auto')
                          .map((group) => {
                            const inherited =
                              inheritedUserGroups.includes(group)
                            const selected =
                              inherited || selectedUserGroups.includes(group)
                            const customRate = userGroupRates[group]
                            return (
                              <div
                                key={group}
                                className='flex flex-wrap items-center gap-3 border-b pb-2 last:border-b-0 last:pb-0'
                              >
                                <label className='flex min-w-40 flex-1 items-center gap-2 text-sm'>
                                  <Checkbox
                                    checked={selected}
                                    disabled={inherited}
                                    className='data-disabled:cursor-not-allowed data-disabled:opacity-60'
                                    aria-label={`授权此用户使用分组 ${group}`}
                                    onCheckedChange={(checked) => {
                                      const next = checked
                                        ? [
                                            ...new Set([
                                              ...selectedUserGroups,
                                              group,
                                            ]),
                                          ]
                                        : selectedUserGroups.filter(
                                            (value) => value !== group
                                          )
                                      form.setValue('allowed_groups', next, {
                                        shouldDirty: true,
                                        shouldValidate: true,
                                      })
                                    }}
                                  />
                                  <span className='truncate'>{group}</span>
                                  {inherited && (
                                    <span className='text-muted-foreground text-xs'>
                                      {t('Inherited access')}
                                    </span>
                                  )}
                                </label>
                                <div className='flex items-center gap-2'>
                                  <Label
                                    htmlFor={`user-group-rate-${group}`}
                                    className='text-muted-foreground text-xs'
                                  >
                                    倍率
                                  </Label>
                                  <DraftNumberInput
                                    id={`user-group-rate-${group}`}
                                    min={0}
                                    step='any'
                                    value={
                                      customRate && customRate > 0
                                        ? customRate
                                        : ''
                                    }
                                    onValueChange={(value) => {
                                      const nextRates = { ...userGroupRates }
                                      if (value > 0 && Number.isFinite(value)) {
                                        nextRates[group] = value
                                      } else {
                                        delete nextRates[group]
                                      }
                                      form.setValue('group_rates', nextRates, {
                                        shouldDirty: true,
                                        shouldValidate: true,
                                      })
                                    }}
                                    aria-label={`分组 ${group} 的专属倍率`}
                                  />
                                </div>
                                <p className='text-muted-foreground w-full pl-6 text-xs'>
                                  默认倍率：
                                  {formatNumber(
                                    userGroupDefaultRates[group] ?? 0
                                  )}
                                  倍。留空时沿用此倍率。
                                </p>
                              </div>
                            )
                          })}
                        {groups.filter((group) => group !== 'auto').length ===
                          0 && (
                          <p className='text-muted-foreground text-sm'>
                            当前没有已配置的分组。
                          </p>
                        )}
                      </div>
                      <p className='text-muted-foreground text-xs'>
                        每组可单独设置用户专属倍率。留空时使用该组显示的默认倍率。
                      </p>
                    </div>
                  )}

                  <FormField
                    control={form.control}
                    name='quota_dollars'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>
                          {t('Remaining Quota ({{currency}})', {
                            currency: currencyLabel,
                          })}
                        </FormLabel>
                        <div className='flex gap-2'>
                          <FormControl>
                            <Input
                              value={
                                tokensOnly
                                  ? String(field.value || 0)
                                  : (field.value || 0).toFixed(6)
                              }
                              readOnly
                              className='flex-1'
                            />
                          </FormControl>
                          <Button
                            type='button'
                            variant='outline'
                            onClick={() => setQuotaDialogOpen(true)}
                          >
                            <Pencil className='mr-1 h-4 w-4' />
                            {t('Adjust Quota')}
                          </Button>
                        </div>
                        <FormDescription>
                          {formatQuota(parseQuotaFromDollars(field.value || 0))}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='remark'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Remark')}</FormLabel>
                        <FormControl>
                          <Textarea
                            {...field}
                            placeholder={t(
                              'Admin notes (only visible to admins)'
                            )}
                            rows={3}
                          />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </SideDrawerSection>
              )}

              {/* User-Level Channel Routing (Update only) */}
              {isUpdate && (
                <SideDrawerSection>
                  <div className='flex items-center justify-between gap-2'>
                    <h3 className='text-sm font-medium'>
                      {t('Assigned Channels')}
                    </h3>
                    {selectedChannelIds.length > 0 && (
                      <Button
                        type='button'
                        variant='ghost'
                        size='sm'
                        className='h-6 px-2 text-xs'
                        onClick={() => setSelectedChannelIds([])}
                      >
                        {t('Clear All')}
                      </Button>
                    )}
                  </div>
                  <p className='text-muted-foreground text-xs leading-relaxed'>
                    {t(
                      'Restrict this user to specific channels (accounts) within their group. Leave empty to use all available channels in the group.'
                    )}
                  </p>

                  {selectedChannelIds.length > 0 && (
                    <div className='flex flex-wrap gap-1.5'>
                      {selectedChannelIds.map((cid) => {
                        const info =
                          assignedChannelSummaries[cid] ||
                          candidateChannels.find((c) => c.id === cid)
                        return (
                          <span
                            key={cid}
                            className='bg-primary/10 text-primary inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 text-xs font-medium'
                          >
                            <span>
                              #{cid}
                              {info?.name ? ` ${info.name}` : ''}
                            </span>
                            <button
                              type='button'
                              aria-label={t('Remove')}
                              className='hover:text-destructive rounded-full'
                              onClick={() =>
                                setSelectedChannelIds((prev) =>
                                  prev.filter((id) => id !== cid)
                                )
                              }
                            >
                              <X className='size-3' />
                            </button>
                          </span>
                        )
                      })}
                    </div>
                  )}

                  <div className='flex flex-wrap items-center gap-2'>
                    <Select
                      value={channelGroupFilter}
                      onValueChange={(value) =>
                        setChannelGroupFilter(value || 'all')
                      }
                    >
                      <SelectTrigger className='h-8 w-40 text-xs'>
                        <SelectValue placeholder={t('All Groups')} />
                      </SelectTrigger>
                      <SelectContent alignItemWithTrigger={false}>
                        <SelectGroup>
                          <SelectItem value='all'>{t('All Groups')}</SelectItem>
                          {groups.map((g) => (
                            <SelectItem key={g} value={g}>
                              {g}
                            </SelectItem>
                          ))}
                        </SelectGroup>
                      </SelectContent>
                    </Select>
                    <div className='relative min-w-[140px] flex-1'>
                      <Search className='text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2' />
                      <Input
                        value={channelSearch}
                        onChange={(e) => setChannelSearch(e.target.value)}
                        placeholder={t('Filter channels by name or ID...')}
                        className='h-8 pl-8 text-xs'
                      />
                    </div>
                  </div>

                  <div className='max-h-48 space-y-1 overflow-y-auto rounded-md border p-2'>
                    {loadingChannels && (
                      <div className='text-muted-foreground py-4 text-center text-xs'>
                        {t('Loading...')}
                      </div>
                    )}
                    {!loadingChannels &&
                      filteredCandidateChannels.length === 0 && (
                        <div className='text-muted-foreground py-4 text-center text-xs'>
                          {t('No matching channels')}
                        </div>
                      )}
                    {!loadingChannels &&
                      filteredCandidateChannels.map((ch) => {
                        const checked = selectedChannelIds.includes(ch.id)
                        const isEnabled = ch.status === CHANNEL_STATUS.ENABLED
                        return (
                          <label
                            key={ch.id}
                            className='hover:bg-accent/60 flex cursor-pointer items-center justify-between gap-2 rounded px-2 py-1.5 text-xs'
                          >
                            <div className='flex min-w-0 items-center gap-2'>
                              <Checkbox
                                checked={checked}
                                onCheckedChange={() =>
                                  toggleAssignedChannel(ch)
                                }
                              />
                              <span className='text-muted-foreground shrink-0 font-mono'>
                                #{ch.id}
                              </span>
                              <span className='truncate font-medium'>
                                {ch.name}
                              </span>
                            </div>
                            <div className='flex shrink-0 items-center gap-1.5'>
                              <span className='text-muted-foreground max-w-[100px] truncate text-[11px]'>
                                {ch.group}
                              </span>
                              <span
                                className={`size-2 rounded-full ${
                                  isEnabled
                                    ? 'bg-emerald-500'
                                    : 'bg-muted-foreground/40'
                                }`}
                                title={isEnabled ? t('Enabled') : t('Disabled')}
                              />
                            </div>
                          </label>
                        )
                      })}
                  </div>
                </SideDrawerSection>
              )}

              {canEditAdminPermissions &&
                targetIsAdmin &&
                permissionCatalog.resources.length > 0 && (
                  <SideDrawerSection>
                    <h3 className='text-sm font-medium'>
                      {t('Admin Permissions')}
                    </h3>
                    <p className='text-muted-foreground text-xs'>
                      {t(
                        'Default administrator permissions can be overridden for this user.'
                      )}
                    </p>
                    <FormField
                      control={form.control}
                      name='admin_permissions'
                      render={({ field }) => {
                        const selected = normalizeAdminPermissions(
                          field.value,
                          permissionCatalog
                        )
                        return (
                          <FormItem>
                            <PermissionMatrix
                              resources={permissionCatalog.resources}
                              value={selected}
                              onChange={field.onChange}
                            />
                            <FormMessage />
                          </FormItem>
                        )
                      }}
                    />
                    {currentUser && (
                      <p className='text-muted-foreground text-xs'>
                        {hasPermission(
                          currentUser,
                          ADMIN_PERMISSION_RESOURCES.CHANNEL,
                          ADMIN_PERMISSION_ACTIONS.SENSITIVE_WRITE
                        )
                          ? t(
                              'Your account can edit sensitive channel settings.'
                            )
                          : t(
                              'Your account cannot edit sensitive channel settings.'
                            )}
                      </p>
                    )}
                  </SideDrawerSection>
                )}

              {/* Binding Information (Read-only) */}
              {isUpdate && (
                <SideDrawerSection>
                  <h3 className='text-sm font-medium'>
                    {t('Binding Information')}
                  </h3>
                  <p className='text-muted-foreground text-xs'>
                    {t(
                      'Third-party account bindings (read-only, managed by user in Security & Access)'
                    )}
                  </p>

                  <div className='flex flex-col gap-3'>
                    {BINDING_FIELDS.map(({ key, label }) => (
                      <div key={key}>
                        <Label className='text-muted-foreground text-xs'>
                          {t(label)}
                        </Label>
                        <Input
                          value={
                            (currentRow?.[key as keyof User] as string) || '-'
                          }
                          disabled
                          className='mt-1'
                        />
                      </div>
                    ))}
                  </div>
                </SideDrawerSection>
              )}
            </form>
          </Form>
          <SheetFooter className={sideDrawerFooterClassName()}>
            <SheetClose render={<Button variant='outline' />}>
              {t('Close')}
            </SheetClose>
            <Button form='user-form' type='submit' disabled={isSubmitting}>
              {isSubmitting ? t('Saving...') : t('Save changes')}
            </Button>
          </SheetFooter>
        </SheetContent>
      </Sheet>

      {/* Adjust Quota Dialog */}
      {currentRow && (
        <UserQuotaDialog
          open={quotaDialogOpen}
          onOpenChange={setQuotaDialogOpen}
          userId={currentRow.id}
          currentQuota={parseQuotaFromDollars(currentQuotaRaw || 0)}
          onSuccess={refreshUserData}
        />
      )}
    </>
  )
}
