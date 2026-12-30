import React from 'react'
import {
  CategoryStatItem,
  Config,
  DaySnapshotView,
  LiveStatus,
  UsageBundleView,
} from '../api'
import { Icons } from '../components/Icons'
import {
  AppIconAvatar,
  DailyBarsChart,
  FilterChipPill,
  GlassTopAppBar,
  HorizontalDivider,
  HourlyDistributionChart,
  MetricTile,
  MiuixCard,
} from '../components/MiuixKit'
import {
  fmtHMS,
  formatDuration,
  formatDurationCompact,
  formatShortMonthDay,
  formatSyncAgo,
} from '../util'

export default function OverviewPage({
  live,
  config,
  bundle,
  syncing,
  showSystemInOverview,
  onToggleShowSystem,
  onRefresh,
  onSyncNow,
  onJumpToPage,
  onJumpToStatsCategory,
}: {
  live: LiveStatus | null
  config: Config | null
  bundle: UsageBundleView | null
  syncing: boolean
  showSystemInOverview: boolean
  onToggleShowSystem: (next: boolean) => void
  onRefresh: () => void
  onSyncNow: () => void
  onJumpToPage: (page: 'overview' | 'stats' | 'apps' | 'games' | 'settings') => void
  onJumpToStatsCategory: (categoryId: string) => void
}) {
  // 0 = 今日, 1 = 近 7 天汇总, 2 = 近 14 天汇总
  const [rangeTab, setRangeTab] = React.useState<0 | 1 | 2>(0)
  const [focusedBarDate, setFocusedBarDate] = React.useState<string | null>(null)

  const todaySnap: DaySnapshotView = React.useMemo(
    () =>
      bundle?.today || {
        date: '',
        total_all_seconds: live?.daily_screen_seconds || 0,
        total_user_seconds: live?.daily_screen_seconds || 0,
        total_allowed_seconds: 0,
        game_seconds: live?.today || 0,
        media_seconds: live?.daily_media_seconds || 0,
        total_launches: 0,
        hourly_seconds: new Array(24).fill(0),
        categories: [],
        apps: [],
      },
    [bundle?.today, live?.daily_screen_seconds, live?.daily_media_seconds, live?.today],
  )

  const recent14Days = React.useMemo(() => {
    const all = bundle?.recent_days || []
    return all.length <= 14 ? all : all.slice(all.length - 14)
  }, [bundle?.recent_days])

  const chartSpan = rangeTab === 2 ? 14 : 7
  const trendDays = React.useMemo(() => {
    return recent14Days.length <= chartSpan
      ? recent14Days
      : recent14Days.slice(recent14Days.length - chartSpan)
  }, [recent14Days, chartSpan])

  const selectedBarIndex: number | null = React.useMemo(() => {
    if (focusedBarDate) {
      const idx = trendDays.findIndex((d) => d.date === focusedBarDate)
      return idx >= 0 ? idx : null
    }
    if (rangeTab === 0) {
      return Math.max(0, trendDays.length - 1)
    }
    return null
  }, [rangeTab, focusedBarDate, trendDays])

  const topUserApp = React.useMemo(() => {
    const list = todaySnap.apps || []
    return (
      list.find((a) => showSystemInOverview || a.category_id !== 'system') || list[0] || null
    )
  }, [todaySnap.apps, showSystemInOverview])

  const displayedTodaySec = showSystemInOverview
    ? todaySnap.total_all_seconds
    : todaySnap.total_user_seconds

  // 根据「今日 / 7天 / 14天 / 点击的某根单日柱子」实时联动计算 24 小时分布与分类统计
  const linkedScope = React.useMemo(() => {
    const singleSnap: DaySnapshotView | null =
      selectedBarIndex !== null
        ? trendDays[selectedBarIndex] || todaySnap
        : rangeTab === 0
          ? todaySnap
          : null

    if (singleSnap) {
      const isToday = singleSnap.date === todaySnap.date
      const titlePrefix = isToday ? '今日' : formatShortMonthDay(singleSnap.date)
      const hourly = new Array(24).fill(0)
      if (showSystemInOverview) {
        for (let h = 0; h < 24; h++) hourly[h] = singleSnap.hourly_seconds?.[h] || 0
      } else {
        for (const app of singleSnap.apps || []) {
          if (app.category_id === 'system') continue
          for (let h = 0; h < 24; h++) {
            hourly[h] = Math.min(3600, hourly[h] + (app.hourly_seconds?.[h] || 0))
          }
        }
      }
      const categories = showSystemInOverview
        ? singleSnap.categories || []
        : (singleSnap.categories || []).filter((c) => c.category_id !== 'system')

      return { titlePrefix, hourlySeconds: hourly, categories }
    }

    const titlePrefix = rangeTab === 2 ? '近 14 天' : '近 7 天'
    const hourly = new Array(24).fill(0)
    const buckets = new Map<
      string,
      { id: string; name: string; color: string; seconds: number; apps: Set<string> }
    >()

    for (const snap of trendDays) {
      for (const app of snap.apps || []) {
        if (!showSystemInOverview && app.category_id === 'system') continue
        for (let h = 0; h < 24; h++) {
          hourly[h] += app.hourly_seconds?.[h] || 0
        }
        let b = buckets.get(app.category_id)
        if (!b) {
          b = {
            id: app.category_id,
            name: app.category_name,
            color: app.category_color_hex,
            seconds: 0,
            apps: new Set(),
          }
          buckets.set(app.category_id, b)
        }
        b.seconds += app.seconds
        b.apps.add(app.id.toLowerCase())
      }
    }

    const categories: CategoryStatItem[] = Array.from(buckets.values())
      .filter((b) => b.seconds > 0)
      .sort((a, b) => b.seconds - a.seconds)
      .map((b) => ({
        category_id: b.id,
        category_name: b.name,
        color_hex: b.color,
        seconds: b.seconds,
        app_count: b.apps.size,
      }))

    return { titlePrefix, hourlySeconds: hourly, categories }
  }, [rangeTab, selectedBarIndex, trendDays, todaySnap, showSystemInOverview])

  const values = React.useMemo(
    () =>
      trendDays.map((d) =>
        showSystemInOverview ? d.total_all_seconds : d.total_user_seconds,
      ),
    [trendDays, showSystemInOverview],
  )
  const dates = React.useMemo(() => trendDays.map((d) => d.date), [trendDays])
  const sumSec = React.useMemo(() => values.reduce((a, b) => a + b, 0), [values])
  const nonZeroDays = Math.max(1, values.filter((v) => v > 0).length)
  const avgSec = Math.floor(sumSec / nonZeroDays)
  const sumLaunches = React.useMemo(
    () => trendDays.reduce((a, d) => a + (d.total_launches || 0), 0),
    [trendDays],
  )
  const focusedSnap = selectedBarIndex !== null ? trendDays[selectedBarIndex] || null : null
  const focusedSec = selectedBarIndex !== null ? values[selectedBarIndex] || 0 : 0

  const isPaired = Boolean(bundle?.telemetry_paired)
  const dailyEnabled = config?.daily_usage_enabled !== false
  const lastSyncAt = bundle?.last_upload_at || 0
  const lastSyncOk = bundle?.last_upload_ok ?? true
  const lastSyncMsg = bundle?.last_upload_msg || ''
  const isWarn = !dailyEnabled || (isPaired && !lastSyncOk && lastSyncAt > 0)

  const livePresenceSummary = React.useMemo(() => {
    if (!live) return ''
    if (live.running) return `游戏中 · ${live.blog_name || live.name}`
    if (live.now_watching_title) return `看视频 · ${live.now_watching_site || live.now_watching_title}`
    if (live.now_playing_title) return `听歌 · ${live.now_playing_title}`
    if (live.blog_enabled && live.blog_ok) return '电脑在线已连接'
    return ''
  }, [live])

  return (
    <div className="mi-page-inner">
      <GlassTopAppBar
        title="使用概览"
        actions={
          <button
            type="button"
            className="mi-glass-icon-btn"
            onClick={onRefresh}
            title="刷新数据"
          >
            <Icons.Sync size={18} />
          </button>
        }
      />

      {/* 1. KSU 同款柔和状态指示横幅 */}
      <div
        className={`mi-card ${!dailyEnabled || !isPaired ? 'clickable' : ''}`}
        onClick={() => {
          if (!dailyEnabled || !isPaired) onJumpToPage('settings')
        }}
        style={{
          position: 'relative',
          overflow: 'hidden',
          padding: '16px 18px',
          background: !dailyEnabled
            ? 'var(--mi-status-err-bg)'
            : isWarn
              ? 'var(--mi-status-warn-bg)'
              : 'var(--mi-status-ok-bg)',
          color: !dailyEnabled
            ? 'var(--mi-status-err-fg)'
            : isWarn
              ? 'var(--mi-status-warn-fg)'
              : 'var(--mi-status-ok-fg)',
        }}
      >
        <div
          style={{
            position: 'absolute',
            right: -12,
            bottom: -18,
            opacity: 0.22,
            pointerEvents: 'none',
          }}
        >
          {dailyEnabled && !isWarn ? (
            <Icons.CheckShield size={104} />
          ) : (
            <Icons.AlertCircle size={104} />
          )}
        </div>

        <div
          style={{
            position: 'relative',
            zIndex: 1,
            display: 'flex',
            flexDirection: 'column',
            gap: 6,
          }}
        >
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 12,
            }}
          >
            <span
              style={{
                fontSize: 20,
                fontWeight: 720,
                whiteSpace: 'nowrap',
                overflow: 'hidden',
                textOverflow: 'ellipsis',
              }}
            >
              {!dailyEnabled
                ? '已暂停本地使用统计'
                : syncing
                  ? '正在加密同步…'
                  : isPaired
                    ? '工作中 · 已连接博客'
                    : '工作中 · 本地统计'}
            </span>

            {dailyEnabled && isPaired ? (
              <button
                type="button"
                disabled={syncing}
                onClick={(e) => {
                  e.stopPropagation()
                  onSyncNow()
                }}
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  gap: 5,
                  padding: '6px 13px',
                  borderRadius: 999,
                  border: 'none',
                  background: 'var(--mi-status-ok-pill-bg)',
                  color: 'var(--mi-status-ok-pill-fg)',
                  fontSize: 12.2,
                  fontWeight: 680,
                  cursor: syncing ? 'not-allowed' : 'pointer',
                  flexShrink: 0,
                }}
              >
                <Icons.Sync size={13.5} />
                <span>{syncing ? '同步中' : '同步'}</span>
              </button>
            ) : null}
          </div>

          <div
            style={{
              fontSize: 13,
              opacity: 0.86,
              whiteSpace: 'nowrap',
              overflow: 'hidden',
              textOverflow: 'ellipsis',
            }}
          >
            {!dailyEnabled
              ? '点击前往设置重新开启电脑软件与视频时长统计'
              : isPaired && lastSyncMsg
                ? `${lastSyncMsg} · ${formatSyncAgo(lastSyncAt)}`
                : isPaired
                  ? `设备 ${bundle?.telemetry_device_id} · ${formatSyncAgo(lastSyncAt)}`
                  : '点击前往「设置」一键粘贴博客配对码开启云端加密同步'}
          </div>

          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              gap: 8,
              flexWrap: 'wrap',
              marginTop: 4,
            }}
          >
            <span style={{ fontSize: 13.2, fontWeight: 680 }}>
              Windows 桌面守护 {live?.version ? `v${live.version}` : ''}
            </span>

            <span
              style={{
                padding: '2px 8px',
                borderRadius: 6,
                background: 'var(--mi-status-ok-pill-bg)',
                color: 'var(--mi-status-ok-pill-fg)',
                fontSize: 11.2,
                fontWeight: 600,
              }}
            >
              ESP32: {live?.esp32ok ? `${live.target} 正常` : live?.target || '未连接'}
            </span>

            {livePresenceSummary ? (
              <span
                style={{
                  padding: '2px 8px',
                  borderRadius: 6,
                  background: 'var(--mi-status-ok-pill-bg)',
                  color: 'var(--mi-status-ok-pill-fg)',
                  fontSize: 11.2,
                  fontWeight: 600,
                  maxWidth: 300,
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                实时: {livePresenceSummary}
              </span>
            ) : null}
          </div>
        </div>
      </div>

      {/* 2. 电脑专属：ESP32 OLED 实时游戏计时 + 正在看视频 / 正在听音乐动态舱 */}
      <div
        style={{
          display: 'grid',
          gridTemplateColumns: 'repeat(auto-fit, minmax(290px, 1fr))',
          gap: 12,
        }}
      >
        <MiuixCard
          padding={16}
          onClick={() => onJumpToPage('games')}
          style={{ display: 'flex', flexDirection: 'column', justifyContent: 'space-between', gap: 10 }}
        >
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 7 }}>
              <Icons.Gamepad size={17} color="var(--mi-primary)" />
              <span style={{ fontSize: 14, fontWeight: 700 }}>OLED 游戏监控舱</span>
            </div>
            <span
              style={{
                padding: '2px 8px',
                borderRadius: 999,
                fontSize: 11,
                fontWeight: 700,
                background: live?.running ? 'rgba(16, 185, 129, 0.16)' : 'var(--mi-secondary)',
                color: live?.running ? '#10B981' : 'var(--mi-text-muted)',
              }}
            >
              {live?.running ? 'RUNNING' : `监控库 ${config?.games?.length || 0} 款`}
            </span>
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: 12, minWidth: 0 }}>
            {live?.running ? (
              <AppIconAvatar
                icon={live.game_icon}
                name={live.blog_name || live.name}
                size={44}
                radius={12}
              />
            ) : null}
            <div style={{ minWidth: 0, flex: 1 }}>
              <div
                style={{
                  fontSize: 16.5,
                  fontWeight: 750,
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {live?.running ? live.blog_name || live.name : '当前无监控游戏在运行'}
              </div>
              <div
                style={{
                  fontSize: 11.8,
                  color: 'var(--mi-text-muted)',
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {live?.running
                  ? `OLED: ${live.name}${live.exename ? ` · ${live.exename}` : ''}`
                  : `OLED 小屏正显示今日游戏累计 ${fmtHMS(live?.today || 0)}`}
              </div>
            </div>
            <div
              style={{
                fontFamily: 'ui-monospace, SFMono-Regular, Consolas, monospace',
                fontSize: 23,
                fontWeight: 780,
                fontVariantNumeric: 'tabular-nums',
                color: live?.running ? 'var(--mi-primary)' : 'var(--mi-text)',
                flexShrink: 0,
              }}
            >
              {fmtHMS(live?.running ? live.up : live?.today || 0)}
            </div>
          </div>
        </MiuixCard>

        <MiuixCard
          padding={16}
          style={{ display: 'flex', flexDirection: 'column', justifyContent: 'space-between', gap: 10 }}
        >
          {/* 视频行 */}
          <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0 }}>
            <div
              style={{
                width: 34,
                height: 34,
                borderRadius: 10,
                background: 'rgba(236, 72, 153, 0.13)',
                color: '#EC4899',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                flexShrink: 0,
              }}
            >
              <Icons.Video size={17} />
            </div>
            <div style={{ flex: 1, minWidth: 0 }}>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
                <span
                  style={{
                    fontSize: 13.3,
                    fontWeight: 660,
                    overflow: 'hidden',
                    textOverflow: 'ellipsis',
                    whiteSpace: 'nowrap',
                  }}
                >
                  {live?.now_watching_title || '当前无正在播放的视频'}
                </span>
                <span
                  style={{
                    fontSize: 10.5,
                    padding: '1.5px 7px',
                    borderRadius: 999,
                    background: live?.extension_connected
                      ? 'rgba(16, 185, 129, 0.14)'
                      : 'var(--mi-secondary)',
                    color: live?.extension_connected ? '#10B981' : 'var(--mi-text-muted)',
                    fontWeight: 600,
                    flexShrink: 0,
                  }}
                >
                  {live?.extension_connected ? '扩展已连' : 'SMTC'}
                </span>
              </div>
              <div
                style={{
                  fontSize: 11.5,
                  color: 'var(--mi-text-muted)',
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {live?.now_watching_title
                  ? [live.now_watching_site || live.now_watching_app, live.now_watching_artist]
                      .filter(Boolean)
                      .join(' · ') || '正在播放视频'
                  : '自动识别 B站 / YouTube / PotPlayer'}
              </div>
              {live?.now_watching_title && (live.now_watching_progress || 0) > 0 ? (
                <div
                  style={{
                    height: 4,
                    borderRadius: 999,
                    background: 'var(--mi-secondary)',
                    marginTop: 4,
                    overflow: 'hidden',
                  }}
                >
                  <div
                    style={{
                      height: '100%',
                      width: `${Math.min(100, live.now_watching_progress)}%`,
                      background: '#EC4899',
                      borderRadius: 999,
                    }}
                  />
                </div>
              ) : null}
            </div>
          </div>

          <HorizontalDivider margin="2px 0" />

          {/* 音乐行 */}
          <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0 }}>
            <div
              style={{
                width: 34,
                height: 34,
                borderRadius: 10,
                background: 'rgba(245, 158, 11, 0.14)',
                color: '#F59E0B',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                flexShrink: 0,
              }}
            >
              <Icons.Music size={17} />
            </div>
            <div style={{ flex: 1, minWidth: 0 }}>
              <div
                style={{
                  fontSize: 13.3,
                  fontWeight: 660,
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {live?.now_playing_title || '当前无正在播放的音乐'}
              </div>
              <div
                style={{
                  fontSize: 11.5,
                  color: 'var(--mi-text-muted)',
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {live?.now_playing_title
                  ? [live.now_playing_artist, live.now_playing_app].filter(Boolean).join(' · ')
                  : '网易云音乐 / QQ音乐 / Spotify / Foobar2000'}
              </div>
            </div>
          </div>
        </MiuixCard>
      </div>

      {/* 3. 今日统计 2x2 严格等高指标卡（与手机端 OverviewTab 1:1 对齐） */}
      <MiuixCard padding={16}>
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            marginBottom: 12,
          }}
        >
          <span style={{ fontSize: 15, fontWeight: 720 }}>今日统计</span>
          <span style={{ fontSize: 12, color: 'var(--mi-text-muted)', fontVariantNumeric: 'tabular-nums' }}>
            {todaySnap.date}
          </span>
        </div>

        <div
          style={{
            display: 'grid',
            gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
            gap: 10,
          }}
        >
          <MetricTile
            label="今日时长"
            value={formatDuration(displayedTodaySec)}
            sub={todaySnap.media_seconds > 0 ? `视频 ${formatDurationCompact(todaySnap.media_seconds)}` : undefined}
            accent="var(--mi-primary)"
          />

          <MetricTile
            label={isPaired ? '上报时长' : '游戏时长'}
            value={formatDuration(
              isPaired ? todaySnap.total_allowed_seconds : todaySnap.game_seconds,
            )}
            sub={isPaired && todaySnap.game_seconds > 0 ? `游戏 ${formatDurationCompact(todaySnap.game_seconds)}` : undefined}
            accent="#10B981"
          />

          <MetricTile
            label="活跃软件与启动"
            value={`${(todaySnap.apps || []).filter((a) => a.category_id !== 'system').length} 款`}
            sub={`共启动 ${todaySnap.total_launches || 0} 次`}
            accent="#F59E0B"
          />

          <MetricTile label="最常使用">
            {topUserApp ? (
              <div style={{ display: 'flex', alignItems: 'center', gap: 7, minWidth: 0 }}>
                <AppIconAvatar
                  icon={topUserApp.icon}
                  name={topUserApp.name}
                  isMedia={topUserApp.is_media}
                  size={23}
                  radius={6}
                />
                <span
                  style={{
                    fontSize: 14.5,
                    fontWeight: 720,
                    overflow: 'hidden',
                    textOverflow: 'ellipsis',
                    whiteSpace: 'nowrap',
                    minWidth: 0,
                  }}
                >
                  {topUserApp.name}
                </span>
                <span
                  style={{
                    fontSize: 12.5,
                    fontWeight: 680,
                    color: 'var(--mi-primary)',
                    whiteSpace: 'nowrap',
                    marginLeft: 'auto',
                    flexShrink: 0,
                  }}
                >
                  {formatDurationCompact(topUserApp.seconds)}
                </span>
              </div>
            ) : (
              <span style={{ fontSize: 16, fontWeight: 700, color: 'var(--mi-text-muted)' }}>
                暂无
              </span>
            )}
          </MetricTile>
        </div>
      </MiuixCard>

      {/* 4. 每日时长（今日 / 7天 / 14天）+ 联动的 24 小时分布 */}
      <MiuixCard padding={16}>
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 10,
          }}
        >
          <div>
            <div style={{ fontSize: 15, fontWeight: 720 }}>每日时长</div>
            <div style={{ fontSize: 11.8, color: 'var(--mi-text-muted)' }}>
              日均 {formatDurationCompact(avgSec)}
            </div>
          </div>

          <div style={{ display: 'flex', gap: 6 }}>
            <FilterChipPill
              text="今日"
              selected={rangeTab === 0 && focusedBarDate === null}
              onClick={() => {
                setRangeTab(0)
                setFocusedBarDate(null)
              }}
            />
            <FilterChipPill
              text="7天"
              selected={rangeTab === 1 && focusedBarDate === null}
              onClick={() => {
                setRangeTab(1)
                setFocusedBarDate(null)
              }}
            />
            <FilterChipPill
              text="14天"
              selected={rangeTab === 2 && focusedBarDate === null}
              onClick={() => {
                setRangeTab(2)
                setFocusedBarDate(null)
              }}
            />
          </div>
        </div>

        <div
          style={{
            marginTop: 10,
            marginBottom: 12,
            padding: '8.5px 12px',
            borderRadius: 10,
            background: 'var(--mi-secondary)',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 10,
          }}
        >
          {focusedSnap ? (
            <>
              <span style={{ fontSize: 13.2, fontWeight: 660 }}>
                {focusedSnap.date} · {formatDuration(focusedSec)}
              </span>
              <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
                <span style={{ fontSize: 12, color: 'var(--mi-text-muted)' }}>
                  游戏 {formatDurationCompact(focusedSnap.game_seconds)} · 启动 {focusedSnap.total_launches} 次
                </span>
                {rangeTab !== 0 && focusedBarDate !== null ? (
                  <span
                    onClick={() => setFocusedBarDate(null)}
                    style={{
                      fontSize: 12,
                      fontWeight: 680,
                      color: 'var(--mi-primary)',
                      cursor: 'pointer',
                    }}
                  >
                    看汇总
                  </span>
                ) : null}
              </div>
            </>
          ) : (
            <>
              <span style={{ fontSize: 13.2, fontWeight: 660 }}>
                {linkedScope.titlePrefix}累计 · {formatDuration(sumSec)}
              </span>
              <span style={{ fontSize: 12, color: 'var(--mi-text-muted)' }}>
                共启动 {sumLaunches} 次
              </span>
            </>
          )}
        </div>

        <DailyBarsChart
          dates={dates}
          valuesSec={values}
          selectedIndex={selectedBarIndex}
          onSelectIndex={(idx) => {
            const clicked = dates[idx]
            if (!clicked) return
            setFocusedBarDate((prev) =>
              prev === clicked && rangeTab !== 0 ? null : clicked,
            )
          }}
        />

        <HorizontalDivider margin="14px 0 12px" />

        <div style={{ fontSize: 13, fontWeight: 660, color: 'var(--mi-text-sec)', marginBottom: 8 }}>
          {linkedScope.titlePrefix} · 24 小时分布
        </div>
        <HourlyDistributionChart hourlySeconds={linkedScope.hourlySeconds} />
      </MiuixCard>

      {/* 5. 随所选天数实时联动的分类统计 */}
      <MiuixCard padding={16}>
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            marginBottom: 12,
          }}
        >
          <span style={{ fontSize: 15, fontWeight: 720 }}>
            {linkedScope.titlePrefix} · 分类统计
          </span>
          <FilterChipPill
            text={showSystemInOverview ? '含系统应用' : '不含系统'}
            selected={showSystemInOverview}
            onClick={() => onToggleShowSystem(!showSystemInOverview)}
          />
        </div>

        {linkedScope.categories.length === 0 ? (
          <div style={{ fontSize: 13, color: 'var(--mi-text-muted)', padding: '8px 0' }}>
            所选时段暂无分类使用记录
          </div>
        ) : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 11 }}>
            {(() => {
              const sumCatSec = Math.max(
                1,
                linkedScope.categories.reduce((acc, c) => acc + c.seconds, 0),
              )
              return linkedScope.categories.map((cat) => {
                const pct = Math.max(1, Math.min(100, Math.round((cat.seconds * 100) / sumCatSec)))
                const widthPct = Math.max(3, Math.min(100, (cat.seconds * 100) / sumCatSec))
                return (
                  <div
                    key={cat.category_id}
                    onClick={() => onJumpToStatsCategory(cat.category_id)}
                    style={{
                      display: 'flex',
                      flexDirection: 'column',
                      gap: 6,
                      padding: '3px 4px',
                      borderRadius: 8,
                      cursor: 'pointer',
                    }}
                    title="点击跳转到该分类统计明细"
                  >
                    <div
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'space-between',
                      }}
                    >
                      <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                        <span
                          style={{
                            width: 9,
                            height: 9,
                            borderRadius: '50%',
                            background: cat.color_hex || '#3482FF',
                          }}
                        />
                        <span style={{ fontSize: 13.5, fontWeight: 560 }}>{cat.category_name}</span>
                        <span style={{ fontSize: 11.5, color: 'var(--mi-text-muted)' }}>
                          {cat.app_count}款
                        </span>
                      </div>
                      <span
                        style={{
                          fontSize: 12.6,
                          fontWeight: 660,
                          color: 'var(--mi-text-sec)',
                          fontVariantNumeric: 'tabular-nums',
                        }}
                      >
                        {formatDurationCompact(cat.seconds)} · {pct}%
                      </span>
                    </div>

                    <div
                      style={{
                        height: 6,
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
                          background: cat.color_hex || '#3482FF',
                          transition: 'width 0.22s ease',
                        }}
                      />
                    </div>
                  </div>
                )
              })
            })()}
          </div>
        )}
      </MiuixCard>
    </div>
  )
}
