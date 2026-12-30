import React from 'react'
import {
  App as api,
  CategoryDef,
  DaySnapshotView,
  GameSessionView,
  LiveStatus,
  RichAppUsageItem,
  RichVideoItem,
  UsageBundleView,
} from '../api'
import { Icons } from '../components/Icons'
import {
  AppIconAvatar,
  ArrowPreference,
  CalendarPickerDialog,
  CategoryBadge,
  CompactDropdownFilter,
  DailyBarsChart,
  GlassDialog,
  GlassDropdownPreference,
  GlassTopAppBar,
  HorizontalDivider,
  HourlyDistributionChart,
  MetricTile,
  MiuixCard,
  MiuixInput,
  SwitchPreference,
  TabRowWithContour,
} from '../components/MiuixKit'
import {
  fmtClock,
  fmtClockHM,
  formatDuration,
  formatDurationCompact,
  formatLastUsedClock,
  stepDateString,
  todayDateString,
} from '../util'

type AggregatedAppEntry = {
  item: RichAppUsageItem
  totalSeconds: number
  totalLaunches: number
  lastUsedMs: number
  activeDays: number
  mergedVideos: RichVideoItem[]
}

function mergeVideos(a?: RichVideoItem[], b?: RichVideoItem[]): RichVideoItem[] {
  if (!a?.length && !b?.length) return []
  const map = new Map<string, RichVideoItem>()
  for (const list of [a || [], b || []]) {
    for (const v of list) {
      if (!v?.title || v.seconds <= 0) continue
      const key = v.title.toLowerCase()
      const prev = map.get(key)
      if (!prev) {
        map.set(key, { ...v })
      } else {
        prev.seconds += v.seconds
        if (!prev.artist && v.artist) prev.artist = v.artist
        if (!prev.site && v.site) prev.site = v.site
        if (v.last_watched_at && (!prev.last_watched_at || v.last_watched_at > prev.last_watched_at)) {
          prev.last_watched_at = v.last_watched_at
        }
      }
    }
  }
  return Array.from(map.values()).sort(
    (x, y) => y.seconds - x.seconds || (y.last_watched_at || 0) - (x.last_watched_at || 0),
  )
}

