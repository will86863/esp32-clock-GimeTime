export type Game = {
  id: string
  exe: string
  alt_exes?: string[]
  watch_dir?: string
  process: string
  display: string
  blog_name?: string
  appid: string
  source: string
  sync_blog?: boolean
  icon?: string
}

export type CategoryDef = {
  id: string
  name: string
  color_hex: string
  default_upload: boolean
  keywords?: string
  builtin: boolean
}

export type DesktopThemeConfig = {
  theme_mode: 'system' | 'light' | 'dark' | string
  monet_enabled: boolean
  key_color: string
  pure_black_dark: boolean
  enable_blur: boolean
  page_scale: number
  nav_style: 'glass_rail' | 'liquid_bottom' | 'compact_rail' | string
  show_system_overview: boolean
}

export type Config = {
  esp32_ip: string
  esp32_port: number
  interval_sec: number
  autostart: boolean
  start_hidden: boolean
  games: Game[]
  auto_add_steam: boolean
  blog_sync_enabled: boolean
  blog_url: string
  blog_token: string
  blog_interval_sec: number
  sync_music: boolean
  ignore_browser_music: boolean
  sync_video: boolean
  video_only_known_sites: boolean
  hide_video_title_on_blog: boolean
  daily_usage_enabled: boolean
  daily_upload_enabled: boolean
  telemetry_device_id: string
  telemetry_secret: string
  idle_timeout_sec: number
  upload_mode: 'blacklist' | 'whitelist' | string
  blocked_apps: string[]
  allowed_apps: string[]
  app_aliases: Record<string, string>
  app_categories?: Record<string, string>
  custom_categories?: CategoryDef[]
  theme: DesktopThemeConfig
}

export type LiveStatus = {
  running: boolean
  name: string
  blog_name: string
  game_icon: string
  up: number
  today: number
  esp32ok: boolean
  esp32err: string
  target: string
  lastsent: number
  exename: string
  version: string
  autostart: boolean
  startedat: number
  blog_enabled: boolean
  blog_ok: boolean
  blog_err: string
  blog_last_sent: number
  now_playing_title: string
  now_playing_artist: string
  now_playing_app: string
  now_watching_title: string
  now_watching_artist: string
  now_watching_site: string
  now_watching_app: string
  now_watching_source: string
  now_watching_progress: number
  extension_connected: boolean
  daily_screen_seconds: number
  daily_media_seconds: number
}

export type BlogTestResult = {
  ok: boolean
  message: string
  latency_ms: number
}

export type ExeCandidate = {
  path: string
  name: string
  size: number
  sizetext: string
  icon: string
  preferred: boolean
  reason: string
}

export type SteamGame = {
  appid: string
  name: string
  installdir: string
  libpath: string
  fullpath: string
  installed: boolean
}

export type ResolveResult = {
  kind: string
  input: string
  exe: string
  alt_exes?: string[]
  watch_dir?: string
  steam: SteamGame | null
  candidates: ExeCandidate[] | null
  suggested: string
  blog_name?: string
  message: string
  error: string
}

export type DiscoveredApp = {
  exe: string
  process: string
  title: string
  suggested_display: string
  appid?: string
  source: 'running' | 'steam' | 'installed' | string
  icon: string
  already_added: boolean
  running: boolean
}

export type CatalogAppItem = {
  id: string
  name: string
  raw_name: string
  process: string
  exe: string
  source: 'steam' | 'installed' | 'running' | 'history' | 'media' | string
  appid?: string
  icon: string
  is_media: boolean
  auto_category_id: string
  category_id: string
  category_name: string
  category_color_hex: string
  manual_category: boolean
  allow_upload: boolean
  default_excluded: boolean
  monitored: boolean
  monitor_id?: string
  oled_display?: string
  running: boolean
  today_seconds: number
  recent_14d_seconds: number
}

export type RichVideoItem = {
  title: string
  artist?: string
  site?: string
  seconds: number
  last_watched_at?: number
}

