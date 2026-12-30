import React from 'react'
import { Icons } from './Icons'
import {
  formatDuration,
  formatDurationCompact,
  formatShortMonthDay,
  hexToRgba,
  todayDateString,
} from '../util'

// ==================== 1. 渐进毛玻璃吸顶导航栏 (GlassTopAppBar) ====================

export function GlassTopAppBar({
  title,
  subtitle,
  onBack,
  actions,
}: {
  title: string
  subtitle?: string
  onBack?: () => void
  actions?: React.ReactNode
}) {
  return (
    <header className="mi-topbar">
      <div className="mi-topbar-inner">
        <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0 }}>
          {onBack ? (
            <button
              type="button"
              className="mi-glass-icon-btn"
              onClick={onBack}
              title="返回"
            >
              <Icons.ChevronLeft size={19} />
            </button>
          ) : null}
          <div style={{ display: 'flex', flexDirection: 'column', minWidth: 0 }}>
            <div
              style={{
                fontSize: 20,
                fontWeight: 750,
                letterSpacing: '-0.2px',
                lineHeight: 1.25,
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                whiteSpace: 'nowrap',
              }}
            >
              {title}
            </div>
            {subtitle ? (
              <span
                style={{
                  fontSize: 12,
                  color: 'var(--mi-text-muted)',
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {subtitle}
              </span>
            ) : null}
          </div>
        </div>
        {actions ? (
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexShrink: 0 }}>
            {actions}
          </div>
        ) : null}
      </div>
    </header>
  )
}

// ==================== 2. Miuix 卡片与分组标题 ====================

export function MiuixCard({
  children,
  padding = 16,
  onClick,
  style,
  className = '',
}: {
  children: React.ReactNode
  padding?: number | string
  onClick?: () => void
  style?: React.CSSProperties
  className?: string
}) {
  return (
    <div
      className={`mi-card ${onClick ? 'clickable' : ''} ${className}`}
      onClick={onClick}
      style={{ padding, ...style }}
    >
      {children}
    </div>
  )
}

export function SmallTitle({ text }: { text: string }) {
  return <div className="mi-small-title">{text}</div>
}

export function HorizontalDivider({ margin = '12px 0' }: { margin?: string }) {
  return (
    <div
      style={{
        height: 1,
        width: '100%',
        background: 'var(--mi-divider)',
        margin,
      }}
    />
  )
}

// ==================== 3. Miuix 开关、输入框、胶囊筛选与轮廓分段器 ====================

export function MiuixSwitch({
  checked,
  disabled,
  onChange,
}: {
  checked: boolean
  disabled?: boolean
  onChange: (next: boolean) => void
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      disabled={disabled}
      className={`mi-switch ${checked ? 'checked' : ''}`}
      onClick={(e) => {
        e.stopPropagation()
        if (!disabled) onChange(!checked)
      }}
    >
      <span className="mi-switch-thumb" />
    </button>
  )
}

export function MiuixInput({
  value,
  onChange,
  placeholder,
  icon,
  rightSlot,
  type = 'text',
  maxLength,
  autoFocus,
  style,
}: {
  value: string
  onChange: (v: string) => void
  placeholder?: string
  icon?: React.ReactNode
  rightSlot?: React.ReactNode
  type?: string
  maxLength?: number
  autoFocus?: boolean
  style?: React.CSSProperties
}) {
  return (
    <div className="mi-input-wrap" style={style}>
      {icon ? <span style={{ color: 'var(--mi-text-muted)', display: 'flex' }}>{icon}</span> : null}
      <input
        className="mi-input"
        type={type}
        value={value}
        maxLength={maxLength}
        autoFocus={autoFocus}
        placeholder={placeholder}
        onChange={(e) => onChange(e.target.value)}
      />
      {rightSlot ? <span style={{ display: 'flex', alignItems: 'center' }}>{rightSlot}</span> : null}
    </div>
  )
}

