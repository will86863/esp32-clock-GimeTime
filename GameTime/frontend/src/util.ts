// 时长格式化、日期工具与手机端同款配色板

export const DISPLAY_MAX = 16

export const CATEGORY_COLOR_PALETTE = [
  '#3482FF',
  '#22C55E',
  '#F59E0B',
  '#EC4899',
  '#8B5CF6',
  '#06B6D4',
  '#EF4444',
  '#64748B',
]

export const KEY_COLOR_OPTIONS: { label: string; hex: string }[] = [
  { label: 'Miuix 默认蓝', hex: '#3482FF' },
  { label: '小米蓝', hex: '#2196F3' },
  { label: '靛青', hex: '#3F51B5' },
  { label: '青蓝', hex: '#00BCD4' },
  { label: '水鸭青', hex: '#009688' },
  { label: '翠绿', hex: '#4FAF50' },
  { label: '樱花粉', hex: '#FF8A9A' },
  { label: '玫粉', hex: '#E91E63' },
  { label: '绯红', hex: '#F44336' },
  { label: '紫罗兰', hex: '#9C27B0' },
  { label: '深紫', hex: '#673AB7' },
  { label: '琥珀黄', hex: '#F59E0B' },
  { label: '暖橙', hex: '#FF7A00' },
  { label: '蓝灰', hex: '#607D8F' },
]

export function fmtHMS(sec: number): string {
  const s = Math.max(0, Math.floor(sec || 0))
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const ss = s % 60
  return `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}:${String(ss).padStart(2, '0')}`
}

export function formatDuration(sec: number): string {
  const s = Math.max(0, Math.floor(sec || 0))
  if (s <= 0) return '0分'
  if (s < 60) return `${s}秒`
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  if (h > 0) return m > 0 ? `${h}小时${m}分` : `${h}小时`
  return `${m}分钟`
}

export function formatDurationCompact(sec: number): string {
  const s = Math.max(0, Math.floor(sec || 0))
  if (s <= 0) return '0m'
  if (s < 60) return `${s}s`
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  if (h > 0) return m > 0 ? `${h}h ${m}m` : `${h}h`
  return `${m}m`
}

export const fmtHuman = formatDuration

export function fmtClock(unixSec: number): string {
  if (!unixSec) return '—'
  const d = new Date(unixSec * 1000)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}

export function fmtClockHM(unixSec: number): string {
  if (!unixSec) return ''
  const d = new Date(unixSec * 1000)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${p(d.getHours())}:${p(d.getMinutes())}`
}

export function formatLastUsedClock(tsMs: number): string {
  if (!tsMs || tsMs <= 0) return ''
  const ms = tsMs < 10_000_000_000 ? tsMs * 1000 : tsMs
  const d = new Date(ms)
  if (Number.isNaN(d.getTime())) return ''
  const p = (n: number) => String(n).padStart(2, '0')
  return `${p(d.getHours())}:${p(d.getMinutes())}`
}

export function formatShortMonthDay(dateStr: string): string {
  if (!dateStr) return ''
  return dateStr.length >= 10 ? dateStr.slice(5) : dateStr
}

export function todayDateString(): string {
  const d = new Date()
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`
}

export function stepDateString(dateStr: string, deltaDays: number): string {
  const parts = (dateStr || '').split('-').map((x) => parseInt(x, 10))
  if (parts.length !== 3 || parts.some((n) => Number.isNaN(n))) return dateStr
  const d = new Date(parts[0], parts[1] - 1, parts[2])
  d.setDate(d.getDate() + deltaDays)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`
}

export function formatSyncAgo(unixSec: number): string {
  if (!unixSec || unixSec <= 0) return '尚未同步'
  const sec = unixSec > 10_000_000_000 ? Math.floor(unixSec / 1000) : unixSec
  const diff = Math.max(0, Math.floor(Date.now() / 1000) - sec)
  if (diff < 8) return '刚刚同步'
  if (diff < 60) return `${diff}秒前`
  if (diff < 3600) return `${Math.floor(diff / 60)}分钟前`
  const d = new Date(sec * 1000)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}

export function checkDisplay(s: string): string {
  const v = (s || '').trim()
  if (!v) return '显示名不能为空'
  for (const ch of v) {
    if (ch.codePointAt(0)! > 127) return '只能使用英文/数字/符号（OLED 字库为 ASCII）'
  }
  if (v.length > DISPLAY_MAX) return `最多 ${DISPLAY_MAX} 个字符，当前 ${v.length} 个`
  return ''
}

export function hexToRgba(hex: string, alpha: number): string {
  const clean = (hex || '#3482FF').replace('#', '').trim()
  if (clean.length !== 6) return `rgba(52, 130, 255, ${alpha})`
  const r = parseInt(clean.slice(0, 2), 16)
  const g = parseInt(clean.slice(2, 4), 16)
  const b = parseInt(clean.slice(4, 6), 16)
  if ([r, g, b].some((n) => Number.isNaN(n))) return `rgba(52, 130, 255, ${alpha})`
  return `rgba(${r}, ${g}, ${b}, ${alpha})`
}