export type RichAppUsageItem = {
  id: string
  name: string
  raw_name: string
  process: string
  exe?: string
  icon: string
  is_media: boolean
  auto_category_id: string
  category_id: string
  category_name: string
  category_color_hex: string
  manual_category: boolean
  allow_upload: boolean
  default_excluded: boolean
  monitored: boolean
  monitor_id?: string
  oled_display?: string
  seconds: number
  launches: number
  last_used_at: number
  hourly_seconds: number[]
  videos?: RichVideoItem[]
}

export type CategoryStatItem = {
  category_id: string
  category_name: string
  color_hex: string
  seconds: number
  app_count: number
}

export type DaySnapshotView = {
  date: string
  total_all_seconds: number
  total_user_seconds: number
  total_allowed_seconds: number
  game_seconds: number
  media_seconds: number
  total_launches: number
  hourly_seconds: number[]
  categories: CategoryStatItem[]
  apps: RichAppUsageItem[]
}

export type GameSessionView = {
  game_id: string
  process: string
  display: string
  blog_name?: string
  exe?: string
  start: number
  end: number
  dur: number
  day: string
}

export type UsageBundleView = {
  today: DaySnapshotView
  recent_days: DaySnapshotView[]
  app_icons?: Record<string, string>
  recorded_dates: string[]
  categories: CategoryDef[]
  recent_sessions: GameSessionView[]
  upload_mode: string
  daily_usage_enabled: boolean
  daily_upload_enabled: boolean
  telemetry_paired: boolean
  telemetry_device_id: string
  blog_url: string
  last_upload_at: number
  last_upload_ok: boolean
  last_upload_msg: string
}

export type TelemetrySyncResult = {
  ok: boolean
  message: string
  saved_apps: number
  latency_ms: number
}

type AppAPI = {
  GetConfig(): Promise<Config>
  SaveConfig(cfg: Config): Promise<Config>
  SaveThemeConfig(theme: DesktopThemeConfig): Promise<DesktopThemeConfig>
  GetStatus(): Promise<LiveStatus>
  PickFile(): Promise<ResolveResult>
  PickGameFolder(): Promise<ResolveResult>
  ResolvePath(path: string): Promise<ResolveResult>
  TakeDropPath(): Promise<string>
  NotifyDropReady(): Promise<void>
  DropReady(): Promise<boolean>
  ListCandidates(appid: string): Promise<ExeCandidate[] | null>
  ScanFolderCandidates(dir: string): Promise<ExeCandidate[] | null>
  DiscoverApps(kind: string): Promise<DiscoveredApp[]>
  ScanCatalogApps(forceRefresh: boolean): Promise<CatalogAppItem[]>
  AddGame(g: Partial<Game>): Promise<Game>
  QuickAddCatalogAppToMonitor(exePath: string, rawName: string): Promise<Game>
  BatchAddGames(items: Partial<Game>[]): Promise<number>
  UpdateGame(g: Game): Promise<Game>
  ToggleGameBlogSync(id: string, allow: boolean): Promise<void>
  SetAutoAddSteam(on: boolean): Promise<number>
  DeleteGame(id: string): Promise<void>
  CheckDisplay(s: string): Promise<[string, string]>
  GetUsageBundle(days: number): Promise<UsageBundleView>
  GetDaySnapshot(date: string): Promise<DaySnapshotView>
  SetAppUploadAllowed(appID: string, allow: boolean): Promise<void>
  BatchSetAppUpload(appIDs: string[], allow: boolean): Promise<void>
  SetUploadMode(mode: string): Promise<void>
  SetAppAlias(appID: string, alias: string): Promise<void>
  SetAppCategory(appID: string, categoryID: string): Promise<void>
  ResetManualCategories(): Promise<void>
  SaveCustomCategory(cat: Partial<CategoryDef>): Promise<CategoryDef[]>
  DeleteCustomCategory(categoryID: string): Promise<CategoryDef[]>
  ExportRulesJSON(): Promise<string>
  ImportRulesJSON(rawJSON: string): Promise<void>
  ApplyTelemetryPairing(rawJSON: string): Promise<Config>
  SyncDailyUsageNow(date: string): Promise<TelemetrySyncResult>
  SyncRecentDaysUsage(days: number): Promise<TelemetrySyncResult>
  SetAutostart(on: boolean): Promise<boolean>
  AutostartState(): Promise<boolean>
  OpenDataDir(): Promise<void>
  OpenExtensionDir(): Promise<void>
  OpenGameFolder(path: string): Promise<void>
  TestBlogSync(
    rawURL: string,
    token: string,
    syncMusic: boolean,
    ignoreBrowser: boolean,
  ): Promise<BlogTestResult>
  HideWindow(): Promise<void>
  Quit(): Promise<void>
}