export function TabRowWithContour({
  tabs,
  selectedIndex,
  onSelect,
}: {
  tabs: string[]
  selectedIndex: number
  onSelect: (index: number) => void
}) {
  return (
    <div className="mi-contour-tabs">
      {tabs.map((t, idx) => (
        <button
          key={t}
          type="button"
          className={`mi-contour-tab ${idx === selectedIndex ? 'selected' : ''}`}
          onClick={() => onSelect(idx)}
        >
          {t}
        </button>
      ))}
    </div>
  )
}

export function FilterChipPill({
  text,
  selected,
  accentColor,
  onClick,
}: {
  text: string
  selected: boolean
  accentColor?: string
  onClick: () => void
}) {
  const bg = selected ? accentColor || 'var(--mi-primary)' : 'var(--mi-secondary)'
  const fg = selected ? '#FFFFFF' : 'var(--mi-text-sec)'
  return (
    <button
      type="button"
      onClick={onClick}
      style={{
        padding: '5.5px 13px',
        borderRadius: 999,
        border: 'none',
        background: bg,
        color: fg,
        fontSize: 12.2,
        fontWeight: selected ? 650 : 500,
        cursor: 'pointer',
        transition: 'all 0.15s ease',
        whiteSpace: 'nowrap',
      }}
    >
      {text}
    </button>
  )
}

// ==================== 4. 毛玻璃弹出下拉筛选器与三点菜单 (CompactDropdownFilter & GlassMenuButton) ====================

function useAnchoredPopup() {
  const [open, setOpen] = React.useState(false)
  const [pos, setPos] = React.useState<{ top: number; left: number; minWidth: number }>({
    top: 0,
    left: 0,
    minWidth: 176,
  })
  const anchorRef = React.useRef<HTMLButtonElement>(null)
  const popupRef = React.useRef<HTMLDivElement>(null)

  const toggle = React.useCallback((e?: React.MouseEvent) => {
    e?.stopPropagation()
    setOpen((prev) => {
      if (!prev && anchorRef.current) {
        const rect = anchorRef.current.getBoundingClientRect()
        const estHeight = 280
        const estWidth = Math.max(186, rect.width)
        const top =
          rect.bottom + estHeight > window.innerHeight - 14 && rect.top > estHeight
            ? Math.max(12, rect.top - estHeight - 6)
            : rect.bottom + 6
        const left = Math.min(rect.left, Math.max(12, window.innerWidth - estWidth - 16))
        setPos({ top, left, minWidth: Math.max(168, rect.width) })
      }
      return !prev
    })
  }, [])

  React.useEffect(() => {
    if (!open) return
    const onDown = (ev: MouseEvent) => {
      const target = ev.target as Node
      if (
        popupRef.current &&
        !popupRef.current.contains(target) &&
        anchorRef.current &&
        !anchorRef.current.contains(target)
      ) {
        setOpen(false)
      }
    }
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') setOpen(false)
    }
    window.addEventListener('mousedown', onDown)
    window.addEventListener('keydown', onKey)
    window.addEventListener('scroll', () => setOpen(false), true)
    return () => {
      window.removeEventListener('mousedown', onDown)
      window.removeEventListener('keydown', onKey)
    }
  }, [open])

  return { open, setOpen, pos, anchorRef, popupRef, toggle }
}

