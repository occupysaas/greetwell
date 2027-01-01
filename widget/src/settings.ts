// Canonical window.greetwellSettings parser plus opt-in sanitized
// window.intercomSettings compatibility adapter (see W1 design spec).

import { normalizeLocale, SUPPORTED_LOCALES, type LocaleCode } from './i18n'

export type WidgetPosition = 'left' | 'right'

export interface PublicWidgetConfig {
  enabled: boolean
  accent_color: string
  background_color: string
  position: WidgetPosition
  horizontal_padding: number
  vertical_padding: number
  title: string
  greeting: string
  default_language: LocaleCode
  languages: LocaleCode[]
  intercom_compat: boolean
  rtl_languages?: string[]
}

export interface ResolvedWidgetSettings {
  enabled: boolean
  userJwt?: string | (() => string | Promise<string>)
  baseUrl: string
  appId: string
  accentColor: string
  backgroundColor: string
  position: WidgetPosition
  horizontalPadding: number
  verticalPadding: number
  title: string
  greeting: string
  defaultLanguage: LocaleCode
  languages: LocaleCode[]
  languageOverride: LocaleCode | null
  customLauncherSelector: string
  hideDefaultLauncher: boolean
  intercomCompat: boolean
}

const HEX_RE = /^#[0-9a-fA-F]{6}$/
const APP_ID_RE = /^[A-Za-z0-9_-]{1,64}$/
// Safe CSS selector characters only; rejects control chars, braces, semicolons, and script syntax.
const SAFE_SELECTOR_RE = /^[#.\[\]a-zA-Z0-9_="' :-]{1,120}$/

export function sanitizeHex(raw: unknown, fallback: string): string {
  if (typeof raw !== 'string') return fallback
  const v = raw.trim().toLowerCase()
  return HEX_RE.test(v) ? v : fallback
}

export function sanitizePosition(raw: unknown, fallback: WidgetPosition): WidgetPosition {
  if (typeof raw !== 'string') return fallback
  const v = raw.trim().toLowerCase()
  return v === 'left' || v === 'right' ? v : fallback
}

export function sanitizePadding(raw: unknown, fallback: number): number {
  if (typeof raw !== 'number' || !Number.isFinite(raw)) return fallback
  return Math.max(0, Math.min(200, Math.round(raw)))
}

export function sanitizeText(raw: unknown, maxLen: number, fallback: string): string {
  if (typeof raw !== 'string') return fallback
  // Strip C0/C1 control characters and Unicode bidi overrides.
  const clean = raw
    .replace(/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f\u202a-\u202e\u2066-\u2069]/g, '')
    .trim()
    .slice(0, maxLen)
  return clean || fallback
}

export function sanitizeSelector(raw: unknown): string {
  if (typeof raw !== 'string') return ''
  const clean = raw.trim()
  if (!SAFE_SELECTOR_RE.test(clean)) return ''
  if (clean.includes('javascript:') || clean.includes('expression(')) return ''
  return clean
}

export function sanitizeBaseUrl(raw: unknown): string {
  if (typeof raw !== 'string') return ''
  const clean = raw.trim().replace(/\/+$/, '')
  try {
    const u = new URL(clean)
    if (u.protocol !== 'https:' && u.protocol !== 'http:') return ''
    return u.origin
  } catch {
    return ''
  }
}

export function sanitizeAppId(raw: unknown): string {
  if (typeof raw !== 'string') return ''
  const clean = raw.trim()
  return APP_ID_RE.test(clean) ? clean : ''
}

export function asRecord(v: unknown): Record<string, unknown> {
  return v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {}
}

function cleanLanguages(raw: unknown): LocaleCode[] {
  if (!Array.isArray(raw)) return [...SUPPORTED_LOCALES]
  const out: LocaleCode[] = []
  for (const item of raw) {
    const norm = normalizeLocale(item, SUPPORTED_LOCALES)
    if (norm && !out.includes(norm)) out.push(norm)
  }
  return out.length > 0 ? out : ['en']
}

export const DEFAULT_PUBLIC_CONFIG: PublicWidgetConfig = {
  enabled: true,
  accent_color: '#1a56db',
  background_color: '#ffffff',
  position: 'right',
  horizontal_padding: 20,
  vertical_padding: 20,
  title: 'Support',
  greeting: 'Hi! How can we help?',
  default_language: 'en',
  languages: [...SUPPORTED_LOCALES],
  intercom_compat: false,
  rtl_languages: ['he'],
}

/**
 * Merges server public config with window.greetwellSettings and (strictly when
 * opted-in) the supported keys of window.intercomSettings.
 */