declare global {
  interface Window {
    go?: { main?: { App?: AppAPI } }
    WailsInvoke?: (message: string) => void
    runtime?: {
      OnFileDrop?: (
        cb: (x: number, y: number, paths: string[]) => void,
        useDropTarget?: boolean,
      ) => void
      OnFileDropOff?: () => void
      WindowHide?: () => void
      WindowMinimise?: () => void
      WindowToggleMaximise?: () => void
      WindowIsMaximised?: () => Promise<boolean>
      WindowSetAlwaysOnTop?: (b: boolean) => void
      WindowSetDarkTheme?: () => void
      WindowSetLightTheme?: () => void
      WindowSetBackgroundColour?: (r: number, g: number, b: number, a: number) => void
      Quit?: () => void
    }
  }
}

function api(): AppAPI {
  const a = window.go?.main?.App
  if (!a) {
    throw new Error('Wails 绑定未加载（请运行编译后的 GameTime.exe）')
  }
  return a
}

function hydrateUsageBundleIcons(bundle: UsageBundleView): UsageBundleView {
  const icons = bundle?.app_icons
  if (!icons) return bundle
  const hydrateSnap = (snap?: DaySnapshotView) => {
    if (!snap?.apps) return
    for (const a of snap.apps) {
      if (!a.icon) {
        const hit = icons[a.id.toLowerCase()]
        if (hit) a.icon = hit
      }
    }
  }
  hydrateSnap(bundle.today)
  if (Array.isArray(bundle.recent_days)) {
    for (const s of bundle.recent_days) hydrateSnap(s)
  }
  return bundle
}

export const App = {
  getConfig: () => api().GetConfig(),
  saveConfig: (cfg: Config) => api().SaveConfig(cfg),
  saveThemeConfig: (theme: DesktopThemeConfig) => api().SaveThemeConfig(theme),
  getStatus: () => api().GetStatus(),
  pickFile: () => api().PickFile(),
  pickGameFolder: () => api().PickGameFolder(),
  resolvePath: (p: string) => api().ResolvePath(p),
  takeDropPath: () => api().TakeDropPath(),
  notifyDropReady: () => api().NotifyDropReady(),
  dropReady: () => api().DropReady(),
  listCandidates: (appid: string) => api().ListCandidates(appid),
  scanFolderCandidates: (dir: string) => api().ScanFolderCandidates(dir),
  discoverApps: (kind: 'running' | 'steam' | 'installed') => api().DiscoverApps(kind),
  scanCatalogApps: (forceRefresh = false) => api().ScanCatalogApps(forceRefresh),
  addGame: (g: Partial<Game>) => api().AddGame(g),
  quickAddCatalogAppToMonitor: (exePath: string, rawName: string) =>
    api().QuickAddCatalogAppToMonitor(exePath, rawName),
  batchAddGames: (items: Partial<Game>[]) => api().BatchAddGames(items),
  updateGame: (g: Game) => api().UpdateGame(g),
  toggleGameBlogSync: (id: string, allow: boolean) => api().ToggleGameBlogSync(id, allow),
  setAutoAddSteam: (on: boolean) => api().SetAutoAddSteam(on),
  deleteGame: (id: string) => api().DeleteGame(id),
  checkDisplay: (s: string) => api().CheckDisplay(s),
  getUsageBundle: (days = 30) => api().GetUsageBundle(days).then(hydrateUsageBundleIcons),
  getDaySnapshot: (date: string) => api().GetDaySnapshot(date),
  setAppUploadAllowed: (appID: string, allow: boolean) => api().SetAppUploadAllowed(appID, allow),
  batchSetAppUpload: (appIDs: string[], allow: boolean) => api().BatchSetAppUpload(appIDs, allow),
  setUploadMode: (mode: 'blacklist' | 'whitelist') => api().SetUploadMode(mode),
  setAppAlias: (appID: string, alias: string) => api().SetAppAlias(appID, alias),
  setAppCategory: (appID: string, categoryID: string) => api().SetAppCategory(appID, categoryID),
  resetManualCategories: () => api().ResetManualCategories(),
  saveCustomCategory: (cat: Partial<CategoryDef>) => api().SaveCustomCategory(cat),
  deleteCustomCategory: (categoryID: string) => api().DeleteCustomCategory(categoryID),
  exportRulesJSON: () => api().ExportRulesJSON(),
  importRulesJSON: (rawJSON: string) => api().ImportRulesJSON(rawJSON),
  applyTelemetryPairing: (rawJSON: string) => api().ApplyTelemetryPairing(rawJSON),
  syncDailyUsageNow: (date = '') => api().SyncDailyUsageNow(date),
  syncRecentDaysUsage: (days = 7) => api().SyncRecentDaysUsage(days),
  setAutostart: (on: boolean) => api().SetAutostart(on),
  autostartState: () => api().AutostartState(),
  openDataDir: () => api().OpenDataDir(),
  openExtensionDir: () => api().OpenExtensionDir(),
  openGameFolder: (p: string) => api().OpenGameFolder(p),
  testBlogSync: (
    rawURL: string,
    token: string,
    syncMusic: boolean,
    ignoreBrowser: boolean,
  ) => api().TestBlogSync(rawURL, token, syncMusic, ignoreBrowser),
  hideWindow: () => api().HideWindow(),
  quit: () => api().Quit(),
}