export function CompactDropdownFilter({
  labelPrefix,
  options,
  selectedIndex,
  onSelectIndex,
  highlighted = false,
  style,
}: {
  labelPrefix?: string
  options: string[]
  selectedIndex: number
  onSelectIndex: (idx: number) => void
  highlighted?: boolean
  style?: React.CSSProperties
}) {
  const safeIdx = Math.max(0, Math.min(selectedIndex, Math.max(0, options.length - 1)))
  const currentText = options[safeIdx] || ''
  const { open, setOpen, pos, anchorRef, popupRef, toggle } = useAnchoredPopup()

  return (
    <>
      <button
        ref={anchorRef}
        type="button"
        onClick={toggle}
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 6,
          padding: '8.5px 11px',
          borderRadius: 11,
          border: highlighted ? '1px solid var(--mi-primary-border)' : '1px solid transparent',
          background: highlighted ? 'var(--mi-primary-soft)' : 'var(--mi-secondary)',
          color: highlighted ? 'var(--mi-primary)' : 'var(--mi-text)',
          fontSize: 12.6,
          fontWeight: highlighted ? 650 : 530,
          cursor: 'pointer',
          minWidth: 0,
          ...style,
        }}
      >
        <span
          style={{
            overflow: 'hidden',
            textOverflow: 'ellipsis',
            whiteSpace: 'nowrap',
            minWidth: 0,
          }}
        >
          {labelPrefix ? (
            <span style={{ color: 'var(--mi-text-muted)', fontWeight: 500, marginRight: 4 }}>
              {labelPrefix}:
            </span>
          ) : null}
          {currentText}
        </span>
        <Icons.ChevronDown
          size={14}
          color={highlighted ? 'var(--mi-primary)' : 'var(--mi-text-muted)'}
          style={{ flexShrink: 0 }}
        />
      </button>

      {open ? (
        <div
          ref={popupRef}
          className="mi-popup-menu"
          style={{ top: pos.top, left: pos.left, minWidth: pos.minWidth }}
        >
          {options.map((opt, idx) => (
            <button
              key={`${opt}-${idx}`}
              type="button"
              className={`mi-popup-item ${idx === safeIdx ? 'selected' : ''}`}
              onClick={(e) => {
                e.stopPropagation()
                setOpen(false)
                onSelectIndex(idx)
              }}
            >
              <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                {opt}
              </span>
              {idx === safeIdx ? <Icons.Check size={15} /> : null}
            </button>
          ))}
        </div>
      ) : null}
    </>
  )
}

export function GlassMenuButton({
  title = '更多操作',
  items,
}: {
  title?: string
  items: { label: string; danger?: boolean; onClick: () => void }[]
}) {
  const { open, setOpen, pos, anchorRef, popupRef, toggle } = useAnchoredPopup()

  return (
    <>
      <button
        ref={anchorRef}
        type="button"
        className="mi-glass-icon-btn"
        title={title}
        onClick={toggle}
      >
        <Icons.MoreHorizontal size={19} />
      </button>
      {open ? (
        <div
          ref={popupRef}
          className="mi-popup-menu"
          style={{
            top: pos.top,
            left: Math.min(pos.left, window.innerWidth - 236),
            minWidth: 215,
          }}
        >
          {items.map((it) => (
            <button
              key={it.label}
              type="button"
              className="mi-popup-item"
              style={it.danger ? { color: '#EF4444' } : undefined}
              onClick={() => {
                setOpen(false)
                it.onClick()
              }}
            >
              <span>{it.label}</span>
            </button>
          ))}
        </div>
      ) : null}
    </>
  )
}

// ==================== 5. Miuix Preference 行组件 ====================

export function SwitchPreference({
  title,
  summary,
  checked,
  disabled,
  onChange,
}: {
  title: string
  summary?: string
  checked: boolean
  disabled?: boolean
  onChange: (next: boolean) => void
}) {
  return (
    <div
      className={`mi-pref-row clickable ${disabled ? 'disabled' : ''}`}
      onClick={() => {
        if (!disabled) onChange(!checked)
      }}
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: 2, minWidth: 0 }}>
        <span style={{ fontSize: 14.2, fontWeight: 560 }}>{title}</span>
        {summary ? (
          <span style={{ fontSize: 12, color: 'var(--mi-text-muted)', lineHeight: 1.38 }}>
            {summary}
          </span>
        ) : null}
      </div>
      <MiuixSwitch checked={checked} disabled={disabled} onChange={onChange} />
    </div>
  )
}

