import React from 'react'
import {
  App as api,
  BlogTestResult,
  CategoryDef,
  Config,
  DesktopThemeConfig,
} from '../api'
import { Icons } from '../components/Icons'
import {
  ArrowPreference,
  GlassDialog,
  GlassDropdownPreference,
  GlassTopAppBar,
  MiuixCard,
  MiuixInput,
  SmallTitle,
  SwitchPreference,
} from '../components/MiuixKit'
import { CATEGORY_COLOR_PALETTE, KEY_COLOR_OPTIONS } from '../util'

const DEFAULT_BLOG_URL = ''
const BLOG_URL_PLACEHOLDER = 'https://blog.example.com'

export type SettingsSubRoute = 'main' | 'theme' | 'categories'

export default function SettingsPage({
  config,
  themeConfig,
  effectiveDark,
  allCategories,
  installedCatalogCount,
  syncing,
  subRoute,
  onChangeSubRoute,
  onUpdateTheme,
  onChanged,
  onChangeUploadMode,
  onSyncTodayNow,
  onSyncRecent7Days,
  onOpenCategoryEditor,
  onJumpToApps,
  notify,
}: {
  config: Config | null
  themeConfig: DesktopThemeConfig
  effectiveDark: boolean
  allCategories: CategoryDef[]
  installedCatalogCount: number
  syncing: boolean
  subRoute: SettingsSubRoute
  onChangeSubRoute: (r: SettingsSubRoute) => void
  onUpdateTheme: (patch: Partial<DesktopThemeConfig>) => void
  onChanged: () => Promise<void> | void
  onChangeUploadMode: (mode: 'blacklist' | 'whitelist') => void
  onSyncTodayNow: () => void
  onSyncRecent7Days: () => void
  onOpenCategoryEditor: (cat: CategoryDef | null) => void
  onJumpToApps: () => void
  notify: (t: string, b: string, i?: 'success' | 'error' | 'info') => void
}) {
  // 本地表单状态（带 400ms 防抖自动落盘）
  const [ip, setIp] = React.useState('192.168.5.86')
  const [port, setPort] = React.useState('5005')
  const [intervalSec, setIntervalSec] = React.useState('1')
  const [autostart, setAutostart] = React.useState(false)
  const [startHidden, setStartHidden] = React.useState(true)

  const [blogEnabled, setBlogEnabled] = React.useState(false)
  const [blogUrl, setBlogUrl] = React.useState(DEFAULT_BLOG_URL)
  const [blogToken, setBlogToken] = React.useState('')
  const [showToken, setShowToken] = React.useState(false)
  const [blogInterval, setBlogInterval] = React.useState('15')
  const [syncMusic, setSyncMusic] = React.useState(true)
  const [ignoreBrowserMusic, setIgnoreBrowserMusic] = React.useState(true)
  const [syncVideo, setSyncVideo] = React.useState(true)
  const [videoOnlyKnownSites, setVideoOnlyKnownSites] = React.useState(true)
  const [hideVideoTitle, setHideVideoTitle] = React.useState(false)

  const [dailyUsageEnabled, setDailyUsageEnabled] = React.useState(true)
  const [dailyUploadEnabled, setDailyUploadEnabled] = React.useState(false)
  const [idleTimeoutSec, setIdleTimeoutSec] = React.useState('180')

  // 配对毛玻璃弹窗
  const [showPairingDialog, setShowPairingDialog] = React.useState(false)
  const [pairJsonInput, setPairJsonInput] = React.useState('')
  const [pairDeviceId, setPairDeviceId] = React.useState('')
  const [pairSecret, setPairSecret] = React.useState('')
  const [showSecret, setShowSecret] = React.useState(false)

  const [testingBlog, setTestingBlog] = React.useState(false)
  const [blogTest, setBlogTest] = React.useState<BlogTestResult | null>(null)

  const configRef = React.useRef<Config | null>(config)
  configRef.current = config
  const dirtyRef = React.useRef(false)
  const saveTimerRef = React.useRef<number | null>(null)

  React.useEffect(() => {
    if (!config || dirtyRef.current) return
    setIp(config.esp32_ip || '192.168.5.86')
    setPort(String(config.esp32_port || 5005))
    setIntervalSec(String(config.interval_sec || 1))
    setAutostart(Boolean(config.autostart))
    setStartHidden(config.start_hidden !== false)
    setBlogEnabled(Boolean(config.blog_sync_enabled))
    setBlogUrl(config.blog_url || DEFAULT_BLOG_URL)
    setBlogToken(config.blog_token || '')
    setBlogInterval(String(config.blog_interval_sec || 15))
    setSyncMusic(config.sync_music !== false)
    setIgnoreBrowserMusic(config.ignore_browser_music !== false)
    setSyncVideo(config.sync_video !== false)
    setVideoOnlyKnownSites(config.video_only_known_sites !== false)
    setHideVideoTitle(Boolean(config.hide_video_title_on_blog))
    setDailyUsageEnabled(config.daily_usage_enabled !== false)
    setDailyUploadEnabled(Boolean(config.daily_upload_enabled))
    setIdleTimeoutSec(String(config.idle_timeout_sec || 180))
    setPairDeviceId(config.telemetry_device_id || '')
    setPairSecret(config.telemetry_secret || '')
  }, [config])

  React.useEffect(() => {
    api
      .autostartState()
      .then((v) => {
        if (!dirtyRef.current) setAutostart(v)
      })
      .catch(() => {})
  }, [])

  const persistPatch = React.useCallback(
    async (patch: Partial<Config>) => {
      const base = configRef.current
      if (!base) return
      if (saveTimerRef.current !== null) {
        window.clearTimeout(saveTimerRef.current)
        saveTimerRef.current = null
      }
      try {
        const next: Config = {
          ...base,
          esp32_ip: ip.trim() || '192.168.5.86',
          esp32_port: parseInt(port, 10) || 5005,
          interval_sec: Math.max(1, Math.min(60, parseInt(intervalSec, 10) || 1)),
          autostart,
          start_hidden: startHidden,
          blog_sync_enabled: blogEnabled,
          blog_url: blogUrl.trim() || DEFAULT_BLOG_URL,
          blog_token: blogToken.trim(),
          blog_interval_sec: Math.max(5, Math.min(60, parseInt(blogInterval, 10) || 15)),
          sync_music: syncMusic,
          ignore_browser_music: ignoreBrowserMusic,
          sync_video: syncVideo,
          video_only_known_sites: videoOnlyKnownSites,
          hide_video_title_on_blog: hideVideoTitle,
          daily_usage_enabled: dailyUsageEnabled,
          daily_upload_enabled: dailyUploadEnabled,
          idle_timeout_sec: Math.max(30, Math.min(3600, parseInt(idleTimeoutSec, 10) || 180)),
          telemetry_device_id: pairDeviceId.trim(),
          telemetry_secret: pairSecret.trim(),
          ...patch,
        }
        const saved = await api.saveConfig(next)
        configRef.current = saved
        dirtyRef.current = false
        await onChanged()
      } catch (e: any) {
        notify('保存设置失败', String(e?.message ?? e), 'error')
      }
    },
    [
      ip,
      port,
      intervalSec,
      autostart,
      startHidden,
      blogEnabled,
      blogUrl,
      blogToken,
      blogInterval,
      syncMusic,
      ignoreBrowserMusic,
      syncVideo,
      videoOnlyKnownSites,
      hideVideoTitle,
      dailyUsageEnabled,
      dailyUploadEnabled,
      idleTimeoutSec,
      pairDeviceId,
      pairSecret,
      onChanged,
      notify,
    ],
  )

  const scheduleDebouncedSave = (patch: Partial<Config>) => {
    dirtyRef.current = true
    if (saveTimerRef.current !== null) window.clearTimeout(saveTimerRef.current)
    saveTimerRef.current = window.setTimeout(() => {
      saveTimerRef.current = null
      void persistPatch(patch)
    }, 420)
  }

  // ==================== 二级子页面 1：KSU 同款主题设置 ====================
  if (subRoute === 'theme') {
    const selectedColorIdx = Math.max(
      0,
      KEY_COLOR_OPTIONS.findIndex(
        (c) => c.hex.toLowerCase() === (themeConfig.key_color || '#3482FF').toLowerCase(),
      ),
    )
    const navStyles = ['左侧毛玻璃悬浮侧栏（推荐）', '左侧紧凑图标侧栏', '悬浮液态胶囊底栏（仿手机端）']
    const navIdx =
      themeConfig.nav_style === 'compact_rail'
        ? 1
        : themeConfig.nav_style === 'liquid_bottom'
          ? 2
          : 0

    return (
      <div className="mi-page-inner">
        <GlassTopAppBar title="主题设置" onBack={() => onChangeSubRoute('main')} />

        {/* 1. 浅色 / 深色双插画预览卡 */}
        <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10 }}>
          <ThemePreviewCard
            title="浅色"
            dark={false}
            keyColor={themeConfig.monet_enabled ? themeConfig.key_color : '#3482FF'}
            selected={!effectiveDark}
            onClick={() => onUpdateTheme({ theme_mode: 'light' })}
          />
          <ThemePreviewCard
            title="深色"
            dark={true}
            pureBlack={themeConfig.pure_black_dark}
            keyColor={themeConfig.monet_enabled ? themeConfig.key_color : '#3482FF'}
            selected={effectiveDark}
            onClick={() => onUpdateTheme({ theme_mode: 'dark' })}
          />
        </div>

        <MiuixCard padding={0} style={{ overflow: 'hidden' }}>
          <SwitchPreference
            title="跟随系统深浅色"
            checked={themeConfig.theme_mode === 'system'}
            onChange={(follow) =>
              onUpdateTheme({
                theme_mode: follow ? 'system' : effectiveDark ? 'dark' : 'light',
              })
            }
          />
          <SwitchPreference
            title="启用 Monet 主题色彩"
            summary="让卡片背景、指示器与状态胶囊自动浸染主题色温"
            checked={themeConfig.monet_enabled}
            onChange={(monet) => onUpdateTheme({ monet_enabled: monet })}
          />

          {themeConfig.monet_enabled ? (
            <>
              <GlassDropdownPreference
                title="主题基准色"
                options={KEY_COLOR_OPTIONS.map((c) => c.label)}
                selectedIndex={selectedColorIdx}
                onSelectIndex={(idx) => {
                  const picked = KEY_COLOR_OPTIONS[idx]?.hex || '#3482FF'
                  onUpdateTheme({ key_color: picked })
                }}
              />

              {/* 直观圆点调色盘快速点选 */}
              <div
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  gap: 9,
                  flexWrap: 'wrap',
                  padding: '10px 16px 14px',
                  borderTop: '1px solid var(--mi-divider)',
                }}
              >
                {KEY_COLOR_OPTIONS.map((opt) => {
                  const sel = opt.hex.toLowerCase() === (themeConfig.key_color || '').toLowerCase()
                  return (
                    <button
                      key={opt.hex}
                      type="button"
                      title={opt.label}
                      onClick={() => onUpdateTheme({ key_color: opt.hex })}
                      style={{
                        width: 26,
                        height: 26,
                        borderRadius: '50%',
                        background: opt.hex,
                        border: sel ? '2.5px solid var(--mi-text)' : '2px solid transparent',
                        cursor: 'pointer',
                        padding: 0,
                      }}
                    />
                  )
                })}
              </div>
            </>
          ) : null}

          <SwitchPreference
            title="纯黑深色背景 (AMOLED)"
            checked={themeConfig.pure_black_dark}
            onChange={(pure) => onUpdateTheme({ pure_black_dark: pure })}
          />
        </MiuixCard>

        <SmallTitle text="界面与导航" />
        <MiuixCard padding={0} style={{ overflow: 'hidden' }}>
          <SwitchPreference
            title="毛玻璃模糊效果"
            summary="启用顶栏、侧栏、下拉菜单与弹窗的实时高斯模糊透射"
            checked={themeConfig.enable_blur}
            onChange={(blur) => onUpdateTheme({ enable_blur: blur })}
          />

          <div className="mi-pref-row" style={{ flexDirection: 'column', alignItems: 'stretch', gap: 8 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <div>
                <div style={{ fontSize: 14.2, fontWeight: 560 }}>界面缩放</div>
                <div style={{ fontSize: 12, color: 'var(--mi-text-muted)' }}>调整全局显示比例</div>
              </div>
              <span style={{ fontSize: 13.2, fontWeight: 680, color: 'var(--mi-primary)' }}>
                {Math.round((themeConfig.page_scale || 1) * 100)}%
              </span>
            </div>
            <input
              type="range"
              min={0.85}
              max={1.15}
              step={0.05}
              value={themeConfig.page_scale || 1}
              onChange={(e) => onUpdateTheme({ page_scale: parseFloat(e.target.value) })}
              style={{ width: '100%', accentColor: 'var(--mi-primary)', cursor: 'pointer' }}
            />
          </div>

          <GlassDropdownPreference
            title="导航栏样式"
            options={navStyles}
            selectedIndex={navIdx}
            onSelectIndex={(idx) => {
              const style =
                idx === 1 ? 'compact_rail' : idx === 2 ? 'liquid_bottom' : 'glass_rail'
              onUpdateTheme({ nav_style: style })
            }}
          />
        </MiuixCard>
      </div>
    )
  }

  // ==================== 二级子页面 2：自定义分类管理 ====================
  if (subRoute === 'categories') {
    const customCats = allCategories.filter((c) => !c.builtin)
    const builtinCats = allCategories.filter((c) => c.builtin)

    return (
      <div className="mi-page-inner">
        <GlassTopAppBar
          title="自定义分类"
          onBack={() => onChangeSubRoute('main')}
          actions={
            <button
              type="button"
              className="mi-glass-icon-btn"
              onClick={() => onOpenCategoryEditor(null)}
              title="新建分类"
            >
              <Icons.Plus size={19} />
            </button>
          }
        />

        <SmallTitle text="自定义分类" />
        <MiuixCard padding={0} style={{ overflow: 'hidden' }}>
          {customCats.map((cat) => (
            <ArrowPreference
              key={cat.id}
              title={cat.name}
              summary={`${cat.default_upload ? '默认上传' : '默认仅本地'}${cat.keywords ? ` · 匹配关键词: ${cat.keywords}` : ''}`}
              startSlot={
                <span
                  style={{
                    width: 12,
                    height: 12,
                    borderRadius: '50%',
                    background: cat.color_hex,
                    flexShrink: 0,
                  }}
                />
              }
              endText="编辑"
              onClick={() => onOpenCategoryEditor(cat)}
            />
          ))}
          <ArrowPreference
            title="+ 新建自定义分类"
            onClick={() => onOpenCategoryEditor(null)}
          />
        </MiuixCard>

        <SmallTitle text="内置分类" />
        <MiuixCard padding={0} style={{ overflow: 'hidden' }}>
          {builtinCats.map((cat) => (
            <ArrowPreference
              key={cat.id}
              title={cat.name}
              startSlot={
                <span
                  style={{
                    width: 12,
                    height: 12,
                    borderRadius: '50%',
                    background: cat.color_hex,
                    flexShrink: 0,
                  }}
                />
              }
              endText={cat.default_upload ? '默认上传' : '默认隔离'}
            />
          ))}
        </MiuixCard>
      </div>
    )
  }

  // ==================== 设置主页面 ====================
  const isPaired = Boolean(
    config?.telemetry_device_id?.trim() && config?.telemetry_secret?.trim(),
  )
  const customCatCount = allCategories.filter((c) => !c.builtin).length
  const themeSummary = `${themeConfig.theme_mode === 'system' ? '跟随系统' : effectiveDark ? '深色' : '浅色'}${themeConfig.monet_enabled ? ' · Monet' : ''}`

  const handleApplyPairing = async (raw: string) => {
    const text = raw.trim()
    if (!text) {
      notify('配对码为空', '请先在博客后台复制一键配对配置 JSON', 'error')
      return
    }
    try {
      const updated = await api.applyTelemetryPairing(text)
      configRef.current = updated
      dirtyRef.current = false
      setPairJsonInput('')
      setShowPairingDialog(false)
      await onChanged()
      notify('绑定成功', `已配对设备 ${updated.telemetry_device_id} 并开启自动上报`, 'success')
      onSyncTodayNow()
    } catch (e: any) {
      notify('配对失败', String(e?.message ?? e), 'error')
    }
  }

  const handleTestBlog = async () => {
    setTestingBlog(true)
    setBlogTest(null)
    try {
      await persistPatch({})
      const res = await api.testBlogSync(
        blogUrl.trim() || DEFAULT_BLOG_URL,
        blogToken.trim(),
        syncMusic,
        ignoreBrowserMusic,
      )
      setBlogTest(res)
      if (res.ok) {
        if (!blogEnabled) {
          setBlogEnabled(true)
          await persistPatch({ blog_sync_enabled: true })
        }
        notify('实时状态连接正常', res.message, 'success')
      } else {
        notify('连接失败', res.message, 'error')
      }
    } catch (e: any) {
      notify('测试失败', String(e?.message ?? e), 'error')
    } finally {
      setTestingBlog(false)
    }
  }

  const handleExportRules = async () => {
    try {
      const json = await api.exportRulesJSON()
      await navigator.clipboard.writeText(json)
      notify('已导出到剪贴板', '分类、别名与上传黑白名单规则 JSON 已复制', 'success')
    } catch (e: any) {
      notify('导出失败', String(e?.message ?? e), 'error')
    }
  }

  const handleImportRules = async () => {
    try {
      const clip = await navigator.clipboard.readText()
      if (!clip || !clip.trim().startsWith('{')) {
        notify('剪贴板中无有效规则 JSON', '请先复制导出的规则配置', 'error')
        return
      }
      await api.importRulesJSON(clip)
      await onChanged()
      notify('导入成功', '分类与上传规则已应用', 'success')
    } catch (e: any) {
      notify('导入失败', String(e?.message ?? e), 'error')
    }
  }

  return (
    <div className="mi-page-inner">
      <GlassTopAppBar title="设置" />

      {/* 1. 外观与主题 */}
      <div>
        <SmallTitle text="外观与界面" />
        <MiuixCard padding={0} style={{ overflow: 'hidden' }}>
          <ArrowPreference
            title="主题设置"
            summary="浅深色预览、14 种 Monet 主题色、毛玻璃模糊、界面缩放与导航栏样式"
            endText={themeSummary}
            onClick={() => onChangeSubRoute('theme')}
          />
        </MiuixCard>
      </div>

      {/* 2. 软件选择与分类规则 */}
      <div>
        <SmallTitle text="软件选择与分类" />
        <MiuixCard padding={0} style={{ overflow: 'hidden' }}>
          <ArrowPreference
            title="全机软件选择与分类管理"
            summary="提前扫描电脑已装软件与 Steam 库，预先勾选上传与分类"
            endText={installedCatalogCount > 0 ? `${installedCatalogCount} 款` : '进入'}
            onClick={onJumpToApps}
          />
          <ArrowPreference
            title="自定义分类管理"
            endText={customCatCount > 0 ? `${customCatCount} 个` : '新建'}
            onClick={() => onChangeSubRoute('categories')}
          />
          <GlassDropdownPreference
            title="默认上传策略"
            options={['默认上传 (排除系统与手动关闭项)', '严格白名单 (仅上传已开启项)']}
            selectedIndex={config?.upload_mode === 'whitelist' ? 1 : 0}
            onSelectIndex={(idx) => onChangeUploadMode(idx === 1 ? 'whitelist' : 'blacklist')}
          />
        </MiuixCard>
      </div>

      {/* 3. 每日记录 (/daily) 服务端配对与加密同步 */}
      <div>
        <SmallTitle text="每日记录配对与加密同步" />
        <MiuixCard padding={0} style={{ overflow: 'hidden' }}>
          <ArrowPreference
            title="绑定服务端凭证"
            summary={
              isPaired
                ? `${config?.blog_url || BLOG_URL_PLACEHOLDER} · ${config?.telemetry_device_id}`
                : '支持从剪贴板一键粘贴博客后台配对配置 JSON'
            }
            endText={isPaired ? '已绑定' : '未绑定'}
            onClick={() => setShowPairingDialog(true)}
          />
          <SwitchPreference
            title="后台每 5 分钟自动加密同步"
            checked={dailyUploadEnabled}
            onChange={(checked) => {
              setDailyUploadEnabled(checked)
              void persistPatch({ daily_upload_enabled: checked })
            }}
          />
          <ArrowPreference
            title="立即加密同步今日数据"
            disabled={!isPaired || syncing}
            endText={syncing ? '同步中…' : '立即同步'}
            onClick={onSyncTodayNow}
          />
          <ArrowPreference
            title="补传近 7 天历史记录"
            summary="重新对齐并覆盖博客上最近 7 天的电脑软件、游戏与视频时长"
            disabled={!isPaired || syncing}
            onClick={onSyncRecent7Days}
          />
          <SwitchPreference
            title="启用本地软件与视频时长统计"
            checked={dailyUsageEnabled}
            onChange={(checked) => {
              setDailyUsageEnabled(checked)
              void persistPatch({ daily_usage_enabled: checked })
            }}
          />
          <div className="mi-pref-row">
            <div>
              <div style={{ fontSize: 14.2, fontWeight: 560 }}>挂机暂停计时阈值（秒）</div>
              <div style={{ fontSize: 12, color: 'var(--mi-text-muted)' }}>
                键鼠无操作超时后暂停普通软件计时（运行中的游戏与播放中的视频不受影响）
              </div>
            </div>
            <MiuixInput
              type="number"
              value={idleTimeoutSec}
              onChange={(v) => {
                setIdleTimeoutSec(v)
                const n = parseInt(v, 10)
                if (Number.isFinite(n)) scheduleDebouncedSave({ idle_timeout_sec: n })
              }}
              style={{ width: 96 }}
            />
          </div>
        </MiuixCard>
      </div>

      {/* 4. 博客首页实时在线与音视频状态 */}
      <div>
        <SmallTitle text="电脑在线与实时音视频状态" />
        <MiuixCard padding={0} style={{ overflow: 'hidden' }}>
          <SwitchPreference
            title="上报电脑实时在线状态"
            summary="向博客首页推送正在玩的游戏、正在看的视频与正在听的音乐"
            checked={blogEnabled}
            onChange={(checked) => {
              setBlogEnabled(checked)
              void persistPatch({ blog_sync_enabled: checked })
            }}
          />

          <div
            style={{
              padding: '12px 16px',
              borderTop: '1px solid var(--mi-divider)',
              display: 'grid',
              gridTemplateColumns: '2fr 1fr',
              gap: 10,
            }}
          >
            <div>
              <div style={{ fontSize: 11.8, color: 'var(--mi-text-muted)', marginBottom: 4 }}>
                博客地址
              </div>
              <MiuixInput
                value={blogUrl}
                onChange={(v) => {
                  setBlogUrl(v)
                  scheduleDebouncedSave({ blog_url: v.trim() })
                }}
                placeholder={BLOG_URL_PLACEHOLDER}
              />
            </div>

            <div>
              <div style={{ fontSize: 11.8, color: 'var(--mi-text-muted)', marginBottom: 4 }}>
                心跳间隔（5~60 秒）
              </div>
              <MiuixInput
                type="number"
                value={blogInterval}
                onChange={(v) => {
                  setBlogInterval(v)
                  const n = parseInt(v, 10)
                  if (Number.isFinite(n)) scheduleDebouncedSave({ blog_interval_sec: n })
                }}
              />
            </div>

            <div style={{ gridColumn: '1 / -1' }}>
              <div style={{ fontSize: 11.8, color: 'var(--mi-text-muted)', marginBottom: 4 }}>
                Presence API Token（实时在线心跳密钥）
              </div>
              <MiuixInput
                type={showToken ? 'text' : 'password'}
                value={blogToken}
                onChange={(v) => {
                  setBlogToken(v)
                  scheduleDebouncedSave({ blog_token: v.trim() })
                }}
                placeholder="粘贴博客后台的 Presence Token"
                rightSlot={
                  <button
                    type="button"
                    onClick={() => setShowToken((s) => !s)}
                    style={{
                      border: 'none',
                      background: 'transparent',
                      color: 'var(--mi-text-muted)',
                      cursor: 'pointer',
                      display: 'flex',
                    }}
                  >
                    {showToken ? <Icons.EyeOff /> : <Icons.Eye />}
                  </button>
                }
              />
            </div>
          </div>

          <SwitchPreference
            title="上报视频媒体会话（SMTC + 浏览器扩展双引擎）"
            checked={syncVideo}
            onChange={(checked) => {
              setSyncVideo(checked)
              void persistPatch({ sync_video: checked })
            }}
          />
          <SwitchPreference
            title="视频隐私保护：仅上报主流已知视频站"
            summary="仅同步 B站 / YouTube / Twitch / AcFun / NicoNico / Netflix / 本地播放器"
            checked={videoOnlyKnownSites}
            disabled={!syncVideo}
            onChange={(checked) => {
              setVideoOnlyKnownSites(checked)
              void persistPatch({ video_only_known_sites: checked })
            }}
          />
          <SwitchPreference
            title="隐藏具体视频标题"
            summary="开启后博客仅展示「正在观看 哔哩哔哩」等平台名称"
            checked={hideVideoTitle}
            disabled={!syncVideo}
            onChange={(checked) => {
              setHideVideoTitle(checked)
              void persistPatch({ hide_video_title_on_blog: checked })
            }}
          />
          <SwitchPreference
            title="上报音乐媒体会话（Windows SMTC）"
            summary="自动读取网易云音乐、QQ 音乐、Spotify、Foobar2000 等播放器"
            checked={syncMusic}
            onChange={(checked) => {
              setSyncMusic(checked)
              void persistPatch({ sync_music: checked })
            }}
          />
          <SwitchPreference
            title="音乐通道忽略普通浏览器网页视频"
            checked={ignoreBrowserMusic}
            disabled={!syncMusic}
            onChange={(checked) => {
              setIgnoreBrowserMusic(checked)
              void persistPatch({ ignore_browser_music: checked })
            }}
          />
          <ArrowPreference
            title="测试实时状态连接"
            endText={testingBlog ? '测试中…' : blogTest ? (blogTest.ok ? '正常' : '异常') : '点击测试'}
            onClick={() => void handleTestBlog()}
          />
          <ArrowPreference
            title="打开配套 Chrome / Edge 浏览器扩展目录"
            summary="可选增强：提供精确视频播放进度百分比与后台标签页识别"
            onClick={() => {
              api
                .openExtensionDir()
                .catch((e) => notify('打开失败', String(e?.message ?? e), 'error'))
            }}
          />
        </MiuixCard>
      </div>

      {/* 5. ESP32 桌面小屏硬件连接 */}
      <div>
        <SmallTitle text="ESP32 桌面小屏连接" />
        <MiuixCard padding={16}>
          <div style={{ display: 'grid', gridTemplateColumns: '2fr 1fr 1fr', gap: 10 }}>
            <div>
              <div style={{ fontSize: 11.8, color: 'var(--mi-text-muted)', marginBottom: 4 }}>
                ESP32 IP 地址
              </div>
              <MiuixInput
                value={ip}
                onChange={(v) => {
                  setIp(v)
                  scheduleDebouncedSave({ esp32_ip: v.trim() })
                }}
                placeholder="192.168.5.86"
              />
            </div>
            <div>
              <div style={{ fontSize: 11.8, color: 'var(--mi-text-muted)', marginBottom: 4 }}>
                UDP 端口
              </div>
              <MiuixInput
                type="number"
                value={port}
                onChange={(v) => {
                  setPort(v)
                  const n = parseInt(v, 10)
                  if (Number.isFinite(n)) scheduleDebouncedSave({ esp32_port: n })
                }}
              />
            </div>
            <div>
              <div style={{ fontSize: 11.8, color: 'var(--mi-text-muted)', marginBottom: 4 }}>
                推送间隔（秒）
              </div>
              <MiuixInput
                type="number"
                value={intervalSec}
                onChange={(v) => {
                  setIntervalSec(v)
                  const n = parseInt(v, 10)
                  if (Number.isFinite(n)) scheduleDebouncedSave({ interval_sec: n })
                }}
              />
            </div>
          </div>
        </MiuixCard>
      </div>

      {/* 6. 规则迁移与系统启动维护 */}
      <div>
        <SmallTitle text="分类规则迁移与系统维护" />
        <MiuixCard padding={0} style={{ overflow: 'hidden' }}>
          <ArrowPreference
            title="导出分类与上传规则到剪贴板"
            onClick={() => void handleExportRules()}
          />
          <ArrowPreference
            title="从剪贴板导入分类与上传规则"
            onClick={() => void handleImportRules()}
          />
          <SwitchPreference
            title="开机自动启动"
            summary="登录 Windows 后自动在后台运行守护"
            checked={autostart}
            onChange={async (checked) => {
              try {
                const real = await api.setAutostart(checked)
                setAutostart(real)
                await onChanged()
              } catch (e: any) {
                notify('设置自启失败', String(e?.message ?? e), 'error')
              }
            }}
          />
          <SwitchPreference
            title="开机启动时最小化到系统托盘"
            checked={startHidden}
            onChange={(checked) => {
              setStartHidden(checked)
              void persistPatch({ start_hidden: checked })
            }}
          />
          <ArrowPreference
            title="打开本地数据与日志目录 (%APPDATA%\GameTime)"
            onClick={() => void api.openDataDir()}
          />
          <ArrowPreference
            title="彻底退出 GameTime"
            danger
            onClick={() => void api.quit()}
          />
        </MiuixCard>
      </div>

      {/* 绑定服务端凭证毛玻璃弹窗 */}
      <GlassDialog
        open={showPairingDialog}
        title="绑定博客设备凭证"
        subtitle="支持一键读取剪贴板中的配对 JSON，也可手动修改设备 ID 与 HMAC 密钥"
        maxWidth={500}
        onClose={() => setShowPairingDialog(false)}
        footer={
          <>
            <button
              type="button"
              className="mi-btn secondary"
              onClick={() => setShowPairingDialog(false)}
            >
              取消
            </button>
            <button
              type="button"
              className="mi-btn primary"
              onClick={async () => {
                if (pairJsonInput.trim().startsWith('{')) {
                  await handleApplyPairing(pairJsonInput)
                  return
                }
                await persistPatch({
                  blog_url: blogUrl.trim() || DEFAULT_BLOG_URL,
                  telemetry_device_id: pairDeviceId.trim(),
                  telemetry_secret: pairSecret.trim(),
                  daily_upload_enabled: Boolean(pairDeviceId.trim() && pairSecret.trim()),
                })
                setShowPairingDialog(false)
                notify('已保存凭证', pairDeviceId.trim() || '已更新', 'success')
              }}
            >
              保存并应用
            </button>
          </>
        }
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          <div style={{ display: 'flex', gap: 8 }}>
            <MiuixInput
              value={pairJsonInput}
              onChange={setPairJsonInput}
              placeholder='粘贴 {"blogUrl":...,"deviceId":...,"hmacSecret":...}'
              style={{ flex: 1 }}
            />
            <button
              type="button"
              className="mi-btn soft"
              onClick={async () => {
                try {
                  const clip = await navigator.clipboard.readText()
                  if (clip && clip.trim().startsWith('{')) {
                    await handleApplyPairing(clip)
                    return
                  }
                  notify('剪贴板未检测到 JSON', '请先在博客后台点击「复制一键配对配置」', 'info')
                } catch {
                  notify('无法直接读取剪贴板', '请粘贴到左侧输入框后点保存', 'info')
                }
              }}
            >
              剪贴板一键配对
            </button>
          </div>

          <div>
            <div style={{ fontSize: 12, color: 'var(--mi-text-muted)', marginBottom: 4 }}>
              博客地址
            </div>
            <MiuixInput value={blogUrl} onChange={setBlogUrl} placeholder={BLOG_URL_PLACEHOLDER} />
          </div>

          <div>
            <div style={{ fontSize: 12, color: 'var(--mi-text-muted)', marginBottom: 4 }}>
              设备 ID (Device ID)
            </div>
            <MiuixInput
              value={pairDeviceId}
              onChange={setPairDeviceId}
              placeholder="winpc-xxxxxxxx"
            />
          </div>

          <div>
            <div style={{ fontSize: 12, color: 'var(--mi-text-muted)', marginBottom: 4 }}>
              HMAC-SHA256 签名密钥
            </div>
            <MiuixInput
              type={showSecret ? 'text' : 'password'}
              value={pairSecret}
              onChange={setPairSecret}
              placeholder="64 位十六进制设备密钥"
              rightSlot={
                <button
                  type="button"
                  onClick={() => setShowSecret((v) => !v)}
                  style={{
                    border: 'none',
                    background: 'transparent',
                    color: 'var(--mi-text-muted)',
                    cursor: 'pointer',
                    display: 'flex',
                  }}
                >
                  {showSecret ? <Icons.EyeOff /> : <Icons.Eye />}
                </button>
              }
            />
          </div>
        </div>
      </GlassDialog>
    </div>
  )
}

