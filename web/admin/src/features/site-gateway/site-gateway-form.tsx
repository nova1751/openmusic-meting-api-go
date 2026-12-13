import { zodResolver } from '@hookform/resolvers/zod'
import { CheckCircle2Icon, CopyIcon, PlayIcon, PlusIcon, RotateCcwIcon, Trash2Icon, XCircleIcon } from 'lucide-react'
import { useState } from 'react'
import { Controller, useFieldArray, useForm, useWatch } from 'react-hook-form'
import { toast } from 'sonner'
import { FormField } from '@/components/form-field'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel, FieldSeparator } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { useConfirm } from '@/hooks/use-confirm'
import { api, ApiError } from '@/lib/api'
import type { SiteGatewayState, TestSiteGatewayTargetResponse, UpdateSiteGatewayRequest } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import {
  collectionQualityOptions,
  DEFAULT_BURST,
  DEFAULT_FM_REFRESH,
  DEFAULT_QUALITY_SENTINEL,
  DEFAULT_RPM,
  formValuesToRequest,
  GATEWAY_SERVER_LABELS,
  GATEWAY_TYPE_LABELS,
  GLOBAL_QUALITY_OPTIONS,
  isQualityValidForServer,
  MAX_COLLECTIONS,
  MAX_FM_REFRESH,
  MAX_QUALITY_OPTIONS,
  MIN_FM_REFRESH,
  parseCollectionLink,
  siteGatewaySchema,
  stateToFormValues,
  type GatewayCollectionType,
  type GatewayServer,
  type SiteGatewayFormValues,
} from './schemas'

function toSelectValue(value: string): string {
  return value ? value : DEFAULT_QUALITY_SENTINEL
}

function fromSelectValue(value: string): string {
  return value === DEFAULT_QUALITY_SENTINEL ? '' : value
}