export function ArrowPreference({
  title,
  summary,
  startSlot,
  endText,
  endSlot,
  disabled,
  danger,
  onClick,
}: {
  title: string
  summary?: string
  startSlot?: React.ReactNode
  endText?: string
  endSlot?: React.ReactNode
  disabled?: boolean
  danger?: boolean
  onClick?: () => void
}) {
  return (
    <div
      className={`mi-pref-row ${onClick && !disabled ? 'clickable' : ''} ${disabled ? 'disabled' : ''}`}
      onClick={disabled ? undefined : onClick}
    >
      <div style={{ display: 'flex', alignItems: 'center', gap: 11, minWidth: 0, flex: 1 }}>
        {startSlot}
        <div style={{ display: 'flex', flexDirection: 'column', gap: 2, minWidth: 0 }}>
          <span
            style={{
              fontSize: 14.2,
              fontWeight: 560,
              color: danger ? '#EF4444' : undefined,
            }}
          >
            {title}
          </span>
          {summary ? (
            <span
              style={{
                fontSize: 12,
                color: 'var(--mi-text-muted)',
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                whiteSpace: 'nowrap',
              }}
            >
              {summary}
            </span>
          ) : null}
        </div>
      </div>
      <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexShrink: 0 }}>
        {endText ? (
          <span style={{ fontSize: 13, color: 'var(--mi-text-muted)' }}>{endText}</span>
        ) : null}
        {endSlot}
        {onClick ? <Icons.ChevronRight size={16} color="var(--mi-text-muted)" /> : null}
      </div>
    </div>
  )
}

export function GlassDropdownPreference({
  title,
  summary,
  options,
  selectedIndex,
  onSelectIndex,
}: {
  title: string
  summary?: string
  options: string[]
  selectedIndex: number
  onSelectIndex: (idx: number) => void
}) {
  return (
    <div className="mi-pref-row">
      <div style={{ display: 'flex', flexDirection: 'column', gap: 2, minWidth: 0, flex: 1 }}>
        <span style={{ fontSize: 14.2, fontWeight: 560 }}>{title}</span>
        {summary ? (
          <span style={{ fontSize: 12, color: 'var(--mi-text-muted)' }}>{summary}</span>
        ) : null}
      </div>
      <CompactDropdownFilter
        options={options}
        selectedIndex={selectedIndex}
        onSelectIndex={onSelectIndex}
        style={{ maxWidth: 260 }}
      />
    </div>
  )
}

// ==================== 6. 毛玻璃模态框 (GlassDialog) ====================

export function GlassDialog({
  open,
  title,
  subtitle,
  maxWidth = 520,
  onClose,
  children,
  footer,
}: {
  open: boolean
  title: string
  subtitle?: string
  maxWidth?: number
  onClose: () => void
  children: React.ReactNode
  footer?: React.ReactNode
}) {
  React.useEffect(() => {
    if (!open) return
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])

  if (!open) return null

  return (
    <div
      className="mi-dialog-backdrop"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose()
      }}
    >
      <div
        className="mi-dialog-surface"
        style={{ maxWidth }}
        onMouseDown={(e) => e.stopPropagation()}
      >
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 12,
            padding: '18px 20px 12px',
            borderBottom: '1px solid var(--mi-divider)',
          }}
        >
          <div style={{ minWidth: 0 }}>
            <div
              style={{
                fontSize: 17,
                fontWeight: 720,
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                whiteSpace: 'nowrap',
              }}
            >
              {title}
            </div>
            {subtitle ? (
              <div style={{ fontSize: 12, color: 'var(--mi-text-muted)', marginTop: 2 }}>
                {subtitle}
              </div>
            ) : null}
          </div>
          <button type="button" className="mi-glass-icon-btn" onClick={onClose} title="关闭">
            <Icons.Close size={17} />
          </button>
        </div>

        <div style={{ padding: '16px 20px', overflowY: 'auto', flex: 1 }}>{children}</div>

        {footer ? (
          <div
            style={{
              padding: '12px 20px 16px',
              borderTop: '1px solid var(--mi-divider)',
              display: 'flex',
              justifyContent: 'flex-end',
              gap: 10,
            }}
          >
            {footer}
          </div>
        ) : null}
      </div>
    </div>
  )
}

// ==================== 7. 图标、分类徽章与指标砖 ====================

