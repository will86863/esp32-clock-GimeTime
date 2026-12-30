import React from 'react'
import { CatalogAppItem, CategoryDef } from '../api'
import { Icons } from '../components/Icons'
import {
  AppIconAvatar,
  CategoryBadge,
  CompactDropdownFilter,
  GlassDialog,
  GlassMenuButton,
  GlassTopAppBar,
  MiuixCard,
  MiuixInput,
  MiuixSwitch,
  TabRowWithContour,
} from '../components/MiuixKit'
import { formatDurationCompact, hexToRgba } from '../util'

export default function AppsSelectionPage({
  loading,
  catalogApps,
  allCategories,
  uploadMode,
  onRescan,
  onChangeUploadMode,
  onChangeAppCategory,
  onChangeAppUpload,
  onBatchSetUpload,
  onResetManualCategories,
  onChangeAppAlias,
  onOpenNewCustomCategory,
  onQuickAddMonitor,
}: {
  loading: boolean
  catalogApps: CatalogAppItem[]
  allCategories: CategoryDef[]
  uploadMode: string
  onRescan: () => void
  onChangeUploadMode: (mode: 'blacklist' | 'whitelist') => void
  onChangeAppCategory: (appId: string, categoryIdOrEmpty: string) => void
  onChangeAppUpload: (appId: string, allow: boolean) => void
  onBatchSetUpload: (items: CatalogAppItem[], allow: boolean) => void
  onResetManualCategories: () => void
  onChangeAppAlias: (appId: string, alias: string) => void
  onOpenNewCustomCategory: () => void
  onQuickAddMonitor: (exePath: string, rawName: string) => void
}) {
  // 大分类：0 = 全部，1 = 用户软件与游戏（默认），2 = 系统与后台
  const [majorTab, setMajorTab] = React.useState(1)
  const [searchQuery, setSearchQuery] = React.useState('')

  // 三个完全独立组合的毛玻璃下拉筛选器（对齐手机端 InstalledAppsManagerScreen）
  // 1. 上传状态：0 = 全部上传，1 = 已开上传，2 = 未开上传
  const [uploadFilterIdx, setUploadFilterIdx] = React.useState(0)
  // 2. 软件分类：'all' 或具体 category_id
  const [catFilterId, setCatFilterId] = React.useState('all')
  // 3. 归类与来源筛选：0 = 全部条目，1 = 已改分类，2 = 自动分类，3 = Steam游戏，4 = 正在运行，5 = 已在OLED监控
  const [sourceFilterIdx, setSourceFilterIdx] = React.useState(0)

  const [pickerTargetApp, setPickerTargetApp] = React.useState<CatalogAppItem | null>(null)
  const [aliasTargetApp, setAliasTargetApp] = React.useState<CatalogAppItem | null>(null)
  const [aliasText, setAliasText] = React.useState('')

  const userCount = React.useMemo(
    () => catalogApps.filter((a) => a.category_id !== 'system').length,
    [catalogApps],
  )
  const sysCount = React.useMemo(
    () => catalogApps.filter((a) => a.category_id === 'system').length,
    [catalogApps],
  )

  const selectableSubCats = React.useMemo(() => {
    if (majorTab === 1) return allCategories.filter((c) => c.id !== 'system')
    if (majorTab === 2) return allCategories.filter((c) => c.id === 'system')
    return allCategories
  }, [allCategories, majorTab])

  const catDropdownOptions = React.useMemo(
    () => ['全部分类', ...selectableSubCats.map((c) => c.name)],
    [selectableSubCats],
  )
  const catDropdownIdx = React.useMemo(() => {
    if (catFilterId === 'all') return 0
    const idx = selectableSubCats.findIndex((c) => c.id === catFilterId)
    return idx >= 0 ? idx + 1 : 0
  }, [catFilterId, selectableSubCats])

  const filteredList = React.useMemo(() => {
    const q = searchQuery.trim().toLowerCase()
    return catalogApps.filter((app) => {
      if (majorTab === 1 && app.category_id === 'system') return false
      if (majorTab === 2 && app.category_id !== 'system') return false

      if (uploadFilterIdx === 1 && !app.allow_upload) return false
      if (uploadFilterIdx === 2 && app.allow_upload) return false

      if (catFilterId !== 'all' && app.category_id !== catFilterId) return false

      if (sourceFilterIdx === 1 && !app.manual_category) return false
      if (sourceFilterIdx === 2 && app.manual_category) return false
      if (sourceFilterIdx === 3 && app.source !== 'steam') return false
      if (sourceFilterIdx === 4 && !app.running) return false
      if (sourceFilterIdx === 5 && !app.monitored) return false

      if (!q) return true
      return (
        app.name.toLowerCase().includes(q) ||
        app.raw_name.toLowerCase().includes(q) ||
        app.process.toLowerCase().includes(q) ||
        app.exe.toLowerCase().includes(q)
      )
    })
  }, [catalogApps, majorTab, uploadFilterIdx, catFilterId, sourceFilterIdx, searchQuery])

  return (
    <div className="mi-page-inner">
      <GlassTopAppBar
        title="软件选择与分类"
        subtitle={`全机预扫描 · 当前策略：${uploadMode === 'whitelist' ? '严格白名单（仅上传已开启）' : '默认上传（手动关闭的不上传）'}`}
        actions={
          <>
            <button
              type="button"
              className="mi-glass-icon-btn"
              onClick={onRescan}
              disabled={loading}
              title="重新扫描本机已安装软件与 Steam 库"
            >
              <Icons.Sync size={18} />
            </button>

            <GlassMenuButton
              title="批量操作"
              items={[
                {
                  label: `开启当前列表上传 (${filteredList.length})`,
                  onClick: () => onBatchSetUpload(filteredList, true),
                },
                {
                  label: `关闭当前列表上传 (${filteredList.length})`,
                  onClick: () => onBatchSetUpload(filteredList, false),
                },
                {
                  label:
                    uploadMode === 'whitelist'
                      ? '切换为：默认上传策略'
                      : '切换为：严格白名单策略',
                  onClick: () =>
                    onChangeUploadMode(uploadMode === 'whitelist' ? 'blacklist' : 'whitelist'),
                },
                {
                  label: '重置全部手动分类',
                  onClick: onResetManualCategories,
                },
                {
                  label: '+ 新建自定义分类',
                  onClick: onOpenNewCustomCategory,
                },
                {
                  label: '重新全盘扫描程序',
                  onClick: onRescan,
                },
              ]}
            />
          </>
        }
      />

      <TabRowWithContour
        tabs={[
          `全部 (${catalogApps.length})`,
          `软件与游戏 (${userCount})`,
          `系统与后台 (${sysCount})`,
        ]}
        selectedIndex={majorTab}
        onSelect={(idx) => {
          setMajorTab(idx)
          setCatFilterId('all')
        }}
      />

      {/* 搜索与三下拉组合筛选卡 */}
      <MiuixCard padding={13} style={{ display: 'flex', flexDirection: 'column', gap: 9 }}>
        <MiuixInput
          value={searchQuery}
          onChange={setSearchQuery}
          icon={<Icons.Search size={16} />}
          placeholder={`搜索电脑已装软件、Steam 游戏或进程名（当前 ${filteredList.length} 款，无需先运行即可提前勾选）`}
        />

        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 7 }}>
          <CompactDropdownFilter
            options={['全部上传', '已开上传', '未开上传']}
            selectedIndex={uploadFilterIdx}
            highlighted={uploadFilterIdx !== 0}
            onSelectIndex={setUploadFilterIdx}
          />

          <CompactDropdownFilter
            options={catDropdownOptions}
            selectedIndex={catDropdownIdx}
            highlighted={catFilterId !== 'all'}
            onSelectIndex={(idx) => {
              setCatFilterId(idx === 0 ? 'all' : selectableSubCats[idx - 1]?.id || 'all')
            }}
          />

          <CompactDropdownFilter
            options={[
              '全部归类/来源',
              '已改分类 (手动)',
              '未改分类 (自动)',
              '本机 Steam 游戏',
              '正在运行中',
              '已加 OLED 监控',
            ]}
            selectedIndex={sourceFilterIdx}
            highlighted={sourceFilterIdx !== 0}
            onSelectIndex={setSourceFilterIdx}
          />
        </div>
      </MiuixCard>

      {/* 应用列表 */}
      {loading && catalogApps.length === 0 ? (
        <MiuixCard padding={24}>
          <div style={{ fontSize: 13.5, color: 'var(--mi-text-muted)', textAlign: 'center' }}>
            正在扫描本机注册表已装软件、开始菜单、Steam 游戏库与运行进程…
          </div>
        </MiuixCard>
      ) : filteredList.length === 0 ? (
        <MiuixCard padding={24}>
          <div style={{ fontSize: 13.5, color: 'var(--mi-text-muted)', textAlign: 'center' }}>
            当前筛选组合下没有匹配的软件
          </div>
        </MiuixCard>
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
          {filteredList.map((app) => (
            <MiuixCard
              key={app.id}
              padding="10px 13px"
              onClick={() => {
                setAliasTargetApp(app)
                setAliasText(app.name)
              }}
            >
              <div style={{ display: 'flex', alignItems: 'center', gap: 11 }}>
                <AppIconAvatar
                  icon={app.icon}
                  name={app.name}
                  isMedia={app.is_media}
                  size={39}
                  radius={10}
                />

                <div style={{ flex: 1, minWidth: 0 }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 7, minWidth: 0 }}>
                    <span
                      style={{
                        fontSize: 14,
                        fontWeight: 660,
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                    >
                      {app.name}
                    </span>

                    {app.running ? (
                      <span
                        style={{
                          fontSize: 10.5,
                          padding: '1.5px 6px',
                          borderRadius: 6,
                          background: 'rgba(16, 185, 129, 0.15)',
                          color: '#10B981',
                          fontWeight: 680,
                          flexShrink: 0,
                        }}
                      >
                        运行中
                      </span>
                    ) : null}

                    {app.source === 'steam' ? (
                      <span
                        style={{
                          fontSize: 10.5,
                          padding: '1.5px 6px',
                          borderRadius: 6,
                          background: 'var(--mi-primary-soft)',
                          color: 'var(--mi-primary)',
                          fontWeight: 650,
                          flexShrink: 0,
                        }}
                      >
                        Steam
                      </span>
                    ) : null}

                    {app.monitored ? (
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
                        OLED: {app.oled_display}
                      </span>
                    ) : null}
                  </div>

                  <div
                    style={{
                      fontSize: 11.3,
                      color: 'var(--mi-text-muted)',
                      marginTop: 2,
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                    }}
                    title={app.exe || app.process}
                  >
                    {[
                      app.today_seconds > 0 ? `今日 ${formatDurationCompact(app.today_seconds)}` : '',
                      app.recent_14d_seconds > 0 && app.recent_14d_seconds !== app.today_seconds
                        ? `近14天 ${formatDurationCompact(app.recent_14d_seconds)}`
                        : '',
                      app.process,
                    ]
                      .filter(Boolean)
                      .join(' · ')}
                  </div>
                </div>

                {/* 游戏类或 Steam 未加入 OLED 监控时提供一键入库按钮 */}
                {!app.is_media && app.exe && !app.monitored && (app.category_id === 'game' || app.source === 'steam') ? (
                  <button
                    type="button"
                    className="mi-btn sm secondary"
                    onClick={(e) => {
                      e.stopPropagation()
                      onQuickAddMonitor(app.exe, app.name)
                    }}
                    title="一键加入 ESP32 OLED 游戏监控库（自动穿透启动器）"
                  >
                    + OLED
                  </button>
                ) : null}

                <CategoryBadge
                  name={app.category_name}
                  colorHex={app.category_color_hex}
                  isManual={app.manual_category}
                  onClick={() => setPickerTargetApp(app)}
                />

                <MiuixSwitch
                  checked={app.allow_upload}
                  onChange={(checked) => onChangeAppUpload(app.id, checked)}
                />
              </div>
            </MiuixCard>
          ))}
        </div>
      )}

      {/* 分类选择毛玻璃弹窗 */}
      {pickerTargetApp ? (
        <GlassDialog
          open={true}
          title={`调整分类 · ${pickerTargetApp.name}`}
          maxWidth={430}
          onClose={() => setPickerTargetApp(null)}
          footer={
            <>
              <button
                type="button"
                className="mi-btn soft"
                onClick={() => {
                  setPickerTargetApp(null)
                  onOpenNewCustomCategory()
                }}
              >
                + 新建分类
              </button>
              <button
                type="button"
                className="mi-btn secondary"
                onClick={() => setPickerTargetApp(null)}
              >
                关闭
              </button>
            </>
          }
        >
          <div style={{ display: 'flex', flexDirection: 'column', gap: 7 }}>
            {(() => {
              const autoName =
                allCategories.find((c) => c.id === pickerTargetApp.auto_category_id)?.name || '自动'
              const isAuto = !pickerTargetApp.manual_category
              return (
                <CategoryPickRow
                  label={`自动分类 (${autoName})`}
                  colorHex="#3482FF"
                  selected={isAuto}
                  onClick={() => {
                    onChangeAppCategory(pickerTargetApp.id, '')
                    setPickerTargetApp(null)
                  }}
                />
              )
            })()}

            {allCategories.map((c) => (
              <CategoryPickRow
                key={c.id}
                label={c.builtin ? c.name : `${c.name} (自定义)`}
                colorHex={c.color_hex}
                selected={pickerTargetApp.manual_category && pickerTargetApp.category_id === c.id}
                onClick={() => {
                  onChangeAppCategory(pickerTargetApp.id, c.id)
                  setPickerTargetApp(null)
                }}
              />
            ))}
          </div>
        </GlassDialog>
      ) : null}

      {/* 自定义展示别名弹窗 */}
      {aliasTargetApp ? (
        <GlassDialog
          open={true}
          title={`自定义名称 · ${aliasTargetApp.raw_name}`}
          subtitle={aliasTargetApp.exe || aliasTargetApp.process}
          maxWidth={430}
          onClose={() => setAliasTargetApp(null)}
          footer={
            <>
              <button
                type="button"
                className="mi-btn secondary"
                onClick={() => {
                  onChangeAppAlias(aliasTargetApp.id, '')
                  setAliasTargetApp(null)
                }}
              >
                恢复原名
              </button>
              <button
                type="button"
                className="mi-btn primary"
                onClick={() => {
                  onChangeAppAlias(aliasTargetApp.id, aliasText.trim())
                  setAliasTargetApp(null)
                }}
              >
                保存
              </button>
            </>
          }
        >
          <MiuixInput
            value={aliasText}
            onChange={setAliasText}
            placeholder={aliasTargetApp.raw_name}
            autoFocus
          />
        </GlassDialog>
      ) : null}
    </div>
  )
}

function CategoryPickRow({
  label,
  colorHex,
  selected,
  onClick,
}: {
  label: string
  colorHex: string
  selected: boolean
  onClick: () => void
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      style={{
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'space-between',
        padding: '10px 13px',
        borderRadius: 11,
        border: 'none',
        background: selected ? hexToRgba(colorHex, 0.16) : 'var(--mi-secondary)',
        color: selected ? colorHex : 'var(--mi-text)',
        fontWeight: selected ? 700 : 530,
        fontSize: 13.6,
        cursor: 'pointer',
        textAlign: 'left',
      }}
    >
      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 9 }}>
        <span
          style={{
            width: 9,
            height: 9,
            borderRadius: '50%',
            background: colorHex,
          }}
        />
        {label}
      </span>
      {selected ? <span style={{ fontSize: 12, fontWeight: 680 }}>当前</span> : null}
    </button>
  )
}
