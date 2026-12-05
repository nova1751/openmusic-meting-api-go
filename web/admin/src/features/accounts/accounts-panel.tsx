import { useQuery, useQueryClient } from '@tanstack/react-query'
import { MusicIcon, PlusIcon, QrCodeIcon, RefreshCwIcon, SearchIcon, XIcon } from 'lucide-react'
import { useDeferredValue, useState } from 'react'
import { IconButton } from '@/components/icon-button'
import { PageHeader } from '@/components/page-header'
import { ResourceState } from '@/components/resource-state'
import { Button } from '@/components/ui/button'
import { InputGroup, InputGroupAddon, InputGroupButton, InputGroupInput } from '@/components/ui/input-group'
import { ItemGroup } from '@/components/ui/item'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Table, TableBody, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useIsMobile } from '@/hooks/use-mobile'
import type { Account, Platform, TencentChallenge } from '@/lib/api-types'
import { keys, queries } from '@/lib/queries'
import { PLATFORMS, platformLabel } from '@/lib/types'
import { cn } from '@/lib/utils'
import { AccountItem } from './account-item'
import { EditAccountDialog } from './edit-account-dialog'
import { ManualAccountDialog } from './manual-account-dialog'
import { QQVerificationDialog } from './qq-verification-dialog'
import { QRLoginDialog, type QRPlatform } from './qr-login-dialog'

type PlatformFilter = 'all' | Platform

