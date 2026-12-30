import React from 'react'
import {
  App as api,
  CatalogAppItem,
  CategoryDef,
  Config,
  DesktopThemeConfig,
  LiveStatus,
  registerFileDrop,
  UsageBundleView,
  windowCloseToTray,
  windowIsMaximized,
  windowMinimize,
  WindowResizeEdge,
  windowSetAlwaysOnTop,
  windowStartResize,
  windowSyncNativeTheme,
  windowToggleMaximize,
} from './api'
import { Icons } from './components/Icons'
import { MiuixToastHost, ToastItem } from './components/MiuixKit'
import AppsSelectionPage from './pages/Apps'
import GamesMonitorPage from './pages/Games'
import OverviewPage from './pages/Overview'
import SettingsPage, {
  CustomCategoryEditorDialog,
  SettingsSubRoute,
} from './pages/Settings'
import StatsPage from './pages/Stats'
import { computeThemeCssVars, DEFAULT_THEME_CONFIG } from './theme'
import { fmtHMS } from './util'

const RESIZE_EDGES: { cls: string; edge: WindowResizeEdge }[] = [
  { cls: 'n', edge: 'n-resize' },
  { cls: 's', edge: 's-resize' },
  { cls: 'w', edge: 'w-resize' },
  { cls: 'e', edge: 'e-resize' },
  { cls: 'nw', edge: 'nw-resize' },
  { cls: 'ne', edge: 'ne-resize' },
  { cls: 'sw', edge: 'sw-resize' },
  { cls: 'se', edge: 'se-resize' },
]

export type PageKey = 'overview' | 'stats' | 'apps' | 'games' | 'settings'