export function AppIconAvatar({
  icon,
  name,
  isMedia,
  size = 40,
  radius = 11,
}: {
  icon?: string
  name: string
  isMedia?: boolean
  size?: number
  radius?: number
}) {
  const [broken, setBroken] = React.useState(false)
  React.useEffect(() => {
    setBroken(false)
  }, [icon])

  if (icon && !broken) {
    return (
      <img
        src={icon}
        alt=""
        onError={() => setBroken(true)}
        style={{
          width: size,
          height: size,
          borderRadius: radius,
          objectFit: 'contain',
          background: 'var(--mi-secondary)',
          padding: Math.max(2, Math.round(size * 0.08)),
          flexShrink: 0,
        }}
      />
    )
  }

  const initial = (name || '?').trim().slice(0, 1).toUpperCase()
  return (
    <div
      style={{
        width: size,
        height: size,
        borderRadius: radius,
        background: isMedia ? 'rgba(236, 72, 153, 0.14)' : 'var(--mi-primary-soft)',
        color: isMedia ? '#EC4899' : 'var(--mi-primary)',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        fontWeight: 750,
        fontSize: Math.round(size * 0.39),
        flexShrink: 0,
      }}
    >
      {isMedia ? <Icons.Video size={Math.round(size * 0.48)} /> : initial}
    </div>
  )
}

export function CategoryBadge({
  name,
  colorHex,
  isManual,
  onClick,
}: {
  name: string
  colorHex: string
  isManual?: boolean
  onClick?: (e: React.MouseEvent) => void
}) {
  const hex = colorHex || '#3482FF'
  return (
    <span
      onClick={
        onClick
          ? (e) => {
              e.stopPropagation()
              onClick(e)
            }
          : undefined
      }
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        gap: 5,
        padding: '2.5px 8.5px',
        borderRadius: 8,
        background: hexToRgba(hex, 0.14),
        color: hex,
        fontSize: 11.2,
        fontWeight: 600,
        cursor: onClick ? 'pointer' : 'default',
        whiteSpace: 'nowrap',
        flexShrink: 0,
      }}
      title={onClick ? '点击修改分类' : undefined}
    >
      <span
        style={{
          width: 6,
          height: 6,
          borderRadius: '50%',
          background: hex,
          flexShrink: 0,
        }}
      />
      {isManual ? `${name} · 手动` : name}
    </span>
  )
}

export function MetricTile({
  label,
  value,
  sub,
  accent = 'var(--mi-primary)',
  children,
}: {
  label: string
  value?: string
  sub?: string
  accent?: string
  children?: React.ReactNode
}) {
  return (
    <div
      style={{
        flex: 1,
        minWidth: 0,
        borderRadius: 13,
        background: 'var(--mi-secondary)',
        padding: '11px 14px',
        display: 'flex',
        flexDirection: 'column',
        justifyContent: 'space-between',
        gap: 5,
      }}
    >
      <span
        style={{
          fontSize: 11.8,
          color: 'var(--mi-text-muted)',
          whiteSpace: 'nowrap',
          overflow: 'hidden',
          textOverflow: 'ellipsis',
        }}
      >
        {label}
      </span>
      {children ? (
        children
      ) : (
        <div style={{ display: 'flex', alignItems: 'baseline', gap: 6, minWidth: 0 }}>
          <span
            style={{
              fontSize: 17.5,
              fontWeight: 750,
              color: accent,
              fontVariantNumeric: 'tabular-nums',
              whiteSpace: 'nowrap',
              overflow: 'hidden',
              textOverflow: 'ellipsis',
            }}
          >
            {value}
          </span>
          {sub ? (
            <span
              style={{
                fontSize: 11.5,
                color: 'var(--mi-text-muted)',
                whiteSpace: 'nowrap',
                overflow: 'hidden',
                textOverflow: 'ellipsis',
              }}
            >
              {sub}
            </span>
          ) : null}
        </div>
      )}
    </div>
  )
}

// ==================== 8. 手机端同款 24h 分时图与多日联动柱状图 ====================