export function AccountsPanel() {
  const isMobile = useIsMobile()
  const queryClient = useQueryClient()
  const accounts = useQuery(queries.accounts())
  const challenges = useQuery(queries.challenges())
  const [manualDialog, setManualDialog] = useState<{ open: boolean; platform: Platform; seq: number }>({
    open: false,
    platform: 'netease',
    seq: 0,
  })
  const [qrDialog, setQRDialog] = useState<{ open: boolean; platform: QRPlatform; seq: number }>({
    open: false,
    platform: 'netease',
    seq: 0,
  })
  const [activeChallenge, setActiveChallenge] = useState<TencentChallenge | null>(null)
  const [editingAccount, setEditingAccount] = useState<Account | null>(null)
  const [filter, setFilter] = useState<PlatformFilter>('all')
  const [search, setSearch] = useState('')
  const deferredSearch = useDeferredValue(search)

  const challengesByAccount = new Map((challenges.data ?? []).map(challenge => [challenge.accountId, challenge]))

  const refresh = () => queryClient.invalidateQueries({ queryKey: keys.accounts })

  const openManual = (platform: Platform = 'netease') =>
    setManualDialog(current => ({ open: true, platform, seq: current.seq + 1 }))

  const openQR = (platform: QRPlatform = 'netease') =>
    setQRDialog(current => ({ open: true, platform, seq: current.seq + 1 }))

  const defaultManualPlatform: Platform = filter === 'all' ? 'netease' : filter
  const defaultQRPlatform: QRPlatform = filter === 'all' || filter === 'qishui' ? 'netease' : filter

  const actions = (compact: boolean) => (
    <>
      <Button size="sm" variant="outline" onClick={() => openManual(defaultManualPlatform)}>
        <PlusIcon />
        <span className={cn(compact && 'max-sm:sr-only')}>手动添加</span>
      </Button>
      <Button size="sm" onClick={() => openQR(defaultQRPlatform)}>
        <QrCodeIcon />
        <span className={cn(compact && 'max-sm:sr-only')}>扫码登录</span>
      </Button>
    </>
  )

  const list = accounts.data ?? []
  const query = deferredSearch.trim().toLowerCase()
  const visible = list.filter(account => {
    if (filter !== 'all' && account.platform !== filter) return false
    if (!query) return true
    return (
      account.nickname.toLowerCase().includes(query) ||
      account.note.toLowerCase().includes(query) ||
      (account.contributor ?? '').toLowerCase().includes(query)
    )
  })
  const activeCount = list.filter(account => account.active).length
  const validCount = list.filter(account => account.active && account.valid !== false).length
  const description =
    list.length > 0
      ? `共 ${list.length} 个账号（已启用 ${activeCount} · 可用 ${validCount}），凭据加密存储在服务器上。`
      : '管理网易云、QQ、酷狗与汽水音乐凭据，凭据仅留在服务器端。'

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title="音源账号"
        description={description}
        actions={
          <>
            <IconButton label="刷新" onClick={refresh} disabled={accounts.isFetching}>
              <RefreshCwIcon className={cn(accounts.isFetching && 'animate-spin')} />
            </IconButton>
            {actions(true)}
          </>
        }
      />

      {list.length > 0 && (
        <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          {isMobile ? (
            <Select value={filter} onValueChange={value => setFilter(value as PlatformFilter)}>
              <SelectTrigger className="w-full" aria-label="按平台筛选">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">全部平台 ({list.length})</SelectItem>
                {PLATFORMS.map(platform => {
                  const count = list.filter(item => item.platform === platform.value).length
                  return (
                    <SelectItem key={platform.value} value={platform.value}>
                      {platform.label} ({count})
                    </SelectItem>
                  )
                })}
              </SelectContent>
            </Select>
          ) : (
            <Tabs value={filter} onValueChange={value => setFilter(value as PlatformFilter)}>
              <TabsList aria-label="按平台筛选">
                <TabsTrigger value="all" className="flex-none px-2.5">
                  全部
                  <span className="text-muted-foreground text-xs tabular-nums">{list.length}</span>
                </TabsTrigger>
                {PLATFORMS.map(platform => {
                  const count = list.filter(item => item.platform === platform.value).length
                  return (
                    <TabsTrigger key={platform.value} value={platform.value} className="flex-none px-2.5">
                      {platform.label}
                      <span className="text-muted-foreground text-xs tabular-nums">{count}</span>
                    </TabsTrigger>
                  )
                })}
              </TabsList>
            </Tabs>
          )}
          <div className="w-full sm:w-60">
            <InputGroup>
              <InputGroupAddon>
                <SearchIcon />
              </InputGroupAddon>
              <InputGroupInput
                value={search}
                onChange={e => setSearch(e.target.value)}
                placeholder="搜索昵称或备注…"
                aria-label="搜索账号"
              />
              {search && (
                <InputGroupAddon align="inline-end">
                  <InputGroupButton size="icon-xs" aria-label="清除搜索" onClick={() => setSearch('')}>
                    <XIcon />
                  </InputGroupButton>
                </InputGroupAddon>
              )}
            </InputGroup>
          </div>
        </div>
      )}

      {visible.length > 0 ? (
        isMobile ? (
          <ItemGroup className="gap-3">
            {visible.map(account => {
              const challenge = challengesByAccount.get(account.id)
              return (
                <AccountItem
                  key={account.id}
                  account={account}
                  layout="card"
                  hasChallenge={Boolean(challenge)}
                  onOpenChallenge={() => challenge && setActiveChallenge(challenge)}
                  onEdit={() => setEditingAccount(account)}
                />
              )
            })}
          </ItemGroup>
        ) : (
          <div className="bg-card overflow-hidden rounded-lg border">
            <Table className="[&_td:first-child]:pl-4 [&_td:last-child]:pr-4 [&_th:first-child]:pl-4 [&_th:last-child]:pr-4">
              <TableHeader>
                <TableRow>
                  <TableHead>账号</TableHead>
                  <TableHead>会员与标签</TableHead>
                  <TableHead>状态与验证</TableHead>
                  <TableHead className="w-24">启用</TableHead>
                  <TableHead className="text-right">操作</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {visible.map(account => {
                  const challenge = challengesByAccount.get(account.id)
                  return (
                    <AccountItem
                      key={account.id}
                      account={account}
                      layout="row"
                      hasChallenge={Boolean(challenge)}
                      onOpenChallenge={() => challenge && setActiveChallenge(challenge)}
                      onEdit={() => setEditingAccount(account)}
                    />
                  )
                })}
              </TableBody>
            </Table>
          </div>
        )
      ) : list.length > 0 ? (
        <div className="bg-card rounded-lg border p-6">
          <ResourceState
            loading={false}
            empty={{
              icon: MusicIcon,
              title: query ? '没有匹配的账号' : `暂无${filter === 'all' ? '' : platformLabel(filter)}账号`,
              description: query
                ? '请尝试更换关键词或清除筛选。'
                : filter === 'qishui'
                  ? '请通过上方“手动添加”按本机 Chrome 引导粘贴汽水 Cookie。'
                  : '可以通过上方“手动添加”或“扫码登录”添加该平台账号。',
              action: (
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    setFilter('all')
                    setSearch('')
                  }}
                >
                  查看全部账号
                </Button>
              ),
            }}
          />
        </div>
      ) : (
        <div className="bg-card rounded-lg border p-6">
          <ResourceState
            loading={accounts.isPending}
            error={accounts.error}
            onRetry={() => accounts.refetch()}
            empty={{
              icon: MusicIcon,
              title: '暂无音源账号',
              description: '通过扫码登录或粘贴 Cookie 添加第一个账号。',
              action: <div className="flex gap-2">{actions(false)}</div>,
            }}
          />
        </div>
      )}

      <ManualAccountDialog
        key={`manual-${manualDialog.seq}`}
        open={manualDialog.open}
        initialPlatform={manualDialog.platform}
        onOpenChange={open => setManualDialog(current => ({ ...current, open }))}
      />

      <QRLoginDialog
        key={`qr-${qrDialog.seq}`}
        open={qrDialog.open}
        initialPlatform={qrDialog.platform}
        onOpenChange={open => setQRDialog(current => ({ ...current, open }))}
        onManualQishui={() => openManual('qishui')}
      />

      {editingAccount && (
        <EditAccountDialog account={editingAccount} onClose={() => setEditingAccount(null)} />
      )}

      {activeChallenge && (
        <QQVerificationDialog
          challenge={activeChallenge}
          onClose={() => setActiveChallenge(null)}
          onResolved={() => setActiveChallenge(null)}
          onRescanQQ={() => {
            setActiveChallenge(null)
            openQR('tencent')
          }}
          onEditCookie={() => {
            const target = list.find(item => item.id === activeChallenge.accountId) ?? null
            setActiveChallenge(null)
            if (target) setEditingAccount(target)
          }}
        />
      )}
    </div>
  )
}