export function resolveSettings(opts: {
  server: Partial<PublicWidgetConfig> | null | undefined
  greetwellSettings?: unknown
  intercomSettings?: unknown
  scriptBaseUrl?: string
  scriptCompat?: string
}): ResolvedWidgetSettings {
  const srv = opts.server ?? {}
  const gw = asRecord(opts.greetwellSettings)
  const languages = cleanLanguages(srv.languages)
  const defaultLanguage = normalizeLocale(srv.default_language, languages) ?? languages[0]!

  const intercomCompat =
    srv.intercom_compat === true ||
    gw.compat === 'intercom' ||
    opts.scriptCompat === 'intercom'

  const ic = intercomCompat ? asRecord(opts.intercomSettings) : {}

  // Precedence: canonical greetwellSettings > opt-in intercomSettings > server defaults.
  const baseUrl =
    sanitizeBaseUrl(gw.baseUrl) ||
    sanitizeBaseUrl(opts.scriptBaseUrl) ||
    ''

  const jwt = 'userJwt' in gw ? gw.userJwt : ic.intercom_user_jwt
  // A malformed token must not turn a signed-in user into a visitor.
  const userJwt = typeof jwt === 'function' ? jwt as () => string | Promise<string>
    : jwt == null ? undefined : typeof jwt === 'string' ? jwt : ''
  const appId = sanitizeAppId(gw.appId ?? ic.app_id)
  const position = sanitizePosition(
    gw.position ?? ic.alignment,
    sanitizePosition(srv.position, 'right'),
  )
  const horizontalPadding = sanitizePadding(
    gw.horizontalPadding ?? ic.horizontal_padding,
    sanitizePadding(srv.horizontal_padding, 20),
  )
  const verticalPadding = sanitizePadding(
    gw.verticalPadding ?? ic.vertical_padding,
    sanitizePadding(srv.vertical_padding, 20),
  )
  const accentColor = sanitizeHex(gw.accentColor, sanitizeHex(srv.accent_color, '#1a56db'))
  const backgroundColor = sanitizeHex(gw.backgroundColor, sanitizeHex(srv.background_color, '#ffffff'))
  const title = sanitizeText(gw.title, 80, sanitizeText(srv.title, 80, 'Support'))
  // Administrators can leave the greeting empty.
  const serverGreeting = typeof srv.greeting === 'string' ? sanitizeText(srv.greeting, 300, '') : 'Hi! How can we help?'
  const greeting = sanitizeText(gw.greeting, 300, serverGreeting)
  const customLauncherSelector = sanitizeSelector(
    gw.customLauncherSelector ?? ic.custom_launcher_selector,
  )
  const hideDefaultLauncher =
    typeof gw.hideDefaultLauncher === 'boolean'
      ? gw.hideDefaultLauncher
      : typeof ic.hide_default_launcher === 'boolean'
        ? ic.hide_default_launcher
        : false

  const languageOverride =
    normalizeLocale(gw.language, languages) ??
    normalizeLocale(ic.language_override, languages) ??
    null

  return {
    enabled: srv.enabled !== false,
    baseUrl,
    userJwt,
    appId,
    accentColor,
    backgroundColor,
    position,
    horizontalPadding,
    verticalPadding,
    title,
    greeting,
    defaultLanguage,
    languages,
    languageOverride,
    customLauncherSelector,
    hideDefaultLauncher,
    intercomCompat,
  }
}

/**
 * Picks a WCAG AA compliant foreground color (#ffffff or #111827) for any hex
 * background color using relative luminance (WCAG 2.1).
 */
export function contrastInk(hex: string): '#ffffff' | '#111827' {
  const clean = sanitizeHex(hex, '#1a56db').slice(1)
  const rgb = [0, 2, 4].map((i) => {
    const c = parseInt(clean.slice(i, i + 2), 16) / 255
    return c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4)
  })
  const lum = 0.2126 * rgb[0]! + 0.7152 * rgb[1]! + 0.0722 * rgb[2]!
  const whiteRatio = 1.05 / (lum + 0.05)
  const darkRatio = (lum + 0.05) / (0.00856 + 0.05)
  return whiteRatio >= darkRatio ? '#ffffff' : '#111827'
}

export function mutedInk(hex: string): string {
  return contrastInk(hex) === '#ffffff' ? '#d1d5db' : '#4b5563'
}

export function borderInk(hex: string): string {
  return contrastInk(hex) === '#ffffff' ? 'rgba(255,255,255,0.18)' : 'rgba(17,24,39,0.14)'
}

export function cardSurface(hex: string): string {
  return contrastInk(hex) === '#ffffff' ? 'rgba(255,255,255,0.08)' : 'rgba(17,24,39,0.04)'
}
