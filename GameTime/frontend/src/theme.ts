import React from 'react'
import { DesktopThemeConfig } from './api'
import { hexToRgba } from './util'

export const DEFAULT_THEME_CONFIG: DesktopThemeConfig = {
  theme_mode: 'system',
  monet_enabled: true,
  key_color: '#3482FF',
  pure_black_dark: false,
  enable_blur: true,
  page_scale: 1.0,
  nav_style: 'glass_rail',
  show_system_overview: false,
}

function parseRgb(hex: string): [number, number, number] {
  const clean = (hex || '#3482FF').replace('#', '').trim()
  if (clean.length !== 6) return [52, 130, 255]
  const r = parseInt(clean.slice(0, 2), 16)
  const g = parseInt(clean.slice(2, 4), 16)
  const b = parseInt(clean.slice(4, 6), 16)
  if ([r, g, b].some((n) => Number.isNaN(n))) return [52, 130, 255]
  return [r, g, b]
}

function mixRgb(
  base: [number, number, number],
  tint: [number, number, number],
  ratio: number,
): string {
  const r = Math.round(base[0] * (1 - ratio) + tint[0] * ratio)
  const g = Math.round(base[1] * (1 - ratio) + tint[1] * ratio)
  const b = Math.round(base[2] * (1 - ratio) + tint[2] * ratio)
  return `rgb(${r}, ${g}, ${b})`
}

export function computeThemeCssVars(
  theme: DesktopThemeConfig,
  effectiveDark: boolean,
): React.CSSProperties {
  const keyHex = theme.monet_enabled && theme.key_color ? theme.key_color : '#3482FF'
  const keyRgb = parseRgb(keyHex)
  const monet = theme.monet_enabled

  const bgBase: [number, number, number] = effectiveDark
    ? theme.pure_black_dark
      ? [0, 0, 0]
      : [15, 17, 22]
    : [244, 245, 249]

  const cardBase: [number, number, number] = effectiveDark
    ? theme.pure_black_dark
      ? [12, 13, 16]
      : [24, 27, 34]
    : [255, 255, 255]

  const secBase: [number, number, number] = effectiveDark
    ? theme.pure_black_dark
      ? [22, 24, 30]
      : [35, 39, 49]
    : [236, 239, 246]

  const bg = monet && !theme.pure_black_dark ? mixRgb(bgBase, keyRgb, effectiveDark ? 0.045 : 0.03) : mixRgb(bgBase, keyRgb, 0)
  const surface = monet && !theme.pure_black_dark ? mixRgb(cardBase, keyRgb, effectiveDark ? 0.05 : 0.012) : mixRgb(cardBase, keyRgb, 0)
  const secondaryContainer = monet ? mixRgb(secBase, keyRgb, effectiveDark ? 0.09 : 0.055) : mixRgb(secBase, keyRgb, 0)

  const glassBg = effectiveDark
    ? theme.pure_black_dark
      ? 'rgba(12, 13, 17, 0.74)'
      : 'rgba(24, 27, 35, 0.72)'
    : 'rgba(255, 255, 255, 0.74)'

  const popupGlassBg = effectiveDark
    ? theme.pure_black_dark
      ? 'rgba(18, 20, 26, 0.86)'
      : 'rgba(28, 32, 42, 0.86)'
    : 'rgba(252, 253, 255, 0.88)'

  return {
    '--mi-primary': keyHex,
    '--mi-primary-soft': hexToRgba(keyHex, effectiveDark ? 0.18 : 0.13),
    '--mi-primary-medium': hexToRgba(keyHex, effectiveDark ? 0.28 : 0.2),
    '--mi-primary-border': hexToRgba(keyHex, effectiveDark ? 0.42 : 0.32),
    '--mi-bg': bg,
    '--mi-surface': surface,
    '--mi-secondary': secondaryContainer,
    '--mi-secondary-hover': effectiveDark ? 'rgba(255,255,255,0.08)' : 'rgba(15,23,42,0.065)',
    '--mi-glass-bg': theme.enable_blur ? glassBg : surface,
    '--mi-popup-bg': theme.enable_blur ? popupGlassBg : surface,
    '--mi-blur': theme.enable_blur ? 'blur(24px) saturate(175%)' : 'none',
    '--mi-border': effectiveDark ? 'rgba(255, 255, 255, 0.075)' : 'rgba(15, 23, 42, 0.065)',
    '--mi-glass-border': effectiveDark ? 'rgba(255, 255, 255, 0.11)' : 'rgba(255, 255, 255, 0.75)',
    '--mi-divider': effectiveDark ? 'rgba(255, 255, 255, 0.07)' : 'rgba(15, 23, 42, 0.06)',
    '--mi-text': effectiveDark ? '#F3F5F9' : '#14171F',
    '--mi-text-sec': effectiveDark ? '#B7BECB' : '#4A5262',
    '--mi-text-muted': effectiveDark ? '#7E8798' : '#7B8496',
    '--mi-disabled': effectiveDark ? 'rgba(255,255,255,0.26)' : 'rgba(15,23,42,0.26)',
    '--mi-shadow-card': effectiveDark
      ? '0 4px 20px rgba(0, 0, 0, 0.24)'
      : '0 2px 14px rgba(15, 23, 42, 0.035)',
    '--mi-shadow-popup': effectiveDark
      ? '0 18px 48px rgba(0, 0, 0, 0.55)'
      : '0 16px 42px rgba(15, 23, 42, 0.14)',
    '--mi-status-ok-bg': monet
      ? hexToRgba(keyHex, effectiveDark ? 0.2 : 0.13)
      : effectiveDark
        ? '#1A3825'
        : '#DFFAE4',
    '--mi-status-ok-fg': monet
      ? effectiveDark
        ? '#EEF4FF'
        : '#13284C'
      : effectiveDark
        ? '#D1FAE5'
        : '#144326',
    '--mi-status-ok-pill-bg': monet
      ? hexToRgba(keyHex, effectiveDark ? 0.3 : 0.18)
      : effectiveDark
        ? '#2D593A'
        : '#B8E8C5',
    '--mi-status-ok-pill-fg': monet
      ? effectiveDark
        ? '#FFFFFF'
        : keyHex
      : effectiveDark
        ? '#B8E8C5'
        : '#164A29',
    '--mi-status-warn-bg': effectiveDark ? '#3D2C14' : '#FEF3C7',
    '--mi-status-warn-fg': effectiveDark ? '#FDE68A' : '#78350F',
    '--mi-status-err-bg': effectiveDark ? '#3E1C1C' : '#FEE2E2',
    '--mi-status-err-fg': effectiveDark ? '#FECACA' : '#7F1D1D',
  } as React.CSSProperties
}