let dropRegistered = false
let dropCallback: ((paths: string[]) => void) | null = null

export function registerFileDrop(onPaths: (paths: string[]) => void): () => void {
  const rt = window.runtime
  if (!rt?.OnFileDrop) {
    return () => {}
  }
  dropCallback = onPaths

  if (!dropRegistered) {
    dropRegistered = true
    rt.OnFileDrop((_x, _y, paths) => {
      if (paths && paths.length > 0) dropCallback?.(paths)
    }, false)

    try {
      void App.notifyDropReady()
    } catch {
      /* ignore */
    }
  }

  return () => {
    if (dropCallback === onPaths) dropCallback = null
  }
}

export type WindowResizeEdge =
  | 'n-resize'
  | 's-resize'
  | 'e-resize'
  | 'w-resize'
  | 'ne-resize'
  | 'nw-resize'
  | 'se-resize'
  | 'sw-resize'

export function windowMinimize(): void {
  window.runtime?.WindowMinimise?.()
}

export function windowToggleMaximize(): void {
  window.runtime?.WindowToggleMaximise?.()
}

export async function windowIsMaximized(): Promise<boolean> {
  try {
    if (window.runtime?.WindowIsMaximised) {
      return await window.runtime.WindowIsMaximised()
    }
  } catch {
    /* ignore */
  }
  return false
}

export function windowCloseToTray(): void {
  if (window.runtime?.WindowHide) {
    window.runtime.WindowHide()
    return
  }
  void App.hideWindow().catch(() => {})
}

export function windowSetAlwaysOnTop(pinned: boolean): void {
  window.runtime?.WindowSetAlwaysOnTop?.(pinned)
}

export function windowStartResize(edge: WindowResizeEdge): void {
  window.WailsInvoke?.(`resize:${edge}`)
}

export function windowSyncNativeTheme(isDark: boolean, bgHex: string): void {
  const rt = window.runtime
  if (!rt) return
  try {
    if (isDark) {
      rt.WindowSetDarkTheme?.()
    } else {
      rt.WindowSetLightTheme?.()
    }
    const clean = bgHex.trim().replace(/^#/, '')
    if (clean.length === 6) {
      const r = parseInt(clean.slice(0, 2), 16)
      const g = parseInt(clean.slice(2, 4), 16)
      const b = parseInt(clean.slice(4, 6), 16)
      if (!Number.isNaN(r) && !Number.isNaN(g) && !Number.isNaN(b)) {
        rt.WindowSetBackgroundColour?.(r, g, b, 255)
      }
    }
  } catch {
    /* ignore */
  }
}
