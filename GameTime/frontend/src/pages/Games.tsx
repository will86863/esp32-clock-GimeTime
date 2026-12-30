import React from 'react'
import {
  App as api,
  Config,
  DiscoveredApp,
  ExeCandidate,
  Game,
  LiveStatus,
  ResolveResult,
} from '../api'
import { Icons } from '../components/Icons'
import {
  AppIconAvatar,
  GlassDialog,
  GlassTopAppBar,
  MiuixCard,
  MiuixInput,
  MiuixSwitch,
  SwitchPreference,
  TabRowWithContour,
} from '../components/MiuixKit'
import { checkDisplay, DISPLAY_MAX, fmtHMS } from '../util'

type AddState = {
  open: boolean
  loading: boolean
  result: ResolveResult | null
  exe: string
  altExes: string[]
  watchDir: string
  enableDirTrack: boolean
  display: string
  blogName: string
  steamName: string
  appid: string
  source: string
  message: string
  error: string
}

const emptyAdd: AddState = {
  open: false,
  loading: false,
  result: null,
  exe: '',
  altExes: [],
  watchDir: '',
  enableDirTrack: true,
  display: '',
  blogName: '',
  steamName: '',
  appid: '',
  source: '',
  message: '',
  error: '',
}

type DiscoverTab = 'running' | 'steam' | 'installed'