export default function App() {
  const [page, setPage] = React.useState<PageKey>('overview')
  const [settingsSubRoute, setSettingsSubRoute] = React.useState<SettingsSubRoute>('main')
  const [config, setConfig] = React.useState<Config | null>(null)
  const [themeConfig, setThemeConfig] = React.useState<DesktopThemeConfig>(DEFAULT_THEME_CONFIG)
  const [live, setLive] = React.useState<LiveStatus | null>(null)
  const [bundle, setBundle] = React.useState<UsageBundleView | null>(null)
  const [catalogApps, setCatalogApps] = React.useState<CatalogAppItem[]>([])
  const [loadingCatalog, setLoadingCatalog] = React.useState(false)
  const [syncing, setSyncing] = React.useState(false)
  const [externalStatsCatJump, setExternalStatsCatJump] = React.useState<string | null>(null)

  // 全局拖放文件或游戏文件夹自动跳转到「游戏监控」并弹出智能解析窗
  const [dragOver, setDragOver] = React.useState(false)
  const [pendingDropPath, setPendingDropPath] = React.useState<string | null>(null)

  // 全局自定义分类新建/编辑弹窗
  const [catEditorOpen, setCatEditorOpen] = React.useState(false)
  const [editingCategory, setEditingCategory] = React.useState<CategoryDef | null>(null)

  // 系统深浅色监听
  const [systemDark, setSystemDark] = React.useState(
    () => window.matchMedia?.('(prefers-color-scheme: dark)').matches ?? false,
  )
  React.useEffect(() => {
    const mq = window.matchMedia('(prefers-color-scheme: dark)')
    const onChange = (e: MediaQueryListEvent) => setSystemDark(e.matches)
    mq.addEventListener('change', onChange)
    return () => mq.removeEventListener('change', onChange)
  }, [])

  const effectiveDark =
    themeConfig.theme_mode === 'dark'
      ? true
      : themeConfig.theme_mode === 'light'
        ? false
        : systemDark

  // Toast 通知队列
  const [toasts, setToasts] = React.useState<ToastItem[]>([])
  const toastSeq = React.useRef(1)
  const notify = React.useCallback(
    (title: string, body = '', intent: 'success' | 'error' | 'info' = 'info') => {
      const id = toastSeq.current++
      setToasts((prev) => [...prev.slice(-3), { id, title, body, intent }])
      window.setTimeout(
        () => setToasts((prev) => prev.filter((t) => t.id !== id)),
        intent === 'error' ? 6000 : 3000,
      )
    },
    [],
  )

  const reloadConfig = React.useCallback(async () => {
    try {
      const c = await api.getConfig()
      setConfig(c)
      if (c.theme) {
        setThemeConfig({ ...DEFAULT_THEME_CONFIG, ...c.theme })
      }
    } catch (e: any) {
      notify('加载配置失败', String(e?.message ?? e), 'error')
    }
  }, [notify])

  const reloadBundle = React.useCallback(async () => {
    try {
      const b = await api.getUsageBundle(30)
      setBundle(b)
    } catch {
      /* ignore */
    }
  }, [])

  const reloadCatalog = React.useCallback(async (force = false) => {
    setLoadingCatalog(true)
    try {
      const items = await api.scanCatalogApps(force)
      setCatalogApps(items || [])
    } catch {
      /* ignore */
    } finally {
      setLoadingCatalog(false)
    }
  }, [])

  const refreshAll = React.useCallback(async () => {
    await Promise.all([reloadConfig(), reloadBundle(), reloadCatalog(false)])
  }, [reloadConfig, reloadBundle, reloadCatalog])

  // 初始加载：配置 + 30天统计快照 + 后台静默预扫描全机软件库
  React.useEffect(() => {
    void reloadConfig()
    void reloadBundle()
    const t = window.setTimeout(() => void reloadCatalog(false), 120)
    return () => window.clearTimeout(t)
  }, [reloadConfig, reloadBundle, reloadCatalog])

  // 可见态每秒轮询实时状态，每 15 秒静默刷新统计快照；最小化/隐藏托盘时自动休眠轮询（0 WebView IPC 开销），唤醒立即刷新
  React.useEffect(() => {
    let alive = true
    let ticks = 0
    const tick = async (forceBundle = false) => {
      if (document.hidden) return
      try {
        const s = await api.getStatus()
        if (alive) setLive(s)
      } catch {
        /* ignore */
      }
      ticks++
      if ((forceBundle || ticks % 15 === 0) && alive) {
        void reloadBundle()
      }
    }
    void tick(false)
    const timer = window.setInterval(() => void tick(false), 1000)
    const onWake = () => {
      if (!document.hidden && alive) {
        void tick(true)
      }
    }
    document.addEventListener('visibilitychange', onWake)
    window.addEventListener('focus', onWake)
    return () => {
      alive = false
      window.clearInterval(timer)
      document.removeEventListener('visibilitychange', onWake)
      window.removeEventListener('focus', onWake)
    }
  }, [reloadBundle])

  // 全局 Wails 文件/文件夹拖放监听（任意页面拖入快捷方式或游戏目录均自动弹出添加确认）
  React.useEffect(() => {
    const off = registerFileDrop((paths) => {
      const p = (paths || []).map((x) => (x ?? '').trim()).find((x) => x.length > 0)
      if (p) {
        setDragOver(false)
        setPage('games')
        setPendingDropPath(p)
      }
    })

    // 轮询兜底 Go 侧暂存的拖放路径（隐藏到托盘时跳过）
    const poll = window.setInterval(async () => {
      if (document.hidden) return
      try {
        const p = await api.takeDropPath()
        if (p && p.trim()) {
          setDragOver(false)
          setPage('games')
          setPendingDropPath(p.trim())
        }
      } catch {
        /* ignore */
      }
    }, 1500)

    const onDragOver = (e: DragEvent) => {
      if (!e.dataTransfer?.types?.includes('Files')) return
      e.preventDefault()
      e.dataTransfer.dropEffect = 'copy'
      setDragOver(true)
    }
    const onDragLeave = (e: DragEvent) => {
      if (e.relatedTarget === null) setDragOver(false)
    }
    const onDrop = (e: DragEvent) => {
      if (e.dataTransfer?.types?.includes('Files')) e.preventDefault()
      setDragOver(false)
    }

    window.addEventListener('dragover', onDragOver, true)
    window.addEventListener('dragleave', onDragLeave, true)
    window.addEventListener('drop', onDrop, true)

    return () => {
      off()
      window.clearInterval(poll)
      window.removeEventListener('dragover', onDragOver, true)
      window.removeEventListener('dragleave', onDragLeave, true)
      window.removeEventListener('drop', onDrop, true)
    }
  }, [])

  // ==================== 主题与 <1ms 乐观规则修改动作 ====================

  const handleUpdateTheme = React.useCallback((patch: Partial<DesktopThemeConfig>) => {
    setThemeConfig((prev) => {
      const next = { ...prev, ...patch }
      void api.saveThemeConfig(next).catch(() => {})
      return next
    })
  }, [])

  const handleSyncTodayNow = React.useCallback(async () => {
    setSyncing(true)
    try {
      const res = await api.syncDailyUsageNow('')
      await reloadBundle()
      notify(res.ok ? '同步成功' : '同步未完成', res.message, res.ok ? 'success' : 'error')
    } catch (e: any) {
      notify('同步异常', String(e?.message ?? e), 'error')
    } finally {
      setSyncing(false)
    }
  }, [reloadBundle, notify])

  const handleSyncRecent7Days = React.useCallback(async () => {
    setSyncing(true)
    try {
      const res = await api.syncRecentDaysUsage(7)
      await reloadBundle()
      notify(res.ok ? '历史补传完成' : '补传未完成', res.message, res.ok ? 'success' : 'error')
    } catch (e: any) {
      notify('补传失败', String(e?.message ?? e), 'error')
    } finally {
      setSyncing(false)
    }
  }, [reloadBundle, notify])

  // <1ms 乐观更新单个程序上传开关（列表顺序保持不变，绝不卡顿跳行）
  const handleChangeAppUpload = React.useCallback(
    async (appId: string, allow: boolean) => {
      const low = appId.toLowerCase()
      setCatalogApps((prev) =>
        prev.map((a) => (a.id.toLowerCase() === low ? { ...a, allow_upload: allow } : a)),
      )
      setBundle((prev) => {
        if (!prev) return prev
        const patchSnap = (s: typeof prev.today) => ({
          ...s,
          apps: s.apps.map((a) =>
            a.id.toLowerCase() === low ? { ...a, allow_upload: allow } : a,
          ),
        })
        return {
          ...prev,
          today: patchSnap(prev.today),
          recent_days: prev.recent_days.map(patchSnap),
        }
      })
      try {
        await api.setAppUploadAllowed(appId, allow)
        void reloadConfig()
        void reloadBundle()
      } catch (e: any) {
        notify('修改上传开关失败', String(e?.message ?? e), 'error')
        void reloadCatalog(false)
      }
    },
    [reloadConfig, reloadBundle, reloadCatalog, notify],
  )

  const handleBatchSetUpload = React.useCallback(
    async (items: CatalogAppItem[], allow: boolean) => {
      if (items.length === 0) return
      const idSet = new Set(items.map((i) => i.id.toLowerCase()))
      setCatalogApps((prev) =>
        prev.map((a) => (idSet.has(a.id.toLowerCase()) ? { ...a, allow_upload: allow } : a)),
      )
      try {
        await api.batchSetAppUpload(
          items.map((i) => i.id),
          allow,
        )
        await Promise.all([reloadConfig(), reloadBundle()])
        notify(
          allow ? '已批量开启上传' : '已批量关闭上传',
          `已更新 ${items.length} 款软件的上传状态`,
          'success',
        )
      } catch (e: any) {
        notify('批量更新失败', String(e?.message ?? e), 'error')
        void reloadCatalog(false)
      }
    },
    [reloadConfig, reloadBundle, reloadCatalog, notify],
  )

  const handleChangeUploadMode = React.useCallback(
    async (mode: 'blacklist' | 'whitelist') => {
      try {
        await api.setUploadMode(mode)
        await Promise.all([reloadConfig(), reloadBundle(), reloadCatalog(false)])
        notify(
          '已切换默认上传策略',
          mode === 'whitelist' ? '严格白名单模式（仅已开启项上传）' : '默认上传模式',
          'info',
        )
      } catch (e: any) {
        notify('切换策略失败', String(e?.message ?? e), 'error')
      }
    },
    [reloadConfig, reloadBundle, reloadCatalog, notify],
  )

  // <1ms 乐观修改单个程序分类
  const handleChangeAppCategory = React.useCallback(
    async (appId: string, categoryIdOrEmpty: string) => {
      const low = appId.toLowerCase()
      const cats = bundle?.categories || []
      setCatalogApps((prev) =>
        prev.map((a) => {
          if (a.id.toLowerCase() !== low) return a
          const targetId = categoryIdOrEmpty || a.auto_category_id
          const def = cats.find((c) => c.id === targetId)
          if (!def) return a
          return {
            ...a,
            manual_category: Boolean(categoryIdOrEmpty),
            category_id: def.id,
            category_name: def.name,
            category_color_hex: def.color_hex,
          }
        }),
      )
      try {
        await api.setAppCategory(appId, categoryIdOrEmpty)
        await Promise.all([reloadBundle(), reloadCatalog(false)])
      } catch (e: any) {
        notify('修改分类失败', String(e?.message ?? e), 'error')
      }
    },
    [bundle?.categories, reloadBundle, reloadCatalog, notify],
  )

  const handleResetManualCategories = React.useCallback(async () => {
    try {
      await api.resetManualCategories()
      await Promise.all([reloadBundle(), reloadCatalog(false)])
      notify('已重置手动分类', '所有软件已恢复自动归类', 'info')
    } catch (e: any) {
      notify('重置失败', String(e?.message ?? e), 'error')
    }
  }, [reloadBundle, reloadCatalog, notify])

  const handleChangeAppAlias = React.useCallback(
    async (appId: string, alias: string) => {
      const low = appId.toLowerCase()
      setCatalogApps((prev) =>
        prev.map((a) =>
          a.id.toLowerCase() === low ? { ...a, name: alias || a.raw_name } : a,
        ),
      )
      try {
        await api.setAppAlias(appId, alias)
        await Promise.all([reloadBundle(), reloadCatalog(false)])
      } catch (e: any) {
        notify('修改名称失败', String(e?.message ?? e), 'error')
      }
    },
    [reloadBundle, reloadCatalog, notify],
  )

  const handleQuickAddMonitor = React.useCallback(
    async (exePath: string, rawName: string) => {
      try {
        const g = await api.quickAddCatalogAppToMonitor(exePath, rawName)
        await Promise.all([reloadConfig(), reloadBundle(), reloadCatalog(false)])
        notify(
          '已加入 OLED 游戏监控库',
          `${g.blog_name || g.display}（OLED: ${g.display}，已开启目录穿透追踪）`,
          'success',
        )
      } catch (e: any) {
        notify('加入监控失败', String(e?.message ?? e), 'error')
      }
    },
    [reloadConfig, reloadBundle, reloadCatalog, notify],
  )

  const handleSaveCustomCategory = React.useCallback(
    async (cat: Partial<CategoryDef>) => {
      try {
        await api.saveCustomCategory(cat)
        await Promise.all([reloadConfig(), reloadBundle(), reloadCatalog(false)])
        notify('分类已保存', cat.name || '', 'success')
      } catch (e: any) {
        notify('保存分类失败', String(e?.message ?? e), 'error')
      }
    },
    [reloadConfig, reloadBundle, reloadCatalog, notify],
  )

  const handleDeleteCustomCategory = React.useCallback(
    async (id: string) => {
      try {
        await api.deleteCustomCategory(id)
        await Promise.all([reloadConfig(), reloadBundle(), reloadCatalog(false)])
        notify('已删除自定义分类', '', 'info')
      } catch (e: any) {
        notify('删除失败', String(e?.message ?? e), 'error')
      }
    },
    [reloadConfig, reloadBundle, reloadCatalog, notify],
  )

  const allCategories = bundle?.categories || []
  const themeVars = React.useMemo(
    () => computeThemeCssVars(themeConfig, effectiveDark),
    [themeConfig, effectiveDark],
  )

  // 原生无边框窗口状态（最大化/还原 + 窗口置顶 + 原生深浅色边框与底色同步）
  const [isMaximized, setIsMaximized] = React.useState(false)
  const [isPinned, setIsPinned] = React.useState(false)

  React.useEffect(() => {
    const bgHex = String((themeVars as Record<string, string>)['--mi-bg'] || '#F4F6FA')
    windowSyncNativeTheme(effectiveDark, bgHex)
  }, [effectiveDark, themeVars])

  React.useEffect(() => {
    let alive = true
    const syncMax = async () => {
      const m = await windowIsMaximized()
      if (alive) setIsMaximized(m)
    }
    void syncMax()
    const onResize = () => {
      void syncMax()
    }
    window.addEventListener('resize', onResize)
    return () => {
      alive = false
      window.removeEventListener('resize', onResize)
    }
  }, [])

  const handleToggleMaximize = React.useCallback(() => {
    windowToggleMaximize()
    window.setTimeout(() => {
      void windowIsMaximized().then(setIsMaximized)
    }, 60)
  }, [])

  const handleTogglePin = React.useCallback(() => {
    setIsPinned((prev) => {
      const next = !prev
      windowSetAlwaysOnTop(next)
      return next
    })
  }, [])

  const navItems: {
    key: PageKey
    label: string
    icon: React.ReactNode
    badge?: string
    liveDot?: boolean
  }[] = [
    { key: 'overview', label: '概览', icon: <Icons.Overview size={19} /> },
    { key: 'stats', label: '应用统计', icon: <Icons.Stats size={19} /> },
    {
      key: 'apps',
      label: '软件选择',
      icon: <Icons.Apps size={19} />,
      badge: catalogApps.length > 0 ? String(catalogApps.length) : undefined,
    },
    {
      key: 'games',
      label: '游戏监控',
      icon: <Icons.Gamepad size={19} />,
      liveDot: Boolean(live?.running),
      badge: !live?.running && config?.games?.length ? String(config.games.length) : undefined,
    },
    { key: 'settings', label: '设置', icon: <Icons.Settings size={19} /> },
  ]

  const isBottomDock = themeConfig.nav_style === 'liquid_bottom'
  const isCompactRail = themeConfig.nav_style === 'compact_rail'

  const navigate = (target: PageKey) => {
    setPage(target)
    if (target === 'settings') setSettingsSubRoute('main')
  }

  return (
    <div
      className="mi-window-frame"
      data-drop-active="true"
      style={themeVars}
    >
      {/* 非最大化状态下的 8 向无边框边缘缩放热区（完美适配高分屏 DPI 与自定义页面缩放） */}
      {!isMaximized
        ? RESIZE_EDGES.map(({ cls, edge }) => (
            <div
              key={cls}
              className={`mi-resize-edge ${cls}`}
              onMouseDown={(e) => {
                if (e.button !== 0) return
                e.preventDefault()
                e.stopPropagation()
                windowStartResize(edge)
              }}
            />
          ))
        : null}

      {/* 柔和氛围渐变底色（直通内置标题栏） */}
      {themeConfig.monet_enabled && !themeConfig.pure_black_dark ? (
        <>
          <div
            className="mi-ambient-orb"
            style={{
              width: 360,
              height: 360,
              top: -120,
              right: -70,
              background: 'var(--mi-primary)',
            }}
          />
          <div
            className="mi-ambient-orb"
            style={{
              width: 280,
              height: 280,
              bottom: -90,
              left: 40,
              background: 'var(--mi-primary)',
              opacity: 0.2,
            }}
          />
        </>
      ) : null}

      {/* 软件内置一体化标题栏（跟随深浅色 / 莫奈取色 / 纯黑 AMOLED 主题） */}
      <header
        className="mi-titlebar"
        onDoubleClick={handleToggleMaximize}
      >
        <div className="mi-titlebar-left">
          <img src="/icon.png" alt="GameTime" className="mi-titlebar-logo" />
          <span className="mi-titlebar-title">GameTime</span>
          <span className="mi-titlebar-sep">·</span>
          <span className="mi-titlebar-sub">桌面使用与小屏同步</span>

          {live?.running ? (
            <button
              type="button"
              className="mi-titlebar-pill live"
              title="点击查看游戏监控详情"
              onDoubleClick={(e) => e.stopPropagation()}
              onClick={() => navigate('games')}
            >
              <span className="mi-titlebar-pill-dot" />
              <span>
                {live.blog_name || live.name} · {fmtHMS(live.up)}
              </span>
            </button>
          ) : config?.daily_upload_enabled && config?.telemetry_device_id ? (
            <button
              type="button"
              className="mi-titlebar-pill"
              title="后台加密同步已就绪，点击查看概览"
              onDoubleClick={(e) => e.stopPropagation()}
              onClick={() => navigate('overview')}
            >
              <span
                className="mi-titlebar-pill-dot"
                style={{ color: 'var(--mi-primary)' }}
              />
              <span>已连接博客</span>
            </button>
          ) : null}
        </div>

        <div
          className="mi-titlebar-right"
          onDoubleClick={(e) => e.stopPropagation()}
        >
          <button
            type="button"
            className={`mi-titlebar-tool ${isPinned ? 'active' : ''}`}
            title={isPinned ? '取消窗口置顶' : '窗口置顶'}
            onClick={handleTogglePin}
          >
            <Icons.Pin size={14} />
          </button>

          <button
            type="button"
            className="mi-titlebar-tool"
            title={effectiveDark ? '切换为浅色模式' : '切换为深色模式'}
            onClick={() =>
              handleUpdateTheme({ theme_mode: effectiveDark ? 'light' : 'dark' })
            }
          >
            {effectiveDark ? <Icons.Sun size={15} /> : <Icons.Moon size={15} />}
          </button>

          <div className="mi-win-controls">
            <button
              type="button"
              className="mi-win-btn"
              title="最小化"
              onClick={windowMinimize}
            >
              <Icons.WindowMinimize size={11} />
            </button>

            <button
              type="button"
              className="mi-win-btn"
              title={isMaximized ? '向下还原' : '最大化'}
              onClick={handleToggleMaximize}
            >
              {isMaximized ? (
                <Icons.WindowRestore size={11} />
              ) : (
                <Icons.WindowMaximize size={11} />
              )}
            </button>

            <button
              type="button"
              className="mi-win-btn close"
              title="最小化到系统托盘"
              onClick={windowCloseToTray}
            >
              <Icons.WindowClose size={11} />
            </button>
          </div>
        </div>
      </header>

      {/* 主体内容区（支持 85%~115% 页面缩放，不影响外框与内置标题栏贴边对齐） */}
      <div className="mi-body-stage">
        <div
          className="mi-shell"
          style={{
            zoom: themeConfig.page_scale || 1,
          }}
        >
          {/* 左侧五栏独立毛玻璃导航（当未选用悬浮底栏模式时渲染） */}
          {!isBottomDock ? (
            <aside className={`mi-rail ${isCompactRail ? 'compact' : ''}`}>
              <nav className="mi-nav-list">
                {navItems.map((it) => {
                  const active = page === it.key
                  return (
                    <button
                      key={it.key}
                      type="button"
                      className={`mi-nav-item ${active ? 'active' : ''}`}
                      onClick={() => navigate(it.key)}
                    >
                      {it.icon}
                      <span>{it.label}</span>
                      {!isCompactRail && it.liveDot ? (
                        <span className="mi-nav-dot-live" title="正在运行监控游戏" />
                      ) : !isCompactRail && it.badge ? (
                        <span className="mi-nav-badge">{it.badge}</span>
                      ) : null}
                    </button>
                  )
                })}
              </nav>

              <div className="mi-rail-footer">
                <span
                  style={{
                    fontSize: 11.2,
                    color: 'var(--mi-text-muted)',
                    fontVariantNumeric: 'tabular-nums',
                  }}
                >
                  {live?.version ? (isCompactRail ? `v${live.version}` : `GameTime v${live.version}`) : ''}
                </span>
              </div>
            </aside>
          ) : null}

          {/* 右侧主页面视图 */}
          <main className="mi-main">
            <div className={`mi-scroll ${isBottomDock ? 'with-bottom-dock' : ''}`}>
              {page === 'overview' ? (
                <OverviewPage
                  live={live}
                  config={config}
                  bundle={bundle}
                  syncing={syncing}
                  showSystemInOverview={Boolean(themeConfig.show_system_overview)}
                  onToggleShowSystem={(next) =>
                    handleUpdateTheme({ show_system_overview: next })
                  }
                  onRefresh={refreshAll}
                  onSyncNow={handleSyncTodayNow}
                  onJumpToPage={navigate}
                  onJumpToStatsCategory={(catId) => {
                    setExternalStatsCatJump(catId)
                    setPage('stats')
                  }}
                />
              ) : null}

              {page === 'stats' ? (
                <StatsPage
                  bundle={bundle}
                  live={live}
                  externalCategoryJump={externalStatsCatJump}
                  onConsumeExternalCategoryJump={() => setExternalStatsCatJump(null)}
                  onRefresh={reloadBundle}
                  onChangeAppCategory={handleChangeAppCategory}
                  onChangeAppUpload={handleChangeAppUpload}
                  onChangeAppAlias={handleChangeAppAlias}
                  onQuickAddMonitor={handleQuickAddMonitor}
                  notify={notify}
                />
              ) : null}

              {page === 'apps' ? (
                <AppsSelectionPage
                  loading={loadingCatalog}
                  catalogApps={catalogApps}
                  allCategories={allCategories}
                  uploadMode={config?.upload_mode || 'blacklist'}
                  onRescan={() => void reloadCatalog(true)}
                  onChangeUploadMode={handleChangeUploadMode}
                  onChangeAppCategory={handleChangeAppCategory}
                  onChangeAppUpload={handleChangeAppUpload}
                  onBatchSetUpload={handleBatchSetUpload}
                  onResetManualCategories={handleResetManualCategories}
                  onChangeAppAlias={handleChangeAppAlias}
                  onOpenNewCustomCategory={() => {
                    setEditingCategory(null)
                    setCatEditorOpen(true)
                  }}
                  onQuickAddMonitor={handleQuickAddMonitor}
                />
              ) : null}

              {page === 'games' ? (
                <GamesMonitorPage
                  config={config}
                  live={live}
                  pendingDropPath={pendingDropPath}
                  onConsumeDropPath={() => setPendingDropPath(null)}
                  onChanged={refreshAll}
                  notify={notify}
                />
              ) : null}

              {page === 'settings' ? (
                <SettingsPage
                  config={config}
                  themeConfig={themeConfig}
                  effectiveDark={effectiveDark}
                  allCategories={allCategories}
                  installedCatalogCount={catalogApps.length}
                  syncing={syncing}
                  subRoute={settingsSubRoute}
                  onChangeSubRoute={setSettingsSubRoute}
                  onUpdateTheme={handleUpdateTheme}
                  onChanged={refreshAll}
                  onChangeUploadMode={handleChangeUploadMode}
                  onSyncTodayNow={handleSyncTodayNow}
                  onSyncRecent7Days={handleSyncRecent7Days}
                  onOpenCategoryEditor={(cat) => {
                    setEditingCategory(cat)
                    setCatEditorOpen(true)
                  }}
                  onJumpToApps={() => setPage('apps')}
                  notify={notify}
                />
              ) : null}
            </div>
          </main>

          {/* 手机端同款悬浮毛玻璃胶囊底栏（在主题设置中切换为「悬浮液态胶囊底栏」时启用） */}
          {isBottomDock ? (
            <div className="mi-floating-dock-wrap">
              <div className="mi-floating-dock">
                {navItems.map((it) => (
                  <button
                    key={it.key}
                    type="button"
                    className={`mi-dock-btn ${page === it.key ? 'active' : ''}`}
                    onClick={() => navigate(it.key)}
                  >
                    {it.icon}
                    <span>{it.label}</span>
                  </button>
                ))}
              </div>
            </div>
          ) : null}
        </div>
      </div>

      {/* 全局自定义分类新建/编辑弹窗 */}
      <CustomCategoryEditorDialog
        open={catEditorOpen}
        editing={editingCategory}
        onSave={handleSaveCustomCategory}
        onDelete={handleDeleteCustomCategory}
        onClose={() => setCatEditorOpen(false)}
      />

      {/* 全局拖放文件/游戏目录视觉引导层 */}
      {dragOver ? (
        <div className="mi-global-drop-overlay">
          <Icons.Gamepad size={42} color="var(--mi-primary)" />
          <div style={{ fontSize: 17, fontWeight: 740 }}>
            松开即可添加到 OLED 游戏监控库
          </div>
          <div style={{ fontSize: 13, color: 'var(--mi-text-sec)' }}>
            支持 .exe、桌面快捷方式 (.lnk / .url) 或整个游戏文件夹（自动识别启动器并定位真实游戏本体）
          </div>
        </div>
      ) : null}

      <MiuixToastHost toasts={toasts} />
    </div>
  )
}