// KSU 同款浅色/深色插画预览卡片
function ThemePreviewCard({
  title,
  dark,
  pureBlack,
  keyColor,
  selected,
  onClick,
}: {
  title: string
  dark: boolean
  pureBlack?: boolean
  keyColor: string
  selected: boolean
  onClick: () => void
}) {
  const bg = dark ? (pureBlack ? '#000000' : '#12151C') : '#F3F5FA'
  const card = dark ? (pureBlack ? '#0E1015' : '#1D212B') : '#FFFFFF'
  const bar = dark ? 'rgba(255,255,255,0.12)' : 'rgba(15,23,42,0.1)'

  return (
    <div
      onClick={onClick}
      style={{
        padding: 12,
        borderRadius: 18,
        border: selected ? `2px solid ${keyColor}` : '1.5px solid var(--mi-border)',
        background: 'var(--mi-surface)',
        cursor: 'pointer',
        display: 'flex',
        flexDirection: 'column',
        alignItems: 'center',
        gap: 9,
      }}
    >
      <div
        style={{
          width: '100%',
          height: 92,
          borderRadius: 13,
          background: bg,
          padding: 10,
          display: 'flex',
          gap: 8,
          border: '1px solid rgba(128,128,128,0.14)',
        }}
      >
        <div
          style={{
            width: 28,
            borderRadius: 8,
            background: card,
            padding: 5,
            display: 'flex',
            flexDirection: 'column',
            gap: 5,
          }}
        >
          <div style={{ height: 8, borderRadius: 4, background: keyColor }} />
          <div style={{ height: 6, borderRadius: 3, background: bar }} />
          <div style={{ height: 6, borderRadius: 3, background: bar }} />
        </div>
        <div style={{ flex: 1, display: 'flex', flexDirection: 'column', gap: 6 }}>
          <div
            style={{
              height: 24,
              borderRadius: 8,
              background: card,
              padding: '5px 8px',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
            }}
          >
            <div style={{ width: '48%', height: 7, borderRadius: 4, background: bar }} />
            <div style={{ width: 20, height: 9, borderRadius: 999, background: keyColor }} />
          </div>
          <div
            style={{
              flex: 1,
              borderRadius: 8,
              background: card,
              padding: 7,
              display: 'flex',
              alignItems: 'flex-end',
              gap: 4,
            }}
          >
            {[45, 75, 55, 95, 65, 82].map((h, i) => (
              <div
                key={i}
                style={{
                  flex: 1,
                  height: `${h}%`,
                  borderRadius: 3,
                  background: i === 3 ? keyColor : bar,
                }}
              />
            ))}
          </div>
        </div>
      </div>

      <span
        style={{
          fontSize: 13.3,
          fontWeight: selected ? 720 : 550,
          color: selected ? keyColor : 'var(--mi-text)',
        }}
      >
        {title}
      </span>
    </div>
  )
}