export default function StatsPage({
  bundle,
  live,
  externalCategoryJump,
  onConsumeExternalCategoryJump,
  onRefresh,
  onChangeAppCategory,
  onChangeAppUpload,
  onChangeAppAlias,
  onQuickAddMonitor,
  notify,
}: {
  bundle: UsageBundleView | null
  live: LiveStatus | null
  externalCategoryJump: string | null
  onConsumeExternalCategoryJump: () => void
  onRefresh: () => void
  onChangeAppCategory: (appId: string, categoryIdOrEmpty: string) => Promise<void> | void
  onChangeAppUpload: (appId: string, allow: boolean) => Promise<void> | void
  onChangeAppAlias: (appId: string, alias: string) => Promise<void> | void
  onQuickAddMonitor: (exePath: string, rawName: string) => Promise<void> | void
  notify: (t: string, b: string, i?: 'success' | 'error' | 'info') => void
}) {
  const todayStr = todayDateString()

  // 大分类四段轮廓切换：0 = 全部，1 = 游戏统计，2 = 软件应用，3 = 系统与后台
  const [majorTab, setMajorTab] = React.useState(0)
  const [subCategoryId, setSubCategoryId] = React.useState('all')
  // 0 = 单日，1 = 近 7 天累计，2 = 近 14 天累计，3 = 近 30 天累计
  const [rangeMode, setRangeMode] = React.useState(0)
  const [selectedDate, setSelectedDate] = React.useState(todayStr)
  const [showCalendar, setShowCalendar] = React.useState(false)
  const [arbitraryDaySnap, setArbitraryDaySnap] = React.useState<DaySnapshotView | null>(null)

  const [searchQuery, setSearchQuery] = React.useState('')
  // 0 = 按使用时长，1 = 按启动次数，2 = 按最近活跃
  const [sortMode, setSortMode] = React.useState(0)
  const [detailAppId, setDetailAppId] = React.useState<string | null>(null)

  const allCategories = bundle?.categories || []
  const recent30Days = bundle?.recent_days || []
  const recent14Days = React.useMemo(
    () => (recent30Days.length <= 14 ? recent30Days : recent30Days.slice(recent30Days.length - 14)),
    [recent30Days],
  )
  const recent7Days = React.useMemo(
    () => (recent30Days.length <= 7 ? recent30Days : recent30Days.slice(recent30Days.length - 7)),
    [recent30Days],
  )
  const recordedDatesSet = React.useMemo(
    () => new Set(bundle?.recorded_dates || [todayStr]),
    [bundle?.recorded_dates, todayStr],
  )

  // 从概览页点击分类进度条跳转过来时，自动切到对应大分类和小分类
  React.useEffect(() => {
    if (!externalCategoryJump) return
    if (externalCategoryJump === 'system') {
      setMajorTab(3)
      setSubCategoryId('all')
    } else if (externalCategoryJump === 'game') {
      setMajorTab(1)
      setSubCategoryId('all')
    } else {
      setMajorTab(2)
      setSubCategoryId(externalCategoryJump)
    }
    onConsumeExternalCategoryJump()
  }, [externalCategoryJump, onConsumeExternalCategoryJump])

  // 当选择超出近 30 天内存快照的历史日期时，按需向 Go 后端拉取单日快照
  const currentDaySnap = React.useMemo(() => {
    return (
      recent30Days.find((d) => d.date === selectedDate) ||
      (arbitraryDaySnap?.date === selectedDate ? arbitraryDaySnap : null)
    )
  }, [selectedDate, recent30Days, arbitraryDaySnap])

  React.useEffect(() => {
    if (rangeMode !== 0) return
    if (recent30Days.some((d) => d.date === selectedDate)) return
    let alive = true
    api
      .getDaySnapshot(selectedDate)
      .then((snap) => {
        if (alive) setArbitraryDaySnap(snap)
      })
      .catch(() => {})
    return () => {
      alive = false
    }
  }, [rangeMode, selectedDate, recent30Days])

  const rawEntries: AggregatedAppEntry[] = React.useMemo(() => {
    if (rangeMode === 0) {
      return (currentDaySnap?.apps || []).map((a) => ({
        item: a,
        totalSeconds: a.seconds,
        totalLaunches: a.launches,
        lastUsedMs: a.last_used_at,
        activeDays: 1,
        mergedVideos: a.videos || [],
      }))
    }

    const sourceSnaps =
      rangeMode === 1 ? recent7Days : rangeMode === 2 ? recent14Days : recent30Days
    const map = new Map<string, AggregatedAppEntry>()

    for (const snap of sourceSnaps) {
      for (const a of snap.apps || []) {
        const key = a.id.toLowerCase()
        const prev = map.get(key)
        if (!prev) {
          map.set(key, {
            item: a,
            totalSeconds: a.seconds,
            totalLaunches: a.launches,
            lastUsedMs: a.last_used_at,
            activeDays: 1,
            mergedVideos: a.videos || [],
          })
        } else {
          map.set(key, {
            item: a.last_used_at >= prev.lastUsedMs ? a : prev.item,
            totalSeconds: prev.totalSeconds + a.seconds,
            totalLaunches: prev.totalLaunches + a.launches,
            lastUsedMs: Math.max(prev.lastUsedMs, a.last_used_at),
            activeDays: prev.activeDays + 1,
            mergedVideos: mergeVideos(prev.mergedVideos, a.videos),
          })
        }
      }
    }
    return Array.from(map.values())
  }, [rangeMode, currentDaySnap, recent7Days, recent14Days, recent30Days])

  // 小分类下拉菜单项（根据当前大分类动态联动）
  const subCatDefs = React.useMemo(() => {
    if (majorTab === 2) {
      return allCategories.filter((c) => c.id !== 'game' && c.id !== 'system')
    }
    if (majorTab === 0) {
      return allCategories
    }
    return []
  }, [allCategories, majorTab])

  const subCatOptions = React.useMemo(() => {
    if (majorTab === 1) {
      return ['全部游戏', 'OLED 已监控游戏', '普通识别游戏']
    }
    if (majorTab === 3) {
      return ['全部系统应用', '自动识别系统', '手动归为系统']
    }
    return ['全部分类', ...subCatDefs.map((c) => c.name)]
  }, [majorTab, subCatDefs])

  const subCatSelectedIndex = React.useMemo(() => {
    if (majorTab === 1) {
      if (subCategoryId === 'game_monitored') return 1
      if (subCategoryId === 'game_unmonitored') return 2
      return 0
    }
    if (majorTab === 3) {
      if (subCategoryId === 'sys_auto') return 1
      if (subCategoryId === 'sys_manual') return 2
      return 0
    }
    if (subCategoryId === 'all') return 0
    const idx = subCatDefs.findIndex((c) => c.id === subCategoryId)
    return idx >= 0 ? idx + 1 : 0
  }, [majorTab, subCategoryId, subCatDefs])

  const filteredEntries = React.useMemo(() => {
    const q = searchQuery.trim().toLowerCase()
    const list = rawEntries.filter((entry) => {
      const app = entry.item
      if (majorTab === 1 && app.category_id !== 'game') return false
      if (majorTab === 2 && (app.category_id === 'game' || app.category_id === 'system')) {
        return false
      }
      if (majorTab === 3 && app.category_id !== 'system') return false

      if (majorTab === 1) {
        if (subCategoryId === 'game_monitored' && !app.monitored) return false
        if (subCategoryId === 'game_unmonitored' && app.monitored) return false
      } else if (majorTab === 3) {
        if (subCategoryId === 'sys_auto' && app.manual_category) return false
        if (subCategoryId === 'sys_manual' && !app.manual_category) return false
      } else if (subCategoryId !== 'all' && app.category_id !== subCategoryId) {
        return false
      }

      if (!q) return true
      return (
        app.name.toLowerCase().includes(q) ||
        app.raw_name.toLowerCase().includes(q) ||
        app.process.toLowerCase().includes(q) ||
        app.id.toLowerCase().includes(q) ||
        entry.mergedVideos.some((v) => v.title.toLowerCase().includes(q))
      )
    })

    return list.sort((a, b) => {
      if (sortMode === 1) {
        return b.totalLaunches - a.totalLaunches || b.totalSeconds - a.totalSeconds
      }
      if (sortMode === 2) {
        return b.lastUsedMs - a.lastUsedMs || b.totalSeconds - a.totalSeconds
      }
      return b.totalSeconds - a.totalSeconds
    })
  }, [rawEntries, majorTab, subCategoryId, searchQuery, sortMode])

  const totalFilteredSum = React.useMemo(
    () => filteredEntries.reduce((acc, e) => acc + e.totalSeconds, 0),
    [filteredEntries],
  )
  const totalFilteredLaunches = React.useMemo(
    () => filteredEntries.reduce((acc, e) => acc + e.totalLaunches, 0),
    [filteredEntries],
  )
  const totalFilteredDenom = Math.max(1, totalFilteredSum)
  const canForward = selectedDate < todayStr
  const rangeLabel =
    rangeMode === 1 ? '近 7 天' : rangeMode === 2 ? '近 14 天' : '近 30 天'

  return (
    <div className="mi-page-inner">
      <GlassTopAppBar
        title="应用统计"
        actions={
          <button
            type="button"
            className="mi-glass-icon-btn"
            onClick={onRefresh}
            title="刷新统计"
          >
            <Icons.Sync size={18} />
          </button>
        }
      />

      {/* 顶部大分类分段切换：游戏与日常软件并列同级深度展示 */}
      <TabRowWithContour
        tabs={['全部', '游戏统计', '日常软件', '系统与后台']}
        selectedIndex={majorTab}
        onSelect={(idx) => {
          setMajorTab(idx)
          setSubCategoryId('all')
        }}
      />

      {/* 多维筛选控制卡（无任何横向滚动条） */}
      <MiuixCard padding={13} style={{ display: 'flex', flexDirection: 'column', gap: 9 }}>
        {/* 第一行：日历日期步进栏 + 范围下拉 */}
        <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
          {rangeMode === 0 ? (
            <div
              style={{
                flex: 1,
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                padding: '2px 4px',
                borderRadius: 11,
                background: 'var(--mi-secondary)',
              }}
            >
              <button
                type="button"
                className="mi-glass-icon-btn"
                style={{ width: 32, height: 32, border: 'none' }}
                onClick={() => setSelectedDate(stepDateString(selectedDate, -1))}
                title="前一天"
              >
                <Icons.ChevronLeft size={16} />
              </button>

              <button
                type="button"
                onClick={() => setShowCalendar(true)}
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  gap: 6,
                  padding: '5px 10px',
                  borderRadius: 8,
                  border: 'none',
                  background: 'transparent',
                  color: 'var(--mi-text)',
                  fontSize: 13.2,
                  fontWeight: 680,
                  cursor: 'pointer',
                  fontVariantNumeric: 'tabular-nums',
                }}
              >
                <Icons.Calendar size={15} color="var(--mi-primary)" />
                <span>{selectedDate}</span>
              </button>

              <button
                type="button"
                className="mi-glass-icon-btn"
                style={{ width: 32, height: 32, border: 'none' }}
                disabled={!canForward}
                onClick={() => {
                  if (!canForward) return
                  const next = stepDateString(selectedDate, 1)
                  setSelectedDate(next > todayStr ? todayStr : next)
                }}
                title="后一天"
              >
                <Icons.ChevronRight size={16} />
              </button>
            </div>
          ) : (
            <div
              style={{
                flex: 1,
                padding: '8.5px 12px',
                borderRadius: 11,
                background: 'var(--mi-secondary)',
                fontSize: 12.6,
                fontWeight: 560,
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                whiteSpace: 'nowrap',
              }}
            >
              {rangeLabel} · {filteredEntries.length} 款 · {formatDurationCompact(totalFilteredSum)}
            </div>
          )}

          <CompactDropdownFilter
            options={['单日', '近 7 天', '近 14 天', '近 30 天']}
            selectedIndex={rangeMode}
            onSelectIndex={setRangeMode}
            highlighted={rangeMode !== 0}
            style={{ width: 126 }}
          />
        </div>

        {/* 第二行：小分类下拉 + 排序方式下拉 */}
        <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8 }}>
          <CompactDropdownFilter
            labelPrefix="小分类"
            options={subCatOptions}
            selectedIndex={subCatSelectedIndex}
            highlighted={subCategoryId !== 'all'}
            onSelectIndex={(idx) => {
              if (majorTab === 1) {
                setSubCategoryId(
                  idx === 1 ? 'game_monitored' : idx === 2 ? 'game_unmonitored' : 'all',
                )
              } else if (majorTab === 3) {
                setSubCategoryId(idx === 1 ? 'sys_auto' : idx === 2 ? 'sys_manual' : 'all')
              } else {
                setSubCategoryId(idx === 0 ? 'all' : subCatDefs[idx - 1]?.id || 'all')
              }
            }}
          />

          <CompactDropdownFilter
            labelPrefix="排序"
            options={['按时长', '按启动次数', '最近活跃']}
            selectedIndex={sortMode}
            highlighted={sortMode !== 0}
            onSelectIndex={setSortMode}
          />
        </div>

        {/* 第三行：搜索框 */}
        <MiuixInput
          value={searchQuery}
          onChange={setSearchQuery}
          icon={<Icons.Search size={16} />}
          placeholder={`搜索软件、游戏、进程或视频标题（共 ${filteredEntries.length} 款 · ${formatDuration(totalFilteredSum)}）`}
        />
      </MiuixCard>

      {/* 游戏统计专属汇总横幅（当切到「游戏统计」分栏时额外呈现游戏概览卡片） */}
      {majorTab === 1 ? (
        <MiuixCard padding={14}>
          <div
            style={{
              display: 'grid',
              gridTemplateColumns: 'repeat(auto-fit, minmax(150px, 1fr))',
              gap: 9,
            }}
          >
            <MetricTile
              label={rangeMode === 0 ? '当日游戏总时长' : `${rangeLabel}游戏总时长`}
              value={formatDuration(totalFilteredSum)}
              accent="#3482FF"
            />
            <MetricTile
              label="运行过的游戏"
              value={`${filteredEntries.length} 款`}
              sub={filteredEntries[0] ? `最久: ${filteredEntries[0].item.name}` : undefined}
              accent="#10B981"
            />
            <MetricTile
              label="累计启动会话"
              value={`${totalFilteredLaunches} 次`}
              sub={
                live?.running
                  ? `当前运行: ${live.blog_name || live.name}`
                  : '无正在运行游戏'
              }
              accent="#F59E0B"
            />
          </div>
        </MiuixCard>
      ) : null}

      {/* 排行明细列表 */}
      {filteredEntries.length === 0 ? (
        <MiuixCard padding={24}>
          <div style={{ fontSize: 13.5, color: 'var(--mi-text-muted)', textAlign: 'center' }}>
            当前筛选条件下暂无使用记录
          </div>
        </MiuixCard>
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 9 }}>
          {filteredEntries.map((entry) => {
            const item = entry.item
            const pct = Math.round((entry.totalSeconds * 100) / totalFilteredDenom)
            const widthPct = Math.max(2, Math.min(100, (entry.totalSeconds * 100) / totalFilteredDenom))
            const clockStr = formatLastUsedClock(entry.lastUsedMs)
            const videoCount = entry.mergedVideos.length

            return (
              <MiuixCard
                key={item.id}
                padding="12px 14px"
                onClick={() => setDetailAppId(item.id)}
              >
                <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
                  <AppIconAvatar
                    icon={item.icon}
                    name={item.name}
                    isMedia={item.is_media}
                    size={42}
                    radius={11}
                  />

                  <div style={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', gap: 6 }}>
                    <div
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        gap: 8,
                      }}
                    >
                      <div style={{ display: 'flex', alignItems: 'center', gap: 6, minWidth: 0 }}>
                        <span
                          style={{
                            fontSize: 14.5,
                            fontWeight: 670,
                            overflow: 'hidden',
                            textOverflow: 'ellipsis',
                            whiteSpace: 'nowrap',
                          }}
                        >
                          {item.name}
                        </span>
                        <CategoryBadge
                          name={item.category_name}
                          colorHex={item.category_color_hex}
                          isManual={item.manual_category}
                        />
                        {item.monitored ? (
                          <span
                            style={{
                              fontSize: 10.5,
                              padding: '1.5px 6px',
                              borderRadius: 6,
                              background: 'var(--mi-secondary)',
                              color: 'var(--mi-text-muted)',
                              fontWeight: 600,
                              flexShrink: 0,
                            }}
                          >
                            OLED: {item.oled_display}
                          </span>
                        ) : null}
                      </div>

                      <span
                        style={{
                          fontSize: 14,
                          fontWeight: 740,
                          fontVariantNumeric: 'tabular-nums',
                          flexShrink: 0,
                        }}
                      >
                        {formatDuration(entry.totalSeconds)}
                      </span>
                    </div>

                    <div
                      style={{
                        height: 5,
                        width: '100%',
                        borderRadius: 999,
                        background: 'var(--mi-secondary)',
                        overflow: 'hidden',
                      }}
                    >
                      <div
                        style={{
                          height: '100%',
                          width: `${widthPct}%`,
                          borderRadius: 999,
                          background: item.category_color_hex || 'var(--mi-primary)',
                          transition: 'width 0.22s ease',
                        }}
                      />
                    </div>

                    <div
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        fontSize: 11.5,
                        color: 'var(--mi-text-muted)',
                      }}
                    >
                      <span>
                        启动 {entry.totalLaunches} 次
                        {rangeMode !== 0
                          ? ` · 活跃 ${entry.activeDays} 天`
                          : clockStr
                            ? ` · 最近 ${clockStr}`
                            : ''}
                        {videoCount > 0 ? ` · 观看 ${videoCount} 个视频` : ''}
                      </span>

                      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
                        <span
                          style={{
                            width: 6,
                            height: 6,
                            borderRadius: '50%',
                            background: item.allow_upload ? '#10B981' : 'var(--mi-disabled)',
                          }}
                        />
                        {item.allow_upload ? '上报' : '仅本地'} · {pct}%
                      </span>
                    </div>
                  </div>
                </div>
              </MiuixCard>
            )
          })}
        </div>
      )}

      {/* Miuix 月历选日弹窗 */}
      <CalendarPickerDialog
        open={showCalendar}
        selectedDate={selectedDate}
        recordedDates={recordedDatesSet}
        onSelectDate={(picked) => {
          setSelectedDate(picked)
          setRangeMode(0)
        }}
        onClose={() => setShowCalendar(false)}
      />

      {/* 单应用 / 游戏 / 视频源深度详情毛玻璃弹窗 */}
      {detailAppId ? (
        <AppDetailGlassDialog
          appId={detailAppId}
          selectedDaySnap={currentDaySnap}
          recent14Days={recent14Days}
          allCategories={allCategories}
          recentSessions={bundle?.recent_sessions || []}
          onClose={() => setDetailAppId(null)}
          onChangeAppCategory={onChangeAppCategory}
          onChangeAppUpload={onChangeAppUpload}
          onChangeAppAlias={onChangeAppAlias}
          onQuickAddMonitor={onQuickAddMonitor}
          notify={notify}
        />
      ) : null}
    </div>
  )
}