export default function GamesMonitorPage({
  config,
  live,
  pendingDropPath,
  onConsumeDropPath,
  onChanged,
  notify,
}: {
  config: Config | null
  live: LiveStatus | null
  pendingDropPath: string | null
  onConsumeDropPath: () => void
  onChanged: () => Promise<void> | void
  notify: (t: string, b: string, i?: 'success' | 'error' | 'info') => void
}) {
  const [add, setAdd] = React.useState<AddState>(emptyAdd)
  const [busy, setBusy] = React.useState('')
  const [filterQ, setFilterQ] = React.useState('')

  // 快速发现程序批量导入弹窗
  const [discOpen, setDiscOpen] = React.useState(false)
  const [discTab, setDiscTab] = React.useState<DiscoverTab>('running')
  const [discLoading, setDiscLoading] = React.useState(false)
  const [discItems, setDiscItems] = React.useState<DiscoveredApp[]>([])
  const [discQuery, setDiscQuery] = React.useState('')
  const [discSelected, setDiscSelected] = React.useState<Record<string, boolean>>({})

  // 编辑与主程序重选弹窗（支持为旧启动器条目重新扫描并切换为真实游戏本体）
  const [editing, setEditing] = React.useState<Game | null>(null)
  const [editOled, setEditOled] = React.useState('')
  const [editBlogName, setEditBlogName] = React.useState('')
  const [editExe, setEditExe] = React.useState('')
  const [editDirTrack, setEditDirTrack] = React.useState(true)
  const [editCandidates, setEditCandidates] = React.useState<ExeCandidate[]>([])
  const [editScanning, setEditScanning] = React.useState(false)

  const games = config?.games ?? []

  const applyResolve = React.useCallback((r: ResolveResult) => {
    const cands = r.candidates ?? []
    let exe = r.exe || ''
    if (!exe && cands.length >= 1) exe = cands[0].path
    setAdd({
      open: true,
      loading: false,
      result: r,
      exe,
      altExes: r.alt_exes || [],
      watchDir: r.watch_dir || '',
      enableDirTrack: Boolean(r.watch_dir && r.watch_dir !== '-'),
      display: r.suggested || '',
      blogName: r.blog_name || r.steam?.name || '',
      steamName: r.steam?.name || '',
      appid: r.steam?.appid || '',
      source: r.steam ? 'steam' : r.kind,
      message: r.message || '',
      error: r.error || '',
    })
  }, [])

  const resolveAndOpen = React.useCallback(
    async (path: string) => {
      setAdd({ ...emptyAdd, open: true, loading: true })
      try {
        const r = await api.resolvePath(path)
        applyResolve(r)
      } catch (e: any) {
        setAdd({ ...emptyAdd, open: true, error: String(e?.message ?? e) })
      }
    },
    [applyResolve],
  )

  // 响应全局拖入的 .exe / .lnk / .url / 游戏文件夹
  React.useEffect(() => {
    if (!pendingDropPath) return
    const p = pendingDropPath
    onConsumeDropPath()
    void resolveAndOpen(p)
  }, [pendingDropPath, onConsumeDropPath, resolveAndOpen])

  const pickFile = async () => {
    setAdd({ ...emptyAdd, open: true, loading: true })
    try {
      const r = await api.pickFile()
      if (!r || (!r.error && !r.exe && !r.steam)) {
        setAdd(emptyAdd)
        return
      }
      applyResolve(r)
    } catch (e: any) {
      setAdd({ ...emptyAdd, open: true, error: String(e?.message ?? e) })
    }
  }

  const pickFolder = async () => {
    setAdd({ ...emptyAdd, open: true, loading: true })
    try {
      const r = await api.pickGameFolder()
      if (!r || (!r.error && !r.exe && !(r.candidates && r.candidates.length))) {
        setAdd(emptyAdd)
        return
      }
      applyResolve(r)
    } catch (e: any) {
      setAdd({ ...emptyAdd, open: true, error: String(e?.message ?? e) })
    }
  }

  const loadDiscover = React.useCallback(
    async (tab: DiscoverTab) => {
      setDiscLoading(true)
      setDiscSelected({})
      try {
        const list = await api.discoverApps(tab)
        setDiscItems(list || [])
      } catch (e: any) {
        notify('扫描失败', String(e?.message ?? e), 'error')
      } finally {
        setDiscLoading(false)
      }
    },
    [notify],
  )

  const openDiscover = (tab: DiscoverTab) => {
    setDiscTab(tab)
    setDiscQuery('')
    setDiscOpen(true)
    void loadDiscover(tab)
  }

  const submitBatchDiscover = async () => {
    const chosen = discItems.filter((it) => !it.already_added && discSelected[it.exe])
    if (chosen.length === 0) return
    setBusy('batch')
    try {
      const addedCount = await api.batchAddGames(
        chosen.map((it) => ({
          exe: it.exe,
          display: it.suggested_display,
          blog_name: it.title,
          appid: it.appid || '',
          source: it.source === 'steam' ? 'steam' : 'exe',
        })),
      )
      await onChanged()
      notify('批量导入完成', `已加入 ${addedCount} 款监控游戏（自动穿透启动器目录）`, 'success')
      setDiscOpen(false)
    } catch (e: any) {
      notify('添加失败', String(e?.message ?? e), 'error')
    } finally {
      setBusy('')
    }
  }

  const handleToggleAutoSteam = async (checked: boolean) => {
    setBusy('autosteam')
    try {
      const added = await api.setAutoAddSteam(checked)
      await onChanged()
      if (checked) {
        notify(
          '已开启自动导入 Steam 游戏',
          added > 0 ? `本次新导入了 ${added} 款本地 Steam 游戏` : '后续新安装的 Steam 游戏将自动入库',
          'success',
        )
      }
    } catch (e: any) {
      notify('设置失败', String(e?.message ?? e), 'error')
    } finally {
      setBusy('')
    }
  }

  const submitAdd = async () => {
    if (!add.exe) {
      setAdd((a) => ({ ...a, error: '请先选择游戏主程序 exe' }))
      return
    }
    const derr = checkDisplay(add.display)
    if (derr) {
      setAdd((a) => ({ ...a, error: derr }))
      return
    }
    setBusy('add')
    try {
      await api.addGame({
        exe: add.exe,
        alt_exes: add.altExes,
        watch_dir: add.enableDirTrack ? add.watchDir : '-',
        display: add.display.trim(),
        blog_name: add.blogName.trim(),
        appid: add.appid,
        source: add.source || 'exe',
      })
      setAdd(emptyAdd)
      await onChanged()
      notify('已加入监控库', add.blogName.trim() || add.display.trim(), 'success')
    } catch (e: any) {
      setAdd((a) => ({ ...a, error: String(e?.message ?? e) }))
    } finally {
      setBusy('')
    }
  }

  const openEditor = (g: Game) => {
    setEditing(g)
    setEditOled(g.display)
    setEditBlogName(g.blog_name || '')
    setEditExe(g.exe)
    setEditDirTrack(g.watch_dir !== '-')
    setEditCandidates([])
  }

  const handleScanGameDirForEdit = async () => {
    if (!editing) return
    const targetDir =
      editing.watch_dir && editing.watch_dir !== '-'
        ? editing.watch_dir
        : editing.exe.replace(/[\\/][^\\/]+$/, '')
    if (!targetDir) return
    setEditScanning(true)
    try {
      const cands = await api.scanFolderCandidates(targetDir)
      setEditCandidates(cands || [])
      if (!cands || cands.length === 0) {
        notify('未发现其他候选程序', targetDir, 'info')
      }
    } catch (e: any) {
      notify('扫描目录失败', String(e?.message ?? e), 'error')
    } finally {
      setEditScanning(false)
    }
  }

  const submitEdit = async () => {
    if (!editing) return
    const err = checkDisplay(editOled)
    if (err) {
      notify('OLED 短名不合法', err, 'error')
      return
    }
    setBusy(editing.id)
    try {
      await api.updateGame({
        ...editing,
        exe: editExe.trim() || editing.exe,
        display: editOled.trim(),
        blog_name: editBlogName.trim(),
        watch_dir: editDirTrack
          ? editing.watch_dir && editing.watch_dir !== '-'
            ? editing.watch_dir
            : ''
          : '-',
      })
      setEditing(null)
      await onChanged()
      notify('已保存修改', editBlogName.trim() || editOled.trim(), 'success')
    } catch (e: any) {
      notify('保存失败', String(e?.message ?? e), 'error')
    } finally {
      setBusy('')
    }
  }

  const toggleSyncBlog = async (g: Game, allow: boolean) => {
    try {
      await api.toggleGameBlogSync(g.id, allow)
      await onChanged()
    } catch (e: any) {
      notify('操作失败', String(e?.message ?? e), 'error')
    }
  }

  const delGame = async (g: Game) => {
    setBusy(g.id)
    try {
      await api.deleteGame(g.id)
      await onChanged()
      notify('已移出监控', `${g.blog_name || g.display}（历史游玩统计仍保留）`, 'info')
    } catch (e: any) {
      notify('移除失败', String(e?.message ?? e), 'error')
    } finally {
      setBusy('')
    }
  }

  const runningId = React.useMemo(() => {
    if (!live?.running) return ''
    return games.find((g) => g.display === live.name)?.id ?? ''
  }, [live, games])

  const filteredGames = React.useMemo(() => {
    const q = filterQ.trim().toLowerCase()
    if (!q) return games
    return games.filter(
      (g) =>
        g.display.toLowerCase().includes(q) ||
        (g.blog_name || '').toLowerCase().includes(q) ||
        g.process.toLowerCase().includes(q) ||
        g.exe.toLowerCase().includes(q) ||
        (g.watch_dir || '').toLowerCase().includes(q),
    )
  }, [games, filterQ])

  const filteredDisc = React.useMemo(() => {
    const q = discQuery.trim().toLowerCase()
    if (!q) return discItems
    return discItems.filter(
      (it) =>
        it.title.toLowerCase().includes(q) ||
        it.process.toLowerCase().includes(q) ||
        it.exe.toLowerCase().includes(q),
    )
  }, [discItems, discQuery])

  const selectedDiscCount = Object.values(discSelected).filter(Boolean).length
  const cands: ExeCandidate[] = add.result?.candidates ?? []
  const editOledErr = editing ? checkDisplay(editOled) : ''

  return (
    <div className="mi-page-inner">
      <GlassTopAppBar
        title={`游戏监控 (${games.length})`}
        subtitle="进程级后台计时 · 自动穿透启动器与子目录 · ESP32 OLED 小屏实时推送"
        actions={
          <>
            <button
              type="button"
              className="mi-btn sm primary"
              onClick={() => openDiscover('running')}
            >
              <Icons.Plus size={15} />
              <span>快速勾选添加</span>
            </button>
            <button
              type="button"
              className="mi-btn sm soft"
              onClick={() => openDiscover('steam')}
            >
              <span>扫描 Steam</span>
            </button>
            <button type="button" className="mi-btn sm secondary" onClick={pickFolder}>
              <Icons.FolderOpen size={15} />
              <span>选游戏目录</span>
            </button>
            <button type="button" className="mi-btn sm secondary" onClick={pickFile}>
              <span>选文件</span>
            </button>
          </>
        }
      />

      {/* 自动导入 Steam + 拖放说明 + 搜索控制卡 */}
      <MiuixCard padding={0} style={{ overflow: 'hidden' }}>
        <SwitchPreference
          title="自动导入本机已安装的 Steam 游戏"
          summary="开启后自动扫描所有 Steam 游戏库，无需逐个手动添加"
          checked={Boolean(config?.auto_add_steam)}
          disabled={busy === 'autosteam'}
          onChange={(checked) => void handleToggleAutoSteam(checked)}
        />

        <div style={{ padding: '11px 16px 13px', borderTop: '1px solid var(--mi-divider)' }}>
          <div
            style={{
              padding: '12px 14px',
              borderRadius: 13,
              border: '1.5px dashed var(--mi-primary-border)',
              background: 'var(--mi-primary-soft)',
              display: 'flex',
              alignItems: 'center',
              gap: 10,
              marginBottom: games.length > 0 ? 10 : 0,
            }}
          >
            <Icons.Sparkles size={18} color="var(--mi-primary)" style={{ flexShrink: 0 }} />
            <div style={{ fontSize: 12.4, lineHeight: 1.45 }}>
              <strong>支持直接把 `.exe`、桌面快捷方式（`.lnk / .url`）或「整个游戏文件夹」拖进窗口添加。</strong>
              <span style={{ color: 'var(--mi-text-sec)', marginLeft: 4 }}>
                即使添加的是启动器（Launcher），也会自动绑定游戏目录与派生子进程——后续用翻译器、Locale Emulator、Mod 加载器或直接启动游戏本体都能准确记录。
              </span>
            </div>
          </div>

          {games.length > 0 ? (
            <MiuixInput
              value={filterQ}
              onChange={setFilterQ}
              icon={<Icons.Search size={16} />}
              placeholder={`在 ${games.length} 款监控游戏中搜索名称、OLED 短名或目录…`}
            />
          ) : null}
        </div>
      </MiuixCard>

      {/* 游戏监控列表 */}
      {filteredGames.length === 0 ? (
        <MiuixCard padding={32}>
          <div style={{ textAlign: 'center', color: 'var(--mi-text-muted)' }}>
            <div style={{ fontSize: 14.5, fontWeight: 660, color: 'var(--mi-text-sec)' }}>
              {games.length === 0 ? '还没有添加 OLED 监控游戏' : '没有匹配的监控游戏'}
            </div>
            <div style={{ fontSize: 12.3, marginTop: 6 }}>
              点击右上角「快速勾选添加」、「选游戏目录」或直接拖入快捷方式即可导入
            </div>
          </div>
        </MiuixCard>
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
          {filteredGames.map((g) => {
            const isRun = runningId === g.id
            const allowBlog = g.sync_blog !== false
            const dirTracked = Boolean(g.watch_dir && g.watch_dir !== '-')
            const altCount = g.alt_exes?.length || 0

            return (
              <MiuixCard
                key={g.id}
                padding="12px 15px"
                style={
                  isRun
                    ? {
                        borderColor: 'rgba(16, 185, 129, 0.48)',
                        background: 'var(--mi-surface)',
                      }
                    : undefined
                }
              >
                <div style={{ display: 'flex', alignItems: 'center', gap: 13 }}>
                  <AppIconAvatar
                    icon={g.icon}
                    name={g.blog_name || g.display}
                    size={42}
                    radius={11}
                  />

                  <div style={{ flex: 1, minWidth: 0 }}>
                    <div
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        gap: 7,
                        flexWrap: 'wrap',
                      }}
                    >
                      <span
                        style={{
                          fontSize: 14.5,
                          fontWeight: 700,
                          overflow: 'hidden',
                          textOverflow: 'ellipsis',
                          whiteSpace: 'nowrap',
                        }}
                      >
                        {g.blog_name || g.display}
                      </span>

                      <span
                        style={{
                          fontSize: 10.8,
                          padding: '1.5px 7px',
                          borderRadius: 6,
                          background: 'var(--mi-secondary)',
                          color: 'var(--mi-text-sec)',
                          fontWeight: 650,
                          fontFamily: 'ui-monospace, Consolas, monospace',
                        }}
                      >
                        OLED: {g.display}
                      </span>

                      {g.appid ? (
                        <span
                          style={{
                            fontSize: 10.8,
                            padding: '1.5px 7px',
                            borderRadius: 6,
                            background: 'var(--mi-primary-soft)',
                            color: 'var(--mi-primary)',
                            fontWeight: 650,
                          }}
                        >
                          Steam #{g.appid}
                        </span>
                      ) : null}

                      {dirTracked ? (
                        <span
                          style={{
                            fontSize: 10.8,
                            padding: '1.5px 7px',
                            borderRadius: 6,
                            background: 'rgba(139, 92, 246, 0.14)',
                            color: '#8B5CF6',
                            fontWeight: 650,
                          }}
                          title={`已开启目录穿透追踪：${g.watch_dir}`}
                        >
                          目录穿透{altCount > 0 ? ` +${altCount}` : ''}
                        </span>
                      ) : altCount > 0 ? (
                        <span
                          style={{
                            fontSize: 10.8,
                            padding: '1.5px 7px',
                            borderRadius: 6,
                            background: 'rgba(139, 92, 246, 0.14)',
                            color: '#8B5CF6',
                            fontWeight: 650,
                          }}
                        >
                          +{altCount} 关联进程
                        </span>
                      ) : null}

                      {isRun ? (
                        <span
                          style={{
                            fontSize: 11,
                            padding: '2px 8px',
                            borderRadius: 999,
                            background: 'rgba(16, 185, 129, 0.16)',
                            color: '#10B981',
                            fontWeight: 720,
                            fontVariantNumeric: 'tabular-nums',
                          }}
                        >
                          运行中 · {fmtHMS(live?.up || 0)}
                        </span>
                      ) : null}
                    </div>

                    <div
                      style={{
                        fontSize: 11.5,
                        color: 'var(--mi-text-muted)',
                        marginTop: 3,
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                      title={g.exe}
                    >
                      {g.process} · {dirTracked ? `监控目录: ${g.watch_dir}` : g.exe}
                    </div>
                  </div>

                  <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexShrink: 0 }}>
                    <div
                      style={{ display: 'flex', alignItems: 'center', gap: 6 }}
                      title={allowBlog ? '允许同步到博客' : '仅本地 OLED 与本地统计'}
                    >
                      <span style={{ fontSize: 11.8, color: 'var(--mi-text-muted)' }}>博客</span>
                      <MiuixSwitch
                        checked={allowBlog}
                        onChange={(checked) => void toggleSyncBlog(g, checked)}
                      />
                    </div>

                    <button
                      type="button"
                      className="mi-glass-icon-btn"
                      style={{ width: 33, height: 33 }}
                      onClick={() => openEditor(g)}
                      title="修改名称或重选真实主程序"
                    >
                      <Icons.Edit size={15} />
                    </button>

                    <button
                      type="button"
                      className="mi-glass-icon-btn"
                      style={{ width: 33, height: 33 }}
                      onClick={() => void api.openGameFolder(g.exe)}
                      title="打开所在文件夹"
                    >
                      <Icons.FolderOpen size={15} />
                    </button>

                    <button
                      type="button"
                      className="mi-glass-icon-btn"
                      style={{ width: 33, height: 33 }}
                      disabled={busy === g.id}
                      onClick={() => void delGame(g)}
                      title="移出 OLED 监控列表"
                    >
                      <Icons.Trash size={15} />
                    </button>
                  </div>
                </div>
              </MiuixCard>
            )
          })}
        </div>
      )}

      {/* ===================== 1. 快速发现与批量导入弹窗 ===================== */}
      <GlassDialog
        open={discOpen}
        title="快速选择本机游戏或程序"
        maxWidth={680}
        onClose={() => setDiscOpen(false)}
        footer={
          <>
            <button type="button" className="mi-btn secondary" onClick={() => setDiscOpen(false)}>
              取消
            </button>
            <button
              type="button"
              className="mi-btn primary"
              disabled={selectedDiscCount === 0 || busy === 'batch'}
              onClick={submitBatchDiscover}
            >
              {busy === 'batch' ? '导入中…' : `一键导入所选 (${selectedDiscCount})`}
            </button>
          </>
        }
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 11 }}>
          <TabRowWithContour
            tabs={['正在运行', '本机 Steam 游戏', '已安装桌面程序']}
            selectedIndex={discTab === 'running' ? 0 : discTab === 'steam' ? 1 : 2}
            onSelect={(idx) => {
              const next: DiscoverTab = idx === 0 ? 'running' : idx === 1 ? 'steam' : 'installed'
              setDiscTab(next)
              void loadDiscover(next)
            }}
          />

          <div style={{ display: 'flex', gap: 8 }}>
            <MiuixInput
              value={discQuery}
              onChange={setDiscQuery}
              icon={<Icons.Search size={16} />}
              placeholder="按名称或 exe 筛选…"
              style={{ flex: 1 }}
            />
            <button
              type="button"
              className="mi-btn sm secondary"
              onClick={() => {
                const next: Record<string, boolean> = {}
                for (const it of filteredDisc) {
                  if (!it.already_added) next[it.exe] = true
                }
                setDiscSelected(next)
              }}
            >
              全选未添加
            </button>
            <button
              type="button"
              className="mi-btn sm secondary"
              onClick={() => setDiscSelected({})}
            >
              清空
            </button>
          </div>

          {discLoading ? (
            <div style={{ padding: 28, textAlign: 'center', color: 'var(--mi-text-muted)' }}>
              正在扫描程序与图标…
            </div>
          ) : filteredDisc.length === 0 ? (
            <div style={{ padding: 28, textAlign: 'center', color: 'var(--mi-text-muted)' }}>
              未找到匹配程序
            </div>
          ) : (
            <div
              style={{
                display: 'flex',
                flexDirection: 'column',
                gap: 6,
                maxHeight: 360,
                overflowY: 'auto',
              }}
            >
              {filteredDisc.map((it) => {
                const checked = Boolean(discSelected[it.exe])
                return (
                  <div
                    key={it.exe}
                    onClick={() => {
                      if (it.already_added) return
                      setDiscSelected((prev) => ({ ...prev, [it.exe]: !checked }))
                    }}
                    style={{
                      display: 'flex',
                      alignItems: 'center',
                      gap: 11,
                      padding: '9px 12px',
                      borderRadius: 12,
                      border: checked
                        ? '1.5px solid var(--mi-primary)'
                        : '1px solid var(--mi-border)',
                      background: checked ? 'var(--mi-primary-soft)' : 'var(--mi-secondary)',
                      opacity: it.already_added ? 0.55 : 1,
                      cursor: it.already_added ? 'default' : 'pointer',
                    }}
                  >
                    <AppIconAvatar icon={it.icon} name={it.title} size={34} radius={8} />
                    <div style={{ flex: 1, minWidth: 0 }}>
                      <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                        <span
                          style={{
                            fontWeight: 660,
                            fontSize: 13.5,
                            overflow: 'hidden',
                            textOverflow: 'ellipsis',
                            whiteSpace: 'nowrap',
                          }}
                        >
                          {it.title}
                        </span>
                        {it.appid ? (
                          <span
                            style={{
                              fontSize: 10.5,
                              padding: '1px 6px',
                              borderRadius: 5,
                              background: 'var(--mi-primary-soft)',
                              color: 'var(--mi-primary)',
                            }}
                          >
                            Steam #{it.appid}
                          </span>
                        ) : null}
                      </div>
                      <div
                        style={{
                          fontSize: 11.2,
                          color: 'var(--mi-text-muted)',
                          overflow: 'hidden',
                          textOverflow: 'ellipsis',
                          whiteSpace: 'nowrap',
                        }}
                      >
                        {it.process} · OLED: {it.suggested_display}
                      </div>
                    </div>

                    {it.already_added ? (
                      <span style={{ fontSize: 11.5, color: 'var(--mi-text-muted)' }}>已添加</span>
                    ) : checked ? (
                      <Icons.Check size={17} color="var(--mi-primary)" />
                    ) : null}
                  </div>
                )
              })}
            </div>
          )}
        </div>
      </GlassDialog>

      {/* ===================== 2. 添加游戏 / 启动器智能穿透确认弹窗 ===================== */}
      <GlassDialog
        open={add.open}
        title="添加监控游戏"
        maxWidth={580}
        onClose={() => setAdd(emptyAdd)}
        footer={
          <>
            <button type="button" className="mi-btn secondary" onClick={() => setAdd(emptyAdd)}>
              取消
            </button>
            <button
              type="button"
              className="mi-btn primary"
              disabled={add.loading || !add.exe || Boolean(checkDisplay(add.display))}
              onClick={submitAdd}
            >
              {busy === 'add' ? '添加中…' : '确认添加'}
            </button>
          </>
        }
      >
        {add.loading ? (
          <div style={{ padding: 24, textAlign: 'center', color: 'var(--mi-text-muted)' }}>
            正在解析目标与扫描游戏目录候选主程序…
          </div>
        ) : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            {add.message ? (
              <div
                style={{
                  padding: '10px 13px',
                  borderRadius: 11,
                  background: 'var(--mi-primary-soft)',
                  color: 'var(--mi-text)',
                  fontSize: 12.4,
                  lineHeight: 1.45,
                }}
              >
                {add.message}
              </div>
            ) : null}

            {cands.length > 1 ? (
              <div>
                <div
                  style={{
                    fontSize: 12.2,
                    fontWeight: 680,
                    color: 'var(--mi-text-sec)',
                    marginBottom: 6,
                  }}
                >
                  发现目录内有 {cands.length} 个可执行文件，已为你优先推荐真实游戏本体：
                </div>
                <div
                  style={{
                    maxHeight: 210,
                    overflowY: 'auto',
                    display: 'flex',
                    flexDirection: 'column',
                    gap: 6,
                  }}
                >
                  {cands.map((c) => {
                    const sel = add.exe === c.path
                    return (
                      <div
                        key={c.path}
                        onClick={() => setAdd((a) => ({ ...a, exe: c.path }))}
                        style={{
                          display: 'flex',
                          alignItems: 'center',
                          gap: 10,
                          padding: '8px 11px',
                          borderRadius: 11,
                          border: sel
                            ? '1.5px solid var(--mi-primary)'
                            : '1px solid var(--mi-border)',
                          background: sel ? 'var(--mi-primary-soft)' : 'var(--mi-secondary)',
                          cursor: 'pointer',
                        }}
                      >
                        <AppIconAvatar icon={c.icon} name={c.name} size={30} radius={7} />
                        <div style={{ flex: 1, minWidth: 0 }}>
                          <div style={{ fontSize: 13, fontWeight: 660 }}>{c.name}</div>
                          <div
                            style={{
                              fontSize: 11.2,
                              color: 'var(--mi-text-muted)',
                              overflow: 'hidden',
                              textOverflow: 'ellipsis',
                              whiteSpace: 'nowrap',
                            }}
                          >
                            {c.sizetext} · {c.reason}
                          </div>
                        </div>
                        {c.preferred ? (
                          <span
                            style={{
                              fontSize: 10.5,
                              padding: '1.5px 6px',
                              borderRadius: 6,
                              background: 'rgba(16, 185, 129, 0.16)',
                              color: '#10B981',
                              fontWeight: 680,
                            }}
                          >
                            推荐本体
                          </span>
                        ) : null}
                        {sel ? <Icons.Check size={16} color="var(--mi-primary)" /> : null}
                      </div>
                    )
                  })}
                </div>
              </div>
            ) : null}

            <div>
              <div style={{ fontSize: 12, color: 'var(--mi-text-muted)', marginBottom: 4 }}>
                主程序路径
              </div>
              <MiuixInput
                value={add.exe}
                onChange={(v) => setAdd((a) => ({ ...a, exe: v }))}
                placeholder="D:\Games\MyGame\Game.exe"
              />
            </div>

            {add.watchDir ? (
              <MiuixCard padding={0}>
                <SwitchPreference
                  title="启用游戏目录智能穿透追踪（强烈推荐）"
                  summary={`自动匹配 ${add.watchDir} 下实际运行的游戏进程（解决启动器秒退或绕过启动器直启）`}
                  checked={add.enableDirTrack}
                  onChange={(v) => setAdd((a) => ({ ...a, enableDirTrack: v }))}
                />
              </MiuixCard>
            ) : null}

            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1.2fr', gap: 10 }}>
              <div>
                <div style={{ fontSize: 12, color: 'var(--mi-text-muted)', marginBottom: 4 }}>
                  OLED 英文短名（纯 ASCII ≤16 字符）
                </div>
                <MiuixInput
                  value={add.display}
                  maxLength={DISPLAY_MAX + 6}
                  onChange={(v) => setAdd((a) => ({ ...a, display: v }))}
                  rightSlot={
                    <span style={{ fontSize: 11, color: 'var(--mi-text-muted)' }}>
                      {add.display.length}/{DISPLAY_MAX}
                    </span>
                  }
                />
                {checkDisplay(add.display) ? (
                  <div style={{ fontSize: 11.5, color: '#EF4444', marginTop: 3 }}>
                    {checkDisplay(add.display)}
                  </div>
                ) : null}
              </div>

              <div>
                <div style={{ fontSize: 12, color: 'var(--mi-text-muted)', marginBottom: 4 }}>
                  友好名称 / 博客展示名（支持中文完整名）
                </div>
                <MiuixInput
                  value={add.blogName}
                  onChange={(v) => setAdd((a) => ({ ...a, blogName: v }))}
                  placeholder="例如：鸣潮 / Ever17"
                />
              </div>
            </div>

            {add.error ? (
              <div style={{ fontSize: 12.2, color: '#EF4444' }}>{add.error}</div>
            ) : null}
          </div>
        )}
      </GlassDialog>

      {/* ===================== 3. 编辑监控游戏 & 穿透启动器重绑弹窗 ===================== */}
      <GlassDialog
        open={Boolean(editing)}
        title={`编辑监控项 · ${editing?.blog_name || editing?.display || ''}`}
        maxWidth={540}
        onClose={() => setEditing(null)}
        footer={
          <>
            <button type="button" className="mi-btn secondary" onClick={() => setEditing(null)}>
              取消
            </button>
            <button
              type="button"
              className="mi-btn primary"
              disabled={Boolean(editOledErr) || busy === editing?.id}
              onClick={submitEdit}
            >
              保存修改
            </button>
          </>
        }
      >
        {editing ? (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1.2fr', gap: 10 }}>
              <div>
                <div style={{ fontSize: 12, color: 'var(--mi-text-muted)', marginBottom: 4 }}>
                  OLED 英文短名（≤16 ASCII）
                </div>
                <MiuixInput
                  value={editOled}
                  maxLength={DISPLAY_MAX + 6}
                  onChange={setEditOled}
                  rightSlot={
                    <span style={{ fontSize: 11, color: 'var(--mi-text-muted)' }}>
                      {editOled.length}/{DISPLAY_MAX}
                    </span>
                  }
                />
                {editOledErr ? (
                  <div style={{ fontSize: 11.5, color: '#EF4444', marginTop: 3 }}>{editOledErr}</div>
                ) : null}
              </div>

              <div>
                <div style={{ fontSize: 12, color: 'var(--mi-text-muted)', marginBottom: 4 }}>
                  友好名称 / 博客展示名
                </div>
                <MiuixInput
                  value={editBlogName}
                  onChange={setEditBlogName}
                  placeholder="留空则使用 OLED 短名"
                />
              </div>
            </div>

            <div>
              <div
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  marginBottom: 4,
                }}
              >
                <span style={{ fontSize: 12, color: 'var(--mi-text-muted)' }}>
                  绑定主程序（若原为启动器，可点右侧自动扫描切换为真实游戏本体）
                </span>
                <button
                  type="button"
                  className="mi-btn sm soft"
                  disabled={editScanning}
                  onClick={handleScanGameDirForEdit}
                >
                  {editScanning ? '扫描中…' : '扫描同目录真实主程序'}
                </button>
              </div>
              <MiuixInput value={editExe} onChange={setEditExe} />
            </div>

            {editCandidates.length > 0 ? (
              <div
                style={{
                  maxHeight: 185,
                  overflowY: 'auto',
                  display: 'flex',
                  flexDirection: 'column',
                  gap: 5,
                }}
              >
                {editCandidates.map((c) => {
                  const sel = editExe.toLowerCase() === c.path.toLowerCase()
                  return (
                    <div
                      key={c.path}
                      onClick={() => setEditExe(c.path)}
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        gap: 9,
                        padding: '7px 10px',
                        borderRadius: 10,
                        border: sel
                          ? '1.5px solid var(--mi-primary)'
                          : '1px solid var(--mi-border)',
                        background: sel ? 'var(--mi-primary-soft)' : 'var(--mi-secondary)',
                        cursor: 'pointer',
                      }}
                    >
                      <AppIconAvatar icon={c.icon} name={c.name} size={28} radius={6} />
                      <div style={{ flex: 1, minWidth: 0 }}>
                        <div style={{ fontSize: 12.6, fontWeight: 660 }}>{c.name}</div>
                        <div style={{ fontSize: 11, color: 'var(--mi-text-muted)' }}>
                          {c.sizetext} · {c.reason}
                        </div>
                      </div>
                      {sel ? <Icons.Check size={15} color="var(--mi-primary)" /> : null}
                    </div>
                  )
                })}
              </div>
            ) : null}

            <MiuixCard padding={0}>
              <SwitchPreference
                title="启用游戏目录智能穿透追踪"
                summary="即使不通过原启动器运行（如直启子目录 Shipping.exe / Locale Emulator / Mod加载器）也自动识别"
                checked={editDirTrack}
                onChange={setEditDirTrack}
              />
            </MiuixCard>

            {editing.alt_exes && editing.alt_exes.length > 0 ? (
              <div style={{ fontSize: 11.5, color: 'var(--mi-text-muted)', lineHeight: 1.45 }}>
                已关联额外进程：{editing.alt_exes.join(' ； ')}
              </div>
            ) : null}
          </div>
        ) : null}
      </GlassDialog>
    </div>
  )
}