export function CustomCategoryEditorDialog({
  open,
  editing,
  onSave,
  onDelete,
  onClose,
}: {
  open: boolean
  editing: CategoryDef | null
  onSave: (cat: Partial<CategoryDef>) => void
  onDelete: (id: string) => void
  onClose: () => void
}) {
  const [name, setName] = React.useState('')
  const [colorHex, setColorHex] = React.useState(CATEGORY_COLOR_PALETTE[0])
  const [keywords, setKeywords] = React.useState('')
  const [defaultUpload, setDefaultUpload] = React.useState(true)

  React.useEffect(() => {
    if (!open) return
    setName(editing?.name || '')
    setColorHex(editing?.color_hex || CATEGORY_COLOR_PALETTE[0])
    setKeywords(editing?.keywords || '')
    setDefaultUpload(editing ? editing.default_upload : true)
  }, [open, editing])

  return (
    <GlassDialog
      open={open}
      title={editing ? `编辑分类 · ${editing.name}` : '新建自定义分类'}
      maxWidth={450}
      onClose={onClose}
      footer={
        <>
          {editing ? (
            <button
              type="button"
              className="mi-btn danger"
              style={{ marginRight: 'auto' }}
              onClick={() => {
                onDelete(editing.id)
                onClose()
              }}
            >
              删除分类
            </button>
          ) : null}
          <button type="button" className="mi-btn secondary" onClick={onClose}>
            取消
          </button>
          <button
            type="button"
            className="mi-btn primary"
            disabled={!name.trim()}
            onClick={() => {
              onSave({
                id: editing?.id || '',
                name: name.trim(),
                color_hex: colorHex,
                keywords: keywords.trim(),
                default_upload: defaultUpload,
              })
              onClose()
            }}
          >
            保存分类
          </button>
        </>
      }
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
        <div>
          <div style={{ fontSize: 12, color: 'var(--mi-text-muted)', marginBottom: 4 }}>
            分类名称（如：模拟器 / 学习办公 / 画师创作）
          </div>
          <MiuixInput
            value={name}
            onChange={setName}
            placeholder="最多 20 个字"
            maxLength={20}
            autoFocus
          />
        </div>

        <div>
          <div style={{ fontSize: 12, color: 'var(--mi-text-muted)', marginBottom: 4 }}>
            自动归类匹配关键词（选填，英文逗号分隔进程名或软件名）
          </div>
          <MiuixInput
            value={keywords}
            onChange={setKeywords}
            placeholder="例如：retroarch, yuzu, rpcs3, word, excel"
          />
        </div>

        <div>
          <div style={{ fontSize: 12, color: 'var(--mi-text-muted)', marginBottom: 6 }}>
            分类主题色
          </div>
          <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap' }}>
            {CATEGORY_COLOR_PALETTE.map((hex) => {
              const isSel = colorHex.toLowerCase() === hex.toLowerCase()
              return (
                <button
                  key={hex}
                  type="button"
                  onClick={() => setColorHex(hex)}
                  style={{
                    width: 28,
                    height: 28,
                    borderRadius: '50%',
                    background: hex,
                    border: isSel ? '2.5px solid var(--mi-text)' : '2px solid transparent',
                    cursor: 'pointer',
                  }}
                />
              )
            })}
          </div>
        </div>

        <MiuixCard padding={0}>
          <SwitchPreference
            title="该分类应用默认开启上传"
            checked={defaultUpload}
            onChange={setDefaultUpload}
          />
        </MiuixCard>
      </div>
    </GlassDialog>
  )
}