function AppDetailGlassDialog({
  appId,
  selectedDaySnap,
  recent14Days,
  allCategories,
  recentSessions,
  onClose,
  onChangeAppCategory,
  onChangeAppUpload,
  onChangeAppAlias,
  onQuickAddMonitor,
  notify,
}: {
  appId: string
  selectedDaySnap: DaySnapshotView | null
  recent14Days: DaySnapshotView[]
  allCategories: CategoryDef[]
  recentSessions: GameSessionView[]
  onClose: () => void
  onChangeAppCategory: (appId: string, categoryIdOrEmpty: string) => Promise<void> | void
  onChangeAppUpload: (appId: string, allow: boolean) => Promise<void> | void
  onChangeAppAlias: (appId: string, alias: string) => Promise<void> | void
  onQuickAddMonitor: (exePath: string, rawName: string) => Promise<void> | void
  notify: (t: string, b: string, i?: 'success' | 'error' | 'info') => void
}) {
  const low = appId.toLowerCase()
  const baseProc = low.includes('#') ? low.split('#')[0] : low

  const dayApp = selectedDaySnap?.apps?.find((a) => a.id.toLowerCase() === low)
  const latestApp = React.useMemo(() => {
    if (dayApp) return dayApp
    for (let i = recent14Days.length - 1; i >= 0; i--) {
      const hit = recent14Days[i].apps?.find((a) => a.id.toLowerCase() === low)
      if (hit) return hit
    }
    return null
  }, [dayApp, recent14Days, low])

  const trendDates = React.useMemo(() => recent14Days.map((d) => d.date), [recent14Days])
  const trendSecs = React.useMemo(
    () =>
      recent14Days.map(
        (d) => d.apps?.find((a) => a.id.toLowerCase() === low)?.seconds || 0,
      ),
    [recent14Days, low],
  )
  const total14dSec = React.useMemo(() => trendSecs.reduce((a, b) => a + b, 0), [trendSecs])
  const total7dSec = React.useMemo(
    () => trendSecs.slice(-7).reduce((a, b) => a + b, 0),
    [trendSecs],
  )

  const initialIdx = React.useMemo(() => {
    if (selectedDaySnap?.date) {
      const idx = trendDates.indexOf(selectedDaySnap.date)
      if (idx >= 0) return idx
    }
    return Math.max(0, trendDates.length - 1)
  }, [trendDates, selectedDaySnap?.date])

  const [selectedTrendIdx, setSelectedTrendIdx] = React.useState(initialIdx)
  const [userPickedBar, setUserPickedBar] = React.useState(false)

  React.useEffect(() => {
    setSelectedTrendIdx(initialIdx)
    setUserPickedBar(false)
  }, [appId, initialIdx])

  const activeSnap =
    userPickedBar || !selectedDaySnap
      ? recent14Days[selectedTrendIdx] || selectedDaySnap
      : selectedDaySnap
  const activeApp = activeSnap?.apps?.find((a) => a.id.toLowerCase() === low)
  const activeHourly = activeApp?.hourly_seconds || new Array(24).fill(0)
  const activeVideos = activeApp?.videos || []

  // 匹配该游戏的近期游玩会话时间轴
  const matchedSessions = React.useMemo(() => {
    if (!latestApp) return []
    return recentSessions
      .filter(
        (s) =>
          (latestApp.monitor_id && s.game_id === latestApp.monitor_id) ||
          s.process.toLowerCase() === baseProc,
      )
      .slice(0, 12)
  }, [recentSessions, latestApp, baseProc])

  const [showAliasEditor, setShowAliasEditor] = React.useState(false)
  const [aliasInput, setAliasInput] = React.useState(latestApp?.name || '')

  React.useEffect(() => {
    if (latestApp) setAliasInput(latestApp.name)
  }, [latestApp])

  if (!latestApp) return null

  const autoCatName =
    allCategories.find((c) => c.id === latestApp.auto_category_id)?.name || '自动'
  const dropdownOptions = [`自动分类 (${autoCatName})`, ...allCategories.map((c) => c.name)]
  const currentDropdownIdx = !latestApp.manual_category
    ? 0
    : Math.max(0, allCategories.findIndex((c) => c.id === latestApp.category_id) + 1)

  const accentColor = latestApp.category_color_hex || '#3482FF'

  return (
    <GlassDialog
      open={true}
      title={latestApp.name}
      maxWidth={560}
      onClose={onClose}
      footer={
        <button type="button" className="mi-btn secondary" style={{ width: '100%' }} onClick={onClose}>
          关闭
        </button>
      }
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
        {/* 头部程序概览 */}
        <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
          <AppIconAvatar
            icon={latestApp.icon}
            name={latestApp.name}
            isMedia={latestApp.is_media}
            size={46}
            radius={12}
          />
          <div style={{ flex: 1, minWidth: 0 }}>
            <div
              style={{
                fontSize: 12,
                color: 'var(--mi-text-muted)',
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                whiteSpace: 'nowrap',
              }}
              title={latestApp.exe || latestApp.process}
            >
              {latestApp.exe || latestApp.process}
            </div>
            <div style={{ fontSize: 12.8, fontWeight: 600, color: 'var(--mi-text-sec)', marginTop: 3 }}>
              {activeSnap?.date || '当日'} {formatDuration(activeApp?.seconds || 0)} · 近7天{' '}
              {formatDurationCompact(total7dSec)} · 近14天 {formatDurationCompact(total14dSec)}
            </div>
          </div>
        </div>

        {/* 1. 所选日 24 小时活跃分布 */}
        {activeSnap ? (
          <div>
            <div
              style={{
                fontSize: 12.3,
                fontWeight: 660,
                color: 'var(--mi-text-sec)',
                marginBottom: 6,
              }}
            >
              {activeSnap.date} · 24 小时分布（{formatDuration(activeApp?.seconds || 0)} · 启动{' '}
              {activeApp?.launches || 0} 次）
            </div>
            <HourlyDistributionChart
              hourlySeconds={activeHourly}
              barColor={accentColor}
              height={56}
            />
          </div>
        ) : null}

        {/* 2. 近 14 天可点选趋势柱状图 */}
        <div>
          <div
            style={{
              fontSize: 12.3,
              fontWeight: 660,
              color: 'var(--mi-text-sec)',
              marginBottom: 6,
            }}
          >
            近 14 天趋势（{trendDates[selectedTrendIdx] || ''} ·{' '}
            {formatDurationCompact(trendSecs[selectedTrendIdx] || 0)}，点击任意柱子切换单日分时）
          </div>
          <DailyBarsChart
            dates={trendDates}
            valuesSec={trendSecs}
            selectedIndex={selectedTrendIdx}
            onSelectIndex={(idx) => {
              setSelectedTrendIdx(idx)
              setUserPickedBar(true)
            }}
            barColor={accentColor}
            height={72}
          />
        </div>

        {/* 3. 当日观看过的具体视频清单（B站 / YouTube / 本地播放器） */}
        {activeVideos.length > 0 ? (
          <div>
            <HorizontalDivider margin="2px 0 10px" />
            <div
              style={{
                fontSize: 12.5,
                fontWeight: 700,
                color: 'var(--mi-text-sec)',
                marginBottom: 7,
              }}
            >
              {activeSnap?.date} 观看视频明细（{activeVideos.length} 条）
            </div>
            <div
              style={{
                display: 'flex',
                flexDirection: 'column',
                gap: 6,
                maxHeight: 175,
                overflowY: 'auto',
              }}
            >
              {activeVideos.map((v, idx) => (
                <div
                  key={`${v.title}-${idx}`}
                  style={{
                    padding: '8px 11px',
                    borderRadius: 10,
                    background: 'var(--mi-secondary)',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    gap: 10,
                  }}
                >
                  <div style={{ minWidth: 0, flex: 1 }}>
                    <div
                      style={{
                        fontSize: 12.8,
                        fontWeight: 620,
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                      title={v.title}
                    >
                      {v.title}
                    </div>
                    <div style={{ fontSize: 11.2, color: 'var(--mi-text-muted)', marginTop: 1 }}>
                      {[
                        v.site,
                        v.artist,
                        v.last_watched_at ? formatLastUsedClock(v.last_watched_at) : '',
                      ]
                        .filter(Boolean)
                        .join(' · ')}
                    </div>
                  </div>
                  <span
                    style={{
                      fontSize: 12.2,
                      fontWeight: 700,
                      color: '#EC4899',
                      fontVariantNumeric: 'tabular-nums',
                      flexShrink: 0,
                    }}
                  >
                    {formatDuration(v.seconds)}
                  </span>
                </div>
              ))}
            </div>
          </div>
        ) : null}

        {/* 4. 游戏近期游玩会话时间轴 */}
        {matchedSessions.length > 0 ? (
          <div>
            <HorizontalDivider margin="2px 0 10px" />
            <div
              style={{
                fontSize: 12.5,
                fontWeight: 700,
                color: 'var(--mi-text-sec)',
                marginBottom: 7,
              }}
            >
              近期游戏会话时间轴（最近 {matchedSessions.length} 次）
            </div>
            <div
              style={{
                display: 'flex',
                flexDirection: 'column',
                gap: 5,
                maxHeight: 155,
                overflowY: 'auto',
              }}
            >
              {matchedSessions.map((s, idx) => (
                <div
                  key={`${s.start}-${idx}`}
                  style={{
                    padding: '7px 11px',
                    borderRadius: 10,
                    background: 'var(--mi-secondary)',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    fontSize: 12.3,
                  }}
                >
                  <span style={{ color: 'var(--mi-text-sec)', fontVariantNumeric: 'tabular-nums' }}>
                    {fmtClock(s.start)}
                    {s.end > s.start ? ` ~ ${fmtClockHM(s.end)}` : ''}
                  </span>
                  <span style={{ fontWeight: 700, fontVariantNumeric: 'tabular-nums' }}>
                    {formatDuration(s.dur)}
                  </span>
                </div>
              ))}
            </div>
          </div>
        ) : null}

        {/* 5. 快捷分类、上传开关、改名与加入 OLED 监控 */}
        <MiuixCard padding={0} style={{ overflow: 'hidden' }}>
          <GlassDropdownPreference
            title="所属分类"
            options={dropdownOptions}
            selectedIndex={currentDropdownIdx}
            onSelectIndex={(idx) => {
              if (idx === 0) {
                void onChangeAppCategory(latestApp.id, '')
              } else {
                const picked = allCategories[idx - 1]
                if (picked) void onChangeAppCategory(latestApp.id, picked.id)
              }
            }}
          />

          <SwitchPreference
            title="允许上传到博客"
            checked={latestApp.allow_upload}
            onChange={(checked) => void onChangeAppUpload(latestApp.id, checked)}
          />

          <ArrowPreference
            title="自定义展示名称"
            endText={latestApp.name}
            onClick={() => setShowAliasEditor((v) => !v)}
          />

          {!latestApp.is_media && latestApp.exe && !latestApp.monitored ? (
            <ArrowPreference
              title="加入 ESP32 OLED 游戏监控库"
              summary="开启进程级后台累计与桌面小屏推送（自动穿透启动器）"
              endText="一键加入"
              onClick={async () => {
                if (latestApp.exe) {
                  await onQuickAddMonitor(latestApp.exe, latestApp.name)
                }
              }}
            />
          ) : null}

          {latestApp.exe ? (
            <ArrowPreference
              title="打开程序所在文件夹"
              onClick={() => {
                api
                  .openGameFolder(latestApp.exe!)
                  .catch((e) => notify('打开失败', String(e?.message ?? e), 'error'))
              }}
            />
          ) : null}
        </MiuixCard>

        {showAliasEditor ? (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            <MiuixInput
              value={aliasInput}
              onChange={setAliasInput}
              placeholder={latestApp.raw_name}
              autoFocus
            />
            <div style={{ display: 'flex', gap: 8 }}>
              <button
                type="button"
                className="mi-btn secondary"
                style={{ flex: 1 }}
                onClick={() => {
                  void onChangeAppAlias(latestApp.id, '')
                  setShowAliasEditor(false)
                }}
              >
                恢复原名
              </button>
              <button
                type="button"
                className="mi-btn primary"
                style={{ flex: 1 }}
                onClick={() => {
                  void onChangeAppAlias(latestApp.id, aliasInput.trim())
                  setShowAliasEditor(false)
                }}
              >
                保存名称
              </button>
            </div>
          </div>
        ) : null}
      </div>
    </GlassDialog>
  )
}