export function HourlyDistributionChart({
  hourlySeconds,
  barColor = 'var(--mi-primary)',
  height = 68,
}: {
  hourlySeconds: number[]
  barColor?: string
  height?: number
}) {
  const maxVal = React.useMemo(() => {
    let m = 60
    for (const v of hourlySeconds || []) {
      if (v > m) m = v
    }
    return m
  }, [hourlySeconds])

  return (
    <div style={{ width: '100%' }}>
      <div
        style={{
          display: 'grid',
          gridTemplateColumns: 'repeat(24, minmax(0, 1fr))',
          gap: 3.5,
          height,
          alignItems: 'end',
        }}
      >
        {Array.from({ length: 24 }, (_, h) => {
          const v = hourlySeconds?.[h] || 0
          const pct = v > 0 ? Math.max(9, Math.min(100, Math.round((v / maxVal) * 100))) : 5
          return (
            <div
              key={h}
              title={`${String(h).padStart(2, '0')}:00 ~ ${String(h).padStart(2, '0')}:59 · ${formatDuration(v)}`}
              style={{
                height: '100%',
                display: 'flex',
                alignItems: 'flex-end',
              }}
            >
              <div
                style={{
                  width: '100%',
                  height: `${pct}%`,
                  borderRadius: '3.5px 3.5px 1.5px 1.5px',
                  background: v > 0 ? barColor : 'var(--mi-divider)',
                  transition: 'height 0.22s ease, background-color 0.18s ease',
                }}
              />
            </div>
          )
        })}
      </div>
      <div
        style={{
          display: 'flex',
          justifyContent: 'space-between',
          marginTop: 5,
          fontSize: 10.5,
          color: 'var(--mi-text-muted)',
          fontVariantNumeric: 'tabular-nums',
        }}
      >
        {['00', '06', '12', '18', '23'].map((lb) => (
          <span key={lb}>{lb}</span>
        ))}
      </div>
    </div>
  )
}

export function DailyBarsChart({
  dates,
  valuesSec,
  selectedIndex,
  onSelectIndex,
  barColor = 'var(--mi-primary)',
  height = 96,
}: {
  dates: string[]
  valuesSec: number[]
  selectedIndex: number | null
  onSelectIndex: (idx: number) => void
  barColor?: string
  height?: number
}) {
  if (!dates || dates.length === 0) return null
  const maxVal = Math.max(600, ...valuesSec)
  const allHighlighted = selectedIndex === null

  const anchorIndices = React.useMemo(() => {
    if (dates.length <= 7) return dates.map((_, i) => i)
    const last = dates.length - 1
    return Array.from(
      new Set([
        0,
        Math.floor(last * 0.25),
        Math.floor(last * 0.5),
        Math.floor(last * 0.75),
        last,
      ]),
    )
  }, [dates])

  return (
    <div style={{ width: '100%' }}>
      <div
        style={{
          display: 'grid',
          gridTemplateColumns: `repeat(${dates.length}, minmax(0, 1fr))`,
          gap: dates.length > 14 ? 4 : dates.length > 8 ? 6 : 10,
          height,
          alignItems: 'end',
        }}
      >
        {dates.map((dt, i) => {
          const v = valuesSec[i] || 0
          const pct = v > 0 ? Math.max(8, Math.min(100, Math.round((v / maxVal) * 100))) : 4
          const isSel = selectedIndex === i
          const opacity = isSel ? 1 : allHighlighted && v > 0 ? 0.78 : v > 0 ? 0.34 : 1
          return (
            <div
              key={dt}
              onClick={() => onSelectIndex(i)}
              title={`${dt} · ${formatDuration(v)}（点击聚焦）`}
              style={{
                height: '100%',
                display: 'flex',
                alignItems: 'flex-end',
                justifyContent: 'center',
                cursor: 'pointer',
                borderRadius: 7,
              }}
            >
              <div
                style={{
                  width: dates.length > 10 ? '78%' : '62%',
                  height: `${pct}%`,
                  borderRadius: '6px 6px 2.5px 2.5px',
                  background: v > 0 ? barColor : 'var(--mi-divider)',
                  opacity,
                  transition: 'all 0.2s ease',
                }}
              />
            </div>
          )
        })}
      </div>

      {dates.length <= 7 ? (
        <div
          style={{
            display: 'grid',
            gridTemplateColumns: `repeat(${dates.length}, minmax(0, 1fr))`,
            gap: 10,
            marginTop: 6,
          }}
        >
          {dates.map((dt, i) => {
            const isSel = selectedIndex === i
            return (
              <span
                key={dt}
                style={{
                  textAlign: 'center',
                  fontSize: 10.8,
                  fontWeight: isSel ? 700 : 450,
                  color: isSel ? barColor : 'var(--mi-text-muted)',
                  fontVariantNumeric: 'tabular-nums',
                  whiteSpace: 'nowrap',
                }}
              >
                {formatShortMonthDay(dt)}
              </span>
            )
          })}
        </div>
      ) : (
        <div
          style={{
            display: 'flex',
            justifyContent: 'space-between',
            marginTop: 6,
          }}
        >
          {anchorIndices.map((idx) => {
            const isSel = selectedIndex === idx
            return (
              <span
                key={dates[idx]}
                style={{
                  fontSize: 10.8,
                  fontWeight: isSel ? 700 : 450,
                  color: isSel ? barColor : 'var(--mi-text-muted)',
                  fontVariantNumeric: 'tabular-nums',
                  whiteSpace: 'nowrap',
                }}
              >
                {formatShortMonthDay(dates[idx])}
              </span>
            )
          })}
        </div>
      )}
    </div>
  )
}