export function SiteGatewayForm({ state }: { state: SiteGatewayState }) {
  const confirm = useConfirm()
  const form = useForm<SiteGatewayFormValues>({
    resolver: zodResolver(siteGatewaySchema),
    values: stateToFormValues(state),
    resetOptions: { keepDirtyValues: true },
  })
  const { fields, append, remove } = useFieldArray({
    control: form.control,
    name: 'collections',
  })
  const rateLimitEnabled = useWatch({ control: form.control, name: 'rateLimitEnabled' })
  const fmEnabled = useWatch({ control: form.control, name: 'fmEnabled' })
  const watchedCollections = useWatch({ control: form.control, name: 'collections' })
  const [probingKey, setProbingKey] = useState<string | null>(null)
  const [probeResults, setProbeResults] = useState<Record<string, TestSiteGatewayTargetResponse>>({})

  const save = useApiMutation({
    mutationFn: (body: UpdateSiteGatewayRequest) => api.put<SiteGatewayState>('/site-gateway', body),
    invalidate: [keys.siteGateway],
    success: result => (result.listening ? '站点网关配置已保存并热生效' : '站点网关配置已保存'),
    onSuccess: result => {
      form.reset(stateToFormValues(result))
    },
  })

  const resetToFile = useApiMutation({
    mutationFn: () => api.delete<SiteGatewayState>('/site-gateway'),
    invalidate: [keys.siteGateway],
    success: result => (result.source === 'file' ? '已恢复为服务器配置文件并热生效' : '已清空后台保存的网关配置'),
    onSuccess: result => {
      form.reset(stateToFormValues(result))
    },
  })

  function handleSave(values: SiteGatewayFormValues) {
    save.mutate(formValuesToRequest(values, state.clientIPHeaderFromEnv))
  }

  async function handleReset() {
    const title = state.fileConfigured ? '恢复为配置文件？' : '清空站点网关配置？'
    const description = state.fileConfigured
      ? '将清除数据库中的后台配置并立即热切换回服务器上的 METING_SITE_GATEWAY_CONFIG 文件配置。'
      : '将清除数据库中的站点网关配置；清空后网关将返回 503，直到重新保存有效配置。'
    const ok = await confirm({ title, description, action: state.fileConfigured ? '恢复文件配置' : '清空配置' })
    if (ok) resetToFile.mutate(undefined)
  }

  async function copyText(text: string, successMessage: string) {
    try {
      await navigator.clipboard.writeText(text)
      toast.success(successMessage)
    } catch {
      toast.error('复制失败，请手动复制地址')
    }
  }

  async function copyCollectionUrl(index: number) {
    const item = form.getValues(`collections.${index}`)
    const id = item.id.trim()
    if (!id) {
      toast.error('请先填写歌单或专辑 ID')
      return
    }
    const url = `${state.publicBase}/api?server=${encodeURIComponent(item.server)}&type=${encodeURIComponent(item.type)}&id=${encodeURIComponent(id)}`
    await copyText(url, '已复制公开歌单调用地址')
  }

  async function copyFMUrl(server: GatewayServer) {
    const url = `${state.publicBase}/api?server=${server}&type=fm`
    await copyText(url, '已复制公开 FM 调用地址')
  }

  async function probeTarget(probeKey: string, server: GatewayServer, type: 'playlist' | 'album' | 'song' | 'fm', id = '') {
    const cleanID = id.trim()
    if (type !== 'fm' && !cleanID) {
      toast.error('请先填写歌单、专辑或单曲 ID')
      return
    }
    setProbingKey(probeKey)
    try {
      const res = await api.post<TestSiteGatewayTargetResponse>('/site-gateway/test', {
        server,
        type,
        ...(type === 'fm' ? {} : { id: cleanID }),
      })
      setProbeResults(prev => ({ ...prev, [probeKey]: res }))
    } catch (error) {
      const msg = error instanceof ApiError ? error.message : '探测请求失败，请稍后重试'
      setProbeResults(prev => ({ ...prev, [probeKey]: { ok: false, trackCount: 0, latencyMs: 0, error: msg } }))
    } finally {
      setProbingKey(current => (current === probeKey ? null : current))
    }
  }

  const rootCollectionError = form.formState.errors.collections?.root?.message ?? form.formState.errors.collections?.message
  const canSubmit = form.formState.isDirty || state.source !== 'database'

  return (
    <form onSubmit={form.handleSubmit(handleSave)} noValidate className="flex flex-col gap-6">
      <Card className="min-w-0">
        <CardHeader>
          <CardTitle>白名单资源与音质控制</CardTitle>
          <CardDescription>
            只放行此处登记的歌单 / 专辑 / 单曲及其内部曲目的音频、封面与歌词；支持四平台，并可按条目单独指定最高音质。
          </CardDescription>
          <CardAction>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={fields.length >= MAX_COLLECTIONS}
              onClick={() => append({ server: 'netease', type: 'playlist', id: '', quality: '' })}
            >
              <PlusIcon />
              添加条目（{fields.length}/{MAX_COLLECTIONS}）
            </Button>
          </CardAction>
        </CardHeader>
        <CardContent>
          <FieldGroup>
            <div className="grid gap-4 md:grid-cols-2">
              <FormField
                control={form.control}
                name="defaultQuality"
                label="全局默认音质"
                description="未传 quality 参数且未单独指定音质的歌单统一使用此档位；悬浮球 / 主页推荐使用「极高（320k）」"
              >
                {field => (
                  <Select value={toSelectValue(field.value)} onValueChange={v => field.onChange(fromSelectValue(v))}>
                    <SelectTrigger id={field.id} className="w-full">
                      <SelectValue placeholder="选择全局默认音质" />
                    </SelectTrigger>
                    <SelectContent>
                      {GLOBAL_QUALITY_OPTIONS.map(opt => (
                        <SelectItem key={opt.value} value={opt.value}>
                          {opt.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                )}
              </FormField>

              <FormField
                control={form.control}
                name="maxQuality"
                label="允许客户端自选音质上限"
                description="启用后，前端可在 type=url 请求携带 &quality=... 在此上限内切换（如音乐页切无损），超过上限会被 403 拒绝"
              >
                {field => (
                  <Select value={toSelectValue(field.value)} onValueChange={v => field.onChange(fromSelectValue(v))}>
                    <SelectTrigger id={field.id} className="w-full">
                      <SelectValue placeholder="选择客户端自选音质上限" />
                    </SelectTrigger>
                    <SelectContent>
                      {MAX_QUALITY_OPTIONS.map(opt => (
                        <SelectItem key={opt.value} value={opt.value}>
                          {opt.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                )}
              </FormField>
            </div>

            <FormField
              control={form.control}
              name="allowJSONLyrics"
              label="允许 JSON 逐字歌词"
              description="开启后允许匿名请求 type=lrc&format=json；普通 APlayer 仅需 LRC 文本时建议保持关闭"
              orientation="horizontal"
            >
              {field => <Switch id={field.id} checked={field.value} onCheckedChange={field.onChange} />}
            </FormField>

            <FieldSeparator />

            <div className="flex flex-col gap-3">
              {fields.map((row, index) => {
                const server = (watchedCollections?.[index]?.server ?? row.server) as GatewayServer
                const qualityOptions = collectionQualityOptions(server)
                const idError = form.formState.errors.collections?.[index]?.id?.message
                const typeError = form.formState.errors.collections?.[index]?.type?.message
                const qualityError = form.formState.errors.collections?.[index]?.quality?.message
                const rowError = idError || typeError || qualityError

                return (
                  <div key={row.id} className="bg-muted/30 flex flex-col gap-3 rounded-lg border p-3">
                    <div className="grid gap-3 md:grid-cols-[8.5rem_6.5rem_1fr_11.5rem_auto] md:items-end">
                      <Field>
                        <FieldLabel htmlFor={`collection-server-${index}`}>平台</FieldLabel>
                        <Controller
                          control={form.control}
                          name={`collections.${index}.server`}
                          render={({ field }) => (
                            <Select
                              value={field.value}
                              onValueChange={next => {
                                const nextServer = next as GatewayServer
                                field.onChange(nextServer)
                                if (nextServer !== 'netease' && form.getValues(`collections.${index}.type`) === 'album') {
                                  form.setValue(`collections.${index}.type`, 'playlist', { shouldDirty: true, shouldValidate: true })
                                }
                                const currentQuality = form.getValues(`collections.${index}.quality`)
                                if (currentQuality && !isQualityValidForServer(nextServer, currentQuality)) {
                                  form.setValue(`collections.${index}.quality`, '', { shouldDirty: true, shouldValidate: true })
                                }
                              }}
                            >
                              <SelectTrigger id={`collection-server-${index}`} className="w-full">
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent>
                                <SelectItem value="netease">网易云音乐</SelectItem>
                                <SelectItem value="tencent">QQ 音乐</SelectItem>
                                <SelectItem value="kugou">酷狗音乐</SelectItem>
                                <SelectItem value="qishui">汽水音乐</SelectItem>
                              </SelectContent>
                            </Select>
                          )}
                        />
                      </Field>

                      <Field>
                        <FieldLabel htmlFor={`collection-type-${index}`}>类型</FieldLabel>
                        <Controller
                          control={form.control}
                          name={`collections.${index}.type`}
                          render={({ field }) => (
                            <Select
                              value={field.value}
                              onValueChange={next => field.onChange(next as GatewayCollectionType)}
                            >
                              <SelectTrigger id={`collection-type-${index}`} className="w-full">
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent>
                                <SelectItem value="playlist">歌单</SelectItem>
                                <SelectItem value="song">单曲</SelectItem>
                                <SelectItem value="album" disabled={server !== 'netease'}>
                                  专辑
                                </SelectItem>
                              </SelectContent>
                            </Select>
                          )}
                        />
                      </Field>

                      <Field data-invalid={Boolean(idError) || undefined}>
                        <FieldLabel htmlFor={`collection-id-${index}`}>歌单 / 专辑 / 单曲 ID</FieldLabel>
                        <Controller
                          control={form.control}
                          name={`collections.${index}.id`}
                          render={({ field }) => (
                            <Input
                              {...field}
                              id={`collection-id-${index}`}
                              placeholder="填写 ID 或粘贴网易云/QQ/酷狗/汽水链接"
                              aria-invalid={Boolean(idError)}
                              onPaste={event => {
                                const pasted = event.clipboardData.getData('text')
                                const extracted = parseCollectionLink(pasted)
                                if (!extracted) return
                                event.preventDefault()
                                form.setValue(`collections.${index}.server`, extracted.server, { shouldDirty: true })
                                form.setValue(`collections.${index}.type`, extracted.type, { shouldDirty: true })
                                const curQuality = form.getValues(`collections.${index}.quality`)
                                if (curQuality && !isQualityValidForServer(extracted.server, curQuality)) {
                                  form.setValue(`collections.${index}.quality`, '', { shouldDirty: true })
                                }
                                field.onChange(extracted.id)
                                toast.success(`已自动提取${GATEWAY_SERVER_LABELS[extracted.server]}${GATEWAY_TYPE_LABELS[extracted.type]} ID：${extracted.id}`)
                              }}
                              onBlur={event => {
                                field.onBlur()
                                const extracted = parseCollectionLink(event.target.value)
                                if (!extracted) return
                                form.setValue(`collections.${index}.server`, extracted.server, { shouldDirty: true })
                                form.setValue(`collections.${index}.type`, extracted.type, { shouldDirty: true })
                                const curQuality = form.getValues(`collections.${index}.quality`)
                                if (curQuality && !isQualityValidForServer(extracted.server, curQuality)) {
                                  form.setValue(`collections.${index}.quality`, '', { shouldDirty: true })
                                }
                                field.onChange(extracted.id)
                                toast.success(`已自动提取${GATEWAY_SERVER_LABELS[extracted.server]}${GATEWAY_TYPE_LABELS[extracted.type]} ID：${extracted.id}`)
                              }}
                            />
                          )}
                        />
                      </Field>

                      <Field>
                        <FieldLabel htmlFor={`collection-quality-${index}`}>音质覆盖</FieldLabel>
                        <Controller
                          control={form.control}
                          name={`collections.${index}.quality`}
                          render={({ field }) => (
                            <Select value={toSelectValue(field.value)} onValueChange={v => field.onChange(fromSelectValue(v))}>
                              <SelectTrigger id={`collection-quality-${index}`} className="w-full">
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent>
                                {qualityOptions.map(opt => (
                                  <SelectItem key={opt.value} value={opt.value}>
                                    {opt.label}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                          )}
                        />
                      </Field>

                      <div className="flex items-center justify-end gap-1.5">
                        <Button
                          type="button"
                          variant="outline"
                          size="icon"
                          disabled={probingKey === row.id}
                          title="在线探测连通性与曲目数"
                          aria-label={`探测第 ${index + 1} 项连通性`}
                          onClick={() => {
                            const item = form.getValues(`collections.${index}`)
                            void probeTarget(row.id, item.server, item.type, item.id)
                          }}
                        >
                          {probingKey === row.id ? <Spinner /> : <PlayIcon />}
                        </Button>
                        <Button
                          type="button"
                          variant="outline"
                          size="icon"
                          title="复制公开 API 地址"
                          aria-label={`复制第 ${index + 1} 项调用地址`}
                          onClick={() => void copyCollectionUrl(index)}
                        >
                          <CopyIcon />
                        </Button>
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon"
                          disabled={fields.length <= 1 && !fmEnabled}
                          title="删除此项"
                          aria-label={`删除第 ${index + 1} 项`}
                          onClick={() => remove(index)}
                        >
                          <Trash2Icon />
                        </Button>
                      </div>
                    </div>
                    {probeResults[row.id] && (
                      <div className={`flex items-center gap-1.5 text-xs ${probeResults[row.id].ok ? 'text-success' : 'text-destructive'}`}>
                        {probeResults[row.id].ok ? <CheckCircle2Icon className="size-3.5 shrink-0" /> : <XCircleIcon className="size-3.5 shrink-0" />}
                        <span className="truncate">
                          {probeResults[row.id].ok
                            ? `连通正常 · ${probeResults[row.id].trackCount} 首${probeResults[row.id].sampleTitle ? `（示例：${probeResults[row.id].sampleTitle}）` : ''} · ${probeResults[row.id].latencyMs} ms`
                            : probeResults[row.id].error || '探测失败'}
                        </span>
                      </div>
                    )}
                    {rowError && <FieldError>{rowError}</FieldError>}
                  </div>
                )
              })}
              {rootCollectionError && <FieldError>{rootCollectionError}</FieldError>}
            </div>
          </FieldGroup>
        </CardContent>
      </Card>

      <Card className="min-w-0">
        <CardHeader>
          <CardTitle>公开共享 FM 漫游池（可选）</CardTitle>
          <CardDescription>
            默认关闭。开启后允许白名单来源请求 <code className="font-mono">/api?server=&lt;平台&gt;&amp;type=fm</code>，所有访客共享同一批缓存推荐，按周期最多回源上游 1 次，保护账号不被风控。
          </CardDescription>
        </CardHeader>
        <CardContent>
          <FieldGroup>
            <FormField
              control={form.control}
              name="fmEnabled"
              label="启用公开共享 FM 池"
              description="仅放行当前缓冲池内曲目的音频、封面与歌词，陌生歌曲 ID 仍会被拦截"
              orientation="horizontal"
            >
              {field => <Switch id={field.id} checked={field.value} onCheckedChange={field.onChange} />}
            </FormField>

            <div className="grid gap-3 sm:grid-cols-2">
              {([
                { server: 'netease', title: '网易云音乐 FM', switchLabel: '开放网易云音乐 FM', name: 'fmNetease' },
                { server: 'tencent', title: 'QQ 音乐 FM', switchLabel: '开放 QQ 音乐 FM', name: 'fmTencent' },
                { server: 'kugou', title: '酷狗音乐 FM', switchLabel: '开放酷狗音乐 FM', name: 'fmKugou' },
                { server: 'qishui', title: '汽水音乐 FM', switchLabel: '开放汽水音乐 FM', name: 'fmQishui' },
              ] as const).map(item => {
                const probeKey = `fm:${item.server}`
                const probe = probeResults[probeKey]
                return (
                  <div key={item.server} className="bg-muted/30 flex flex-col gap-2 rounded-lg border p-3">
                    <div className="flex items-center justify-between gap-3">
                      <div className="min-w-0">
                        <div className="text-sm font-medium">{item.title}</div>
                        <div className="text-muted-foreground truncate font-mono text-xs">/api?server={item.server}&amp;type=fm</div>
                      </div>
                      <div className="flex items-center gap-1.5">
                        <Button
                          type="button"
                          variant="outline"
                          size="icon"
                          disabled={probingKey === probeKey}
                          title={`探测 ${item.title} 连通性`}
                          aria-label={`探测 ${item.title}`}
                          onClick={() => void probeTarget(probeKey, item.server, 'fm')}
                        >
                          {probingKey === probeKey ? <Spinner /> : <PlayIcon />}
                        </Button>
                        <Button
                          type="button"
                          variant="outline"
                          size="icon"
                          title={`复制 ${item.title} 调用地址`}
                          aria-label={`复制 ${item.title} 调用地址`}
                          onClick={() => void copyFMUrl(item.server)}
                        >
                          <CopyIcon />
                        </Button>
                        <Controller
                          control={form.control}
                          name={item.name}
                          render={({ field }) => (
                            <Switch
                              aria-label={item.switchLabel}
                              checked={field.value}
                              onCheckedChange={field.onChange}
                              disabled={!fmEnabled}
                            />
                          )}
                        />
                      </div>
                    </div>
                    {probe && (
                      <div className={`flex items-center gap-1.5 text-xs ${probe.ok ? 'text-success' : 'text-destructive'}`}>
                        {probe.ok ? <CheckCircle2Icon className="size-3.5 shrink-0" /> : <XCircleIcon className="size-3.5 shrink-0" />}
                        <span className="truncate">
                          {probe.ok
                            ? `连通正常 · ${probe.trackCount} 首${probe.sampleTitle ? `（${probe.sampleTitle}）` : ''} · ${probe.latencyMs} ms`
                            : probe.error || '探测失败'}
                        </span>
                      </div>
                    )}
                  </div>
                )
              })}
            </div>

            <div className="grid gap-4 sm:grid-cols-2">
              <FormField
                control={form.control}
                name="fmRefreshMinutes"
                label="共享池刷新间隔（分钟）"
                description={`范围 ${MIN_FM_REFRESH}–${MAX_FM_REFRESH} 分钟，留空默认 ${DEFAULT_FM_REFRESH} 分钟`}
              >
                {field => <Input {...field} inputMode="numeric" disabled={!fmEnabled} />}
              </FormField>

              <FormField
                control={form.control}
                name="fmQuality"
                label="FM 音质上限"
                description="留空时跟随全局默认音质；跨平台建议使用标准、极高或无损"
              >
                {field => (
                  <Select value={toSelectValue(field.value)} onValueChange={v => field.onChange(fromSelectValue(v))} disabled={!fmEnabled}>
                    <SelectTrigger id={field.id} className="w-full">
                      <SelectValue placeholder="跟随全局默认" />
                    </SelectTrigger>
                    <SelectContent>
                      {GLOBAL_QUALITY_OPTIONS.map(opt => (
                        <SelectItem key={opt.value} value={opt.value}>
                          {opt.value === DEFAULT_QUALITY_SENTINEL ? '跟随全局默认' : opt.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                )}
              </FormField>
            </div>
          </FieldGroup>
        </CardContent>
      </Card>

      <Card className="min-w-0">
        <CardHeader>
          <CardTitle>来源域名与防滥用限流</CardTitle>
          <CardDescription>
            控制允许跨域播放的博客来源域名（CORS）、反代真实 IP 提取头及内置每 IP 限流阈值。
          </CardDescription>
        </CardHeader>
        <CardContent>
          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="site-gateway-public-base">公开基址（同步自 PUBLIC_BASE_URL）</FieldLabel>
              <Input id="site-gateway-public-base" value={state.publicBase} readOnly disabled />
              <FieldDescription>歌单内的音频、封面与歌词跳转地址固定使用此域名生成，无法在后台单独偏离。</FieldDescription>
            </Field>

            <FormField
              control={form.control}
              name="originsText"
              label="允许访问的来源域名（Origins）"
              description="每行一个完整 HTTPS Origin（例如 https://blog.example.com），不能包含结尾斜杠或路径"
            >
              {field => (
                <Textarea
                  {...field}
                  rows={3}
                  placeholder={'https://blog.example.com\nhttps://www.example.com'}
                  className="font-mono text-sm"
                />
              )}
            </FormField>

            <FieldSeparator />

            <FormField
              control={form.control}
              name="rateLimitEnabled"
              label="启用内置每 IP 限流"
              description="单 VPS 直连模式强烈建议开启；套 Cloudflare Worker 时开启可作为源站第二道防线"
              orientation="horizontal"
            >
              {field => <Switch id={field.id} checked={field.value} onCheckedChange={field.onChange} />}
            </FormField>

            <div className="grid gap-4 sm:grid-cols-2">
              <FormField
                control={form.control}
                name="requestsPerMinute"
                label="每分钟请求上限（RPM）"
                description={`留空默认 ${DEFAULT_RPM} 次/分钟`}
              >
                {field => <Input {...field} inputMode="numeric" disabled={!rateLimitEnabled} />}
              </FormField>

              <FormField
                control={form.control}
                name="burst"
                label="瞬时突发容量（Burst）"
                description={`留空默认 ${DEFAULT_BURST}（单页并发加载歌单与封面所需余量）`}
              >
                {field => <Input {...field} inputMode="numeric" disabled={!rateLimitEnabled} />}
              </FormField>
            </div>

            <FormField
              control={form.control}
              name="clientIPHeader"
              label="反代真实 IP 请求头"
              description={
                state.clientIPHeaderFromEnv
                  ? '已由环境变量 SITE_GATEWAY_CLIENT_IP_HEADER 固定，无法在此修改'
                  : state.defaultClientIPHeader
                    ? `留空时自动继承 ADMIN_CLIENT_IP_HEADER（${state.defaultClientIPHeader}）`
                    : '如位于 Nginx / Caddy 后，可填写 X-Real-IP 或 X-Forwarded-For；未填写时按代理地址限流'
              }
            >
              {field => (
                <Input
                  {...field}
                  placeholder={state.defaultClientIPHeader ? `留空继承 ${state.defaultClientIPHeader}` : '例如：X-Real-IP'}
                  disabled={state.clientIPHeaderFromEnv}
                />
              )}
            </FormField>

            <FieldSeparator />

            <Field orientation="horizontal" className="flex-wrap gap-3">
              <Button type="submit" disabled={save.isPending || !canSubmit}>
                {save.isPending && <Spinner />}
                {state.listening ? '保存并热生效' : '保存配置'}
              </Button>
              {state.source === 'database' && (
                <Button type="button" variant="outline" disabled={resetToFile.isPending} onClick={() => void handleReset()}>
                  {resetToFile.isPending ? <Spinner /> : <RotateCcwIcon />}
                  {state.fileConfigured ? '恢复文件配置' : '清空后台配置'}
                </Button>
              )}
            </Field>
          </FieldGroup>
        </CardContent>
      </Card>
    </form>
  )
}