// ==================== 9. Miuix 月历日期选择弹窗 (CalendarPickerDialog) ====================

export function CalendarPickerDialog({
  open,
  selectedDate,
  recordedDates,
  onSelectDate,
  onClose,
}: {
  open: boolean
  selectedDate: string
  recordedDates: Set<string>
  onSelectDate: (date: string) => void
  onClose: () => void
}) {
  const todayStr = todayDateString()
  const [viewYear, setViewYear] = React.useState(() => {
    const y = parseInt((selectedDate || todayStr).split('-')[0], 10)
    return Number.isFinite(y) ? y : new Date().getFullYear()
  })
  const [viewMonth, setViewMonth] = React.useState(() => {
    const m = parseInt((selectedDate || todayStr).split('-')[1], 10) - 1
    return Number.isFinite(m) ? Math.max(0, Math.min(11, m)) : new Date().getMonth()
  })

  React.useEffect(() => {
    if (!open) return
    const parts = (selectedDate || todayStr).split('-')
    const y = parseInt(parts[0], 10)
    const m = parseInt(parts[1], 10) - 1
    if (Number.isFinite(y)) setViewYear(y)
    if (Number.isFinite(m)) setViewMonth(Math.max(0, Math.min(11, m)))
  }, [open, selectedDate, todayStr])

  const todayParts = todayStr.split('-').map((x) => parseInt(x, 10))
  const canGoNext =
    viewYear < todayParts[0] || (viewYear === todayParts[0] && viewMonth < todayParts[1] - 1)

  const firstDow = new Date(viewYear, viewMonth, 1).getDay()
  const daysInMonth = new Date(viewYear, viewMonth + 1, 0).getDate()
  const totalCells = Math.ceil((firstDow + daysInMonth) / 7) * 7

  return (
    <GlassDialog
      open={open}
      title="选择日期"
      maxWidth={380}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="mi-btn secondary" onClick={onClose}>
            取消
          </button>
          <button
            type="button"
            className="mi-btn primary"
            onClick={() => {
              onSelectDate(todayStr)
              onClose()
            }}
          >
            回到今天
          </button>
        </>
      }
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            padding: '4px 6px',
            borderRadius: 12,
            background: 'var(--mi-secondary)',
          }}
        >
          <button
            type="button"
            className="mi-glass-icon-btn"
            style={{ width: 32, height: 32, border: 'none' }}
            onClick={() => {
              if (viewMonth === 0) {
                setViewYear((y) => y - 1)
                setViewMonth(11)
              } else {
                setViewMonth((m) => m - 1)
              }
            }}
          >
            <Icons.ChevronLeft size={17} />
          </button>
          <span style={{ fontWeight: 700, fontSize: 14.5 }}>
            {viewYear} 年 {String(viewMonth + 1).padStart(2, '0')} 月
          </span>
          <button
            type="button"
            className="mi-glass-icon-btn"
            style={{ width: 32, height: 32, border: 'none' }}
            disabled={!canGoNext}
            onClick={() => {
              if (!canGoNext) return
              if (viewMonth === 11) {
                setViewYear((y) => y + 1)
                setViewMonth(0)
              } else {
                setViewMonth((m) => m + 1)
              }
            }}
          >
            <Icons.ChevronRight size={17} />
          </button>
        </div>

        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(7, 1fr)', gap: 4 }}>
          {['日', '一', '二', '三', '四', '五', '六'].map((w) => (
            <span
              key={w}
              style={{
                textAlign: 'center',
                fontSize: 11.5,
                color: 'var(--mi-text-muted)',
                padding: '3px 0',
              }}
            >
              {w}
            </span>
          ))}

          {Array.from({ length: totalCells }, (_, idx) => {
            const dayNum = idx - firstDow + 1
            if (dayNum < 1 || dayNum > daysInMonth) {
              return <div key={idx} style={{ height: 38 }} />
            }
            const dateStr = `${viewYear}-${String(viewMonth + 1).padStart(2, '0')}-${String(dayNum).padStart(2, '0')}`
            const isFuture = dateStr > todayStr
            const isSelected = dateStr === selectedDate
            const isToday = dateStr === todayStr
            const hasRecord = recordedDates.has(dateStr)

            return (
              <button
                key={dateStr}
                type="button"
                disabled={isFuture}
                onClick={() => {
                  onSelectDate(dateStr)
                  onClose()
                }}
                style={{
                  height: 38,
                  borderRadius: 10,
                  border: 'none',
                  background: isSelected
                    ? 'var(--mi-primary)'
                    : isToday
                      ? 'var(--mi-primary-soft)'
                      : 'transparent',
                  color: isSelected
                    ? '#FFFFFF'
                    : isFuture
                      ? 'var(--mi-disabled)'
                      : isToday
                        ? 'var(--mi-primary)'
                        : 'var(--mi-text)',
                  fontWeight: isSelected || isToday ? 700 : 500,
                  fontSize: 13,
                  cursor: isFuture ? 'not-allowed' : 'pointer',
                  display: 'flex',
                  flexDirection: 'column',
                  alignItems: 'center',
                  justifyContent: 'center',
                  gap: 2,
                }}
              >
                <span>{dayNum}</span>
                <span
                  style={{
                    width: 4,
                    height: 4,
                    borderRadius: '50%',
                    background:
                      !hasRecord || isFuture
                        ? 'transparent'
                        : isSelected
                          ? '#FFFFFF'
                          : 'var(--mi-primary)',
                  }}
                />
              </button>
            )
          })}
        </div>
      </div>
    </GlassDialog>
  )
}

// ==================== 10. Toast 消息通知宿主 ====================

export type ToastItem = {
  id: number
  title: string
  body?: string
  intent: 'success' | 'error' | 'info'
}

export function MiuixToastHost({ toasts }: { toasts: ToastItem[] }) {
  if (toasts.length === 0) return null
  return (
    <div className="mi-toast-stack">
      {toasts.map((t) => {
        const dotColor =
          t.intent === 'success'
            ? '#10B981'
            : t.intent === 'error'
              ? '#EF4444'
              : 'var(--mi-primary)'
        return (
          <div key={t.id} className="mi-toast">
            <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <span
                style={{
                  width: 8,
                  height: 8,
                  borderRadius: '50%',
                  background: dotColor,
                  flexShrink: 0,
                }}
              />
              <span style={{ fontWeight: 680, fontSize: 13.3 }}>{t.title}</span>
            </div>
            {t.body ? (
              <div
                style={{
                  fontSize: 12,
                  color: 'var(--mi-text-sec)',
                  marginTop: 4,
                  paddingLeft: 16,
                  lineHeight: 1.38,
                }}
              >
                {t.body}
              </div>
            ) : null}
          </div>
        )
      })}
    </div>
  )
}

export { formatDurationCompact }
