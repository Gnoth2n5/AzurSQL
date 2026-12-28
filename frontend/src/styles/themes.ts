export type BuiltInThemeId =
  | 'classic'
  | 'pure-light'
  | 'warm-paper'
  | 'night'
  | 'obsidian'
  | 'nord'
  | 'tokyo-night'

export type ResolvedThemeId = BuiltInThemeId | string
export type ThemeId = 'system' | ResolvedThemeId
export type ColorSchemeMode = 'light' | 'dark'

export interface CustomThemeFile {
  id: string
  fileName: string
  filePath: string
  rawJson: string
}

export interface AccentPreset {
  label: string
  hex: string
}

export const ACCENT_PRESETS: AccentPreset[] = [
  { label: 'Teal', hex: '#11769C' },
  { label: 'Blue', hex: '#0F6CBD' },
  { label: 'Indigo', hex: '#5B6EE1' },
  { label: 'Violet', hex: '#8B5CF6' },
  { label: 'Emerald', hex: '#1E8E5A' },
  { label: 'Amber', hex: '#B86B00' },
  { label: 'Rose', hex: '#C93B5B' },
  { label: 'Slate', hex: '#475569' }
]

export interface ThemeMonacoColors {
  keyword: string
  predefined: string
  string: string
  comment: string
  number: string
  variable: string
  lineNumber: string
  lineNumberActive: string
  lineHighlight: string
  selection: string
}

export interface ThemeDefinition {
  id: ResolvedThemeId
  name: string
  shortName: string
  mode: ColorSchemeMode
  swatches: [string, string, string] // [surface, sidebar, accent]
  vars: Record<string, string>
  monaco: ThemeMonacoColors
  isCustom?: boolean
  fileName?: string
}

export const THEME_PRESETS: ThemeDefinition[] = [
  {
    id: 'classic',
    name: 'Azur Classic',
    shortName: 'Classic',
    mode: 'light',
    swatches: ['#FFFFFF', '#1F3033', '#11769C'],
    vars: {
      '--bg-chrome': '#F0F2F5',
      '--bg-surface': '#FFFFFF',
      '--bg-subtle': '#E4E8EE',
      '--bg-selected': '#D9EDF4',
      '--bg-subbar': '#F7F9FB',
      '--border-color': '#D0D7DE',
      '--text-primary': '#1F3033',
      '--text-muted': '#5F7075',
      '--accent': '#11769C',
      '--accent-hover': '#0D5F7F',
      '--accent-btn': '#11769C',
      '--accent-btn-hover': '#0D5F7F',
      '--accent-text': '#FFFFFF',
      '--accent-lime': '#8CC63E',
      '--success': '#3E6B12',
      '--success-bg': '#EEF7E2',
      '--warning': '#945200',
      '--warning-bg': '#FFF4E0',
      '--danger': '#B52B2B',
      '--danger-bg': '#FDECEC',
      '--sb-bg': '#1F3033',
      '--sb-deep': '#172427',
      '--sb-hover': '#2A4044',
      '--sb-selected': '#11769C',
      '--sb-border': '#2E4549',
      '--sb-text': '#DAE5E8',
      '--sb-text-strong': '#FFFFFF',
      '--sb-muted': '#8CA3A8',
      '--sb-warn': '#F0C674',
      '--sb-danger': '#F28B82',
      '--env-dev-fg': '#3E6B12',
      '--env-dev-bg': '#EEF7E2',
      '--env-qas-fg': '#945200',
      '--env-qas-bg': '#FFF4E0',
      '--env-prd-fg': '#B52B2B',
      '--env-prd-bg': '#FDECEC'
    },
    monaco: {
      keyword: '11769C',
      predefined: '0D5F7F',
      string: '4D7C17',
      comment: '5C7177',
      number: '0E7A6D',
      variable: 'B86B00',
      lineNumber: '#7C9096',
      lineNumberActive: '#11769C',
      lineHighlight: '#EEF5F8',
      selection: '#CBE4EE'
    }
  },
  {
    id: 'pure-light',
    name: 'Pure Light',
    shortName: 'Light',
    mode: 'light',
    swatches: ['#FFFFFF', '#ECEEF2', '#0F6CBD'],
    vars: {
      '--bg-chrome': '#F3F4F6',
      '--bg-surface': '#FFFFFF',
      '--bg-subtle': '#E5E7EB',
      '--bg-selected': '#DBEAFE',
      '--bg-subbar': '#F9FAFB',
      '--border-color': '#D4D4D8',
      '--text-primary': '#18181B',
      '--text-muted': '#52525B',
      '--accent': '#0F6CBD',
      '--accent-hover': '#0B5394',
      '--accent-btn': '#0F6CBD',
      '--accent-btn-hover': '#0B5394',
      '--accent-text': '#FFFFFF',
      '--accent-lime': '#2E7D32',
      '--success': '#2E7D32',
      '--success-bg': '#E8F5E9',
      '--warning': '#945200',
      '--warning-bg': '#FFF4E0',
      '--danger': '#B52B2B',
      '--danger-bg': '#FDECEC',
      '--sb-bg': '#ECEEF2',
      '--sb-deep': '#E2E5EB',
      '--sb-hover': '#DCE1E9',
      '--sb-selected': '#0F6CBD',
      '--sb-border': '#CFD5DF',
      '--sb-text': '#18181B',
      '--sb-text-strong': '#09090B',
      '--sb-muted': '#52525B',
      '--sb-warn': '#945200',
      '--sb-danger': '#B52B2B',
      '--env-dev-fg': '#2E7D32',
      '--env-dev-bg': '#E8F5E9',
      '--env-qas-fg': '#945200',
      '--env-qas-bg': '#FFF4E0',
      '--env-prd-fg': '#B52B2B',
      '--env-prd-bg': '#FDECEC'
    },
    monaco: {
      keyword: '0F6CBD',
      predefined: '0B5394',
      string: '2E7D32',
      comment: '6B7280',
      number: '0E7A6D',
      variable: '945200',
      lineNumber: '#71717A',
      lineNumberActive: '#0F6CBD',
      lineHighlight: '#F4F7FA',
      selection: '#BFDBFE'
    }
  },
  {
    id: 'warm-paper',
    name: 'Warm Paper',
    shortName: 'Paper',
    mode: 'light',
    swatches: ['#FAF6EE', '#2B241D', '#9A4E1C'],
    vars: {
      '--bg-chrome': '#EFE9DC',
      '--bg-surface': '#FAF6EE',
      '--bg-subtle': '#E5DCCB',
      '--bg-selected': '#F1E1CA',
      '--bg-subbar': '#F5F0E4',
      '--border-color': '#D5C9B4',
      '--text-primary': '#2C251E',
      '--text-muted': '#6B5E50',
      '--accent': '#9A4E1C',
      '--accent-hover': '#7C3D14',
      '--accent-btn': '#9A4E1C',
      '--accent-btn-hover': '#7C3D14',
      '--accent-text': '#FFFFFF',
      '--accent-lime': '#6E8F2E',
      '--success': '#3E6B12',
      '--success-bg': '#EAF3DE',
      '--warning': '#945200',
      '--warning-bg': '#FBEFD6',
      '--danger': '#B52B2B',
      '--danger-bg': '#FCE8E6',
      '--sb-bg': '#2B241D',
      '--sb-deep': '#211B16',
      '--sb-hover': '#3B3128',
      '--sb-selected': '#9A4E1C',
      '--sb-border': '#44382E',
      '--sb-text': '#F0E7D8',
      '--sb-text-strong': '#FFFFFF',
      '--sb-muted': '#B3A390',
      '--sb-warn': '#F0C674',
      '--sb-danger': '#F28B82',
      '--env-dev-fg': '#3E6B12',
      '--env-dev-bg': '#EAF3DE',
      '--env-qas-fg': '#945200',
      '--env-qas-bg': '#FBEFD6',
      '--env-prd-fg': '#B52B2B',
      '--env-prd-bg': '#FCE8E6'
    },
    monaco: {
      keyword: '9A4E1C',
      predefined: '2B6B7F',
      string: '4B7521',
      comment: '7A6C5D',
      number: '1B6E64',
      variable: '9E4474',
      lineNumber: '#8C7E6D',
      lineNumberActive: '#9A4E1C',
      lineHighlight: '#F3ECE0',
      selection: '#E7D5B8'
    }
  },
  {
    id: 'night',
    name: 'Azur Night',
    shortName: 'Night',
    mode: 'dark',
    swatches: ['#152023', '#141F22', '#2B9AC4'],
    vars: {
      '--bg-chrome': '#1B282B',
      '--bg-surface': '#152023',
      '--bg-subtle': '#233337',
      '--bg-selected': '#1E4452',
      '--bg-subbar': '#192528',
      '--border-color': '#2E4247',
      '--text-primary': '#DCE4E7',
      '--text-muted': '#899EA4',
      '--accent': '#2B9AC4',
      '--accent-hover': '#1E7CA0',
      '--accent-btn': '#197699',
      '--accent-btn-hover': '#145F7D',
      '--accent-text': '#FFFFFF',
      '--accent-lime': '#8CC63E',
      '--success': '#8CC63E',
      '--success-bg': '#1D2E16',
      '--warning': '#E6A23C',
      '--warning-bg': '#312615',
      '--danger': '#E05A5A',
      '--danger-bg': '#341A1A',
      '--sb-bg': '#141F22',
      '--sb-deep': '#0F1719',
      '--sb-hover': '#213236',
      '--sb-selected': '#196683',
      '--sb-border': '#26393E',
      '--sb-text': '#D7E1E4',
      '--sb-text-strong': '#FFFFFF',
      '--sb-muted': '#7F969C',
      '--sb-warn': '#F0C674',
      '--sb-danger': '#F28B82',
      '--env-dev-fg': '#8CC63E',
      '--env-dev-bg': '#1D2E16',
      '--env-qas-fg': '#E6A23C',
      '--env-qas-bg': '#312615',
      '--env-prd-fg': '#F06C6C',
      '--env-prd-bg': '#341A1A'
    },
    monaco: {
      keyword: '4FB3D9',
      predefined: '86C8DF',
      string: '9ED359',
      comment: '7A959C',
      number: '72CFC0',
      variable: 'E6A23C',
      lineNumber: '#5F777E',
      lineNumberActive: '#8CC63E',
      lineHighlight: '#1F3033',
      selection: '#1E4452'
    }
  },
  {
    id: 'obsidian',
    name: 'Obsidian Dark',
    shortName: 'Obsidian',
    mode: 'dark',
    swatches: ['#141517', '#111215', '#58A6FF'],
    vars: {
      '--bg-chrome': '#1C1D21',
      '--bg-surface': '#141517',
      '--bg-subtle': '#25272D',
      '--bg-selected': '#1E3352',
      '--bg-subbar': '#18191D',
      '--border-color': '#2E3138',
      '--text-primary': '#E4E4E7',
      '--text-muted': '#94969E',
      '--accent': '#58A6FF',
      '--accent-hover': '#388BFD',
      '--accent-btn': '#1F6FEB',
      '--accent-btn-hover': '#1A5FD1',
      '--accent-text': '#FFFFFF',
      '--accent-lime': '#56D364',
      '--success': '#56D364',
      '--success-bg': '#162B1D',
      '--warning': '#E3B341',
      '--warning-bg': '#2E2514',
      '--danger': '#F85149',
      '--danger-bg': '#341A1A',
      '--sb-bg': '#111215',
      '--sb-deep': '#0C0D0F',
      '--sb-hover': '#1E2026',
      '--sb-selected': '#1F6FEB',
      '--sb-border': '#262830',
      '--sb-text': '#E0E1E6',
      '--sb-text-strong': '#FFFFFF',
      '--sb-muted': '#8E9099',
      '--sb-warn': '#E3B341',
      '--sb-danger': '#F87171',
      '--env-dev-fg': '#56D364',
      '--env-dev-bg': '#162B1D',
      '--env-qas-fg': '#E3B341',
      '--env-qas-bg': '#2E2514',
      '--env-prd-fg': '#F87171',
      '--env-prd-bg': '#341A1A'
    },
    monaco: {
      keyword: '79C0FF',
      predefined: 'A5D6FF',
      string: '7EE787',
      comment: '8B949E',
      number: '79C0FF',
      variable: 'FFA657',
      lineNumber: '#6E7681',
      lineNumberActive: '#58A6FF',
      lineHighlight: '#1C1F26',
      selection: '#264F78'
    }
  },
  {
    id: 'nord',
    name: 'Nord',
    shortName: 'Nord',
    mode: 'dark',
    swatches: ['#242933', '#1F242D', '#88C0D0'],
    vars: {
      '--bg-chrome': '#2E3440',
      '--bg-surface': '#242933',
      '--bg-subtle': '#3B4252',
      '--bg-selected': '#354A5F',
      '--bg-subbar': '#292F3B',
      '--border-color': '#434C5E',
      '--text-primary': '#ECEFF4',
      '--text-muted': '#A5B1C2',
      '--accent': '#88C0D0',
      '--accent-hover': '#6CAEC0',
      '--accent-btn': '#4C748B',
      '--accent-btn-hover': '#3E6277',
      '--accent-text': '#FFFFFF',
      '--accent-lime': '#A3BE8C',
      '--success': '#A3BE8C',
      '--success-bg': '#283529',
      '--warning': '#EBCB8B',
      '--warning-bg': '#3B3424',
      '--danger': '#E06C75',
      '--danger-bg': '#3D262B',
      '--sb-bg': '#1F242D',
      '--sb-deep': '#191D24',
      '--sb-hover': '#2E3440',
      '--sb-selected': '#4C748B',
      '--sb-border': '#343C4A',
      '--sb-text': '#E5E9F0',
      '--sb-text-strong': '#FFFFFF',
      '--sb-muted': '#9AA6B8',
      '--sb-warn': '#EBCB8B',
      '--sb-danger': '#E06C75',
      '--env-dev-fg': '#A3BE8C',
      '--env-dev-bg': '#283529',
      '--env-qas-fg': '#EBCB8B',
      '--env-qas-bg': '#3B3424',
      '--env-prd-fg': '#E06C75',
      '--env-prd-bg': '#3D262B'
    },
    monaco: {
      keyword: '81A1C1',
      predefined: '88C0D0',
      string: 'A3BE8C',
      comment: '8C9BB0',
      number: 'B48EAD',
      variable: 'EBCB8B',
      lineNumber: '#6C7A91',
      lineNumberActive: '#88C0D0',
      lineHighlight: '#2E3440',
      selection: '#3E526A'
    }
  },
  {
    id: 'tokyo-night',
    name: 'Tokyo Night',
    shortName: 'Tokyo',
    mode: 'dark',
    swatches: ['#1A1B26', '#16161E', '#7AA2F7'],
    vars: {
      '--bg-chrome': '#1F2335',
      '--bg-surface': '#1A1B26',
      '--bg-subtle': '#292E42',
      '--bg-selected': '#283457',
      '--bg-subbar': '#1D2030',
      '--border-color': '#343B58',
      '--text-primary': '#C0CAF5',
      '--text-muted': '#828BB8',
      '--accent': '#7AA2F7',
      '--accent-hover': '#5D8BF4',
      '--accent-btn': '#3D59A1',
      '--accent-btn-hover': '#324B8A',
      '--accent-text': '#FFFFFF',
      '--accent-lime': '#9ECE6A',
      '--success': '#9ECE6A',
      '--success-bg': '#212E22',
      '--warning': '#E0AF68',
      '--warning-bg': '#332B1D',
      '--danger': '#F7768E',
      '--danger-bg': '#38212C',
      '--sb-bg': '#16161E',
      '--sb-deep': '#101016',
      '--sb-hover': '#24283B',
      '--sb-selected': '#3D59A1',
      '--sb-border': '#2A2F45',
      '--sb-text': '#C0CAF5',
      '--sb-text-strong': '#FFFFFF',
      '--sb-muted': '#7E86AE',
      '--sb-warn': '#E0AF68',
      '--sb-danger': '#F7768E',
      '--env-dev-fg': '#9ECE6A',
      '--env-dev-bg': '#212E22',
      '--env-qas-fg': '#E0AF68',
      '--env-qas-bg': '#332B1D',
      '--env-prd-fg': '#F7768E',
      '--env-prd-bg': '#38212C'
    },
    monaco: {
      keyword: '7AA2F7',
      predefined: '7DCFFF',
      string: '9ECE6A',
      comment: '7B84A8',
      number: 'FF9E64',
      variable: 'E0AF68',
      lineNumber: '#5A638A',
      lineNumberActive: '#7AA2F7',
      lineHighlight: '#24283B',
      selection: '#2E3C64'
    }
  }
]

const THEME_BY_ID = new Map<string, ThemeDefinition>(
  THEME_PRESETS.map((t) => [t.id, t])
)

// Pure-TS color helpers for zero-dependency seed-to-palette derivation & WCAG AA contrast checks.
const HEX_RE = /^#[0-9a-fA-F]{6}$/

function parseHex(hex: string | undefined): [number, number, number] | null {
  if (!hex || typeof hex !== 'string') return null
  const h = hex.trim()
  if (!HEX_RE.test(h)) return null
  return [
    parseInt(h.slice(1, 3), 16),
    parseInt(h.slice(3, 5), 16),
    parseInt(h.slice(5, 7), 16)
  ]
}

function toHex(r: number, g: number, b: number): string {
  const ch = (v: number) => Math.max(0, Math.min(255, Math.round(v))).toString(16).padStart(2, '0')
  return `#${ch(r)}${ch(g)}${ch(b)}`.toUpperCase()
}

function mixHex(a: string, b: string, weightB: number): string {
  const pa = parseHex(a)
  const pb = parseHex(b)
  if (!pa || !pb) return a
  const w = Math.max(0, Math.min(1, weightB))
  return toHex(
    pa[0] * (1 - w) + pb[0] * w,
    pa[1] * (1 - w) + pb[1] * w,
    pa[2] * (1 - w) + pb[2] * w
  )
}

function relativeLuminance(hex: string): number {
  const p = parseHex(hex)
  if (!p) return 0
  const lin = (v: number) => {
    const s = v / 255
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4)
  }
  return 0.2126 * lin(p[0]) + 0.7152 * lin(p[1]) + 0.0722 * lin(p[2])
}

function contrastRatio(a: string, b: string): number {
  const la = relativeLuminance(a)
  const lb = relativeLuminance(b)
  const hi = Math.max(la, lb)
  const lo = Math.min(la, lb)
  return (hi + 0.05) / (lo + 0.05)
}

function ensureWhiteTextContrast(accentHex: string, minRatio = 4.6): { btn: string; btnHover: string } {
  let btn = accentHex.toUpperCase()
  for (let i = 0; i < 24 && contrastRatio('#FFFFFF', btn) < minRatio; i++) {
    btn = mixHex(btn, '#000000', 0.06)
  }
  const btnHover = mixHex(btn, '#000000', 0.16)
  return { btn, btnHover }
}

function ensureAccentSurfaceContrast(accentHex: string, surfaceHex: string, mode: ColorSchemeMode): string {
  let out = accentHex.toUpperCase()
  const target = mode === 'dark' ? '#FFFFFF' : '#000000'
  for (let i = 0; i < 20 && contrastRatio(out, surfaceHex) < 4.5; i++) {
    out = mixHex(out, target, 0.08)
  }
  return out
}

function stripHash(hex: string): string {
  return hex.startsWith('#') ? hex.slice(1) : hex
}

function prettifySlug(id: string): string {
  const stem = id.startsWith('custom:') ? id.slice(7) : id
  return stem
    .split(/[-_]+/)
    .filter(Boolean)
    .map((w) => w.charAt(0).toUpperCase() + w.slice(1))
    .join(' ')
}

interface CustomThemeSeedJSON {
  name?: string
  shortName?: string
  mode?: string
  extends?: string
  colors?: {
    surface?: string
    chrome?: string
    sidebar?: string
    text?: string
    accent?: string
    muted?: string
    border?: string
    selected?: string
  }
  vars?: Record<string, string>
  monaco?: Partial<ThemeMonacoColors>
}

export function compileCustomTheme(file: CustomThemeFile): ThemeDefinition | null {
  let parsed: CustomThemeSeedJSON
  try {
    parsed = JSON.parse(file.rawJson) as CustomThemeSeedJSON
  } catch {
    return null
  }
  if (!parsed || typeof parsed !== 'object') return null

  const c = parsed.colors && typeof parsed.colors === 'object' ? parsed.colors : {}
  const surfaceSeed = parseHex(c.surface) ? c.surface!.trim().toUpperCase() : ''

  let mode: ColorSchemeMode = 'dark'
  if (parsed.mode === 'light' || parsed.mode === 'dark') {
    mode = parsed.mode
  } else if (surfaceSeed) {
    mode = relativeLuminance(surfaceSeed) > 0.35 ? 'light' : 'dark'
  }

  const baseId = parsed.extends && THEME_BY_ID.has(parsed.extends)
    ? parsed.extends
    : mode === 'dark'
      ? 'night'
      : 'classic'
  const base = THEME_BY_ID.get(baseId) ?? THEME_PRESETS[0]
  const vars: Record<string, string> = { ...base.vars }
  const monaco: ThemeMonacoColors = { ...base.monaco }

  const surface = surfaceSeed || vars['--bg-surface']
  const chrome = parseHex(c.chrome) ? c.chrome!.trim().toUpperCase() : vars['--bg-chrome']
  const text = parseHex(c.text) ? c.text!.trim().toUpperCase() : vars['--text-primary']
  const muted = parseHex(c.muted) ? c.muted!.trim().toUpperCase() : mixHex(text, surface, 0.36)
  const border = parseHex(c.border)
    ? c.border!.trim().toUpperCase()
    : mixHex(surface, text, mode === 'dark' ? 0.16 : 0.18)

  vars['--bg-surface'] = surface
  vars['--bg-chrome'] = chrome
  vars['--bg-subtle'] = mixHex(chrome, text, mode === 'dark' ? 0.08 : 0.06)
  vars['--bg-subbar'] = mixHex(surface, chrome, 0.5)
  vars['--border-color'] = border
  vars['--text-primary'] = text
  vars['--text-muted'] = muted

  const sidebar = parseHex(c.sidebar) ? c.sidebar!.trim().toUpperCase() : chrome
  const sbLight = relativeLuminance(sidebar) > 0.35
  vars['--sb-bg'] = sidebar
  vars['--sb-deep'] = mixHex(sidebar, '#000000', sbLight ? 0.06 : 0.25)
  vars['--sb-hover'] = mixHex(sidebar, sbLight ? '#000000' : '#FFFFFF', 0.08)
  vars['--sb-border'] = mixHex(sidebar, sbLight ? '#000000' : '#FFFFFF', 0.14)
  vars['--sb-text'] = sbLight ? text : mixHex('#FFFFFF', sidebar, 0.12)
  vars['--sb-text-strong'] = sbLight ? '#09090B' : '#FFFFFF'
  vars['--sb-muted'] = mixHex(vars['--sb-text'], sidebar, 0.38)
  vars['--sb-warn'] = sbLight ? '#945200' : '#F0C674'
  vars['--sb-danger'] = sbLight ? '#B52B2B' : '#F28B82'

  const rawAccent = parseHex(c.accent) ? c.accent!.trim().toUpperCase() : vars['--accent']
  const readableAccent = ensureAccentSurfaceContrast(rawAccent, surface, mode)
  const { btn, btnHover } = ensureWhiteTextContrast(rawAccent)
  vars['--accent'] = readableAccent
  vars['--accent-hover'] = mixHex(readableAccent, mode === 'dark' ? '#FFFFFF' : '#000000', 0.15)
  vars['--accent-btn'] = btn
  vars['--accent-btn-hover'] = btnHover
  vars['--sb-selected'] = btn
  vars['--bg-selected'] = parseHex(c.selected)
    ? c.selected!.trim().toUpperCase()
    : mixHex(surface, rawAccent, mode === 'dark' ? 0.24 : 0.14)

  monaco.keyword = stripHash(readableAccent)
  monaco.lineNumber = muted
  monaco.lineNumberActive = readableAccent
  monaco.lineHighlight = mixHex(surface, chrome, 0.55)
  monaco.selection = vars['--bg-selected']

  if (parsed.vars && typeof parsed.vars === 'object') {
    for (const [k, v] of Object.entries(parsed.vars)) {
      if (k.startsWith('--') && typeof v === 'string' && v.trim()) {
        vars[k] = v.trim()
      }
    }
  }
  if (parsed.monaco && typeof parsed.monaco === 'object') {
    for (const [k, v] of Object.entries(parsed.monaco)) {
      if (typeof v === 'string' && v.trim()) {
        ;(monaco as unknown as Record<string, string>)[k] = v.trim()
      }
    }
  }

  const name = typeof parsed.name === 'string' && parsed.name.trim()
    ? parsed.name.trim()
    : prettifySlug(file.id)
  const shortName = typeof parsed.shortName === 'string' && parsed.shortName.trim()
    ? parsed.shortName.trim()
    : name.split(/\s+/)[0].slice(0, 10)

  return {
    id: file.id,
    name,
    shortName,
    mode,
    swatches: [vars['--bg-surface'], vars['--sb-bg'], vars['--accent']],
    vars,
    monaco,
    isCustom: true,
    fileName: file.fileName
  }
}

export function applyAccentOverride(def: ThemeDefinition, accentHex: string | undefined): ThemeDefinition {
  const clean = accentHex?.trim().toUpperCase() || ''
  if (!clean || !parseHex(clean)) return def
  const surface = def.vars['--bg-surface']
  const readableAccent = ensureAccentSurfaceContrast(clean, surface, def.mode)
  const { btn, btnHover } = ensureWhiteTextContrast(clean)
  const selected = mixHex(surface, clean, def.mode === 'dark' ? 0.24 : 0.14)
  return {
    ...def,
    swatches: [def.swatches[0], def.swatches[1], readableAccent],
    vars: {
      ...def.vars,
      '--accent': readableAccent,
      '--accent-hover': mixHex(readableAccent, def.mode === 'dark' ? '#FFFFFF' : '#000000', 0.15),
      '--accent-btn': btn,
      '--accent-btn-hover': btnHover,
      '--bg-selected': selected,
      '--sb-selected': btn
    },
    monaco: {
      ...def.monaco,
      keyword: stripHash(readableAccent),
      lineNumberActive: readableAccent,
      selection: selected
    }
  }
}

export function serializeThemeToJson(def: ThemeDefinition): string {
  return JSON.stringify(
    {
      name: `${def.name} Custom`,
      mode: def.mode,
      colors: {
        surface: def.vars['--bg-surface'],
        chrome: def.vars['--bg-chrome'],
        sidebar: def.vars['--sb-bg'],
        text: def.vars['--text-primary'],
        accent: def.vars['--accent']
      }
    },
    null,
    2
  ) + '\n'
}

export function isValidThemeId(id: string): id is ThemeId {
  return id === 'system' || THEME_BY_ID.has(id) || /^custom:[a-z0-9_-]{1,64}$/.test(id)
}

export function resolveTheme(
  themeId: string | undefined,
  systemPrefersDark: boolean,
  customThemes: ThemeDefinition[] = [],
  accentOverride = ''
): ThemeDefinition {
  let base: ThemeDefinition | undefined
  if (themeId === 'system') {
    base = THEME_BY_ID.get(systemPrefersDark ? 'night' : 'classic')
  } else if (themeId) {
    base = THEME_BY_ID.get(themeId) ?? customThemes.find((t) => t.id === themeId)
  }
  return applyAccentOverride(base ?? THEME_PRESETS[0], accentOverride)
}

export function applyThemeToDocument(def: ThemeDefinition): void {
  const el = document.documentElement
  el.setAttribute('data-theme', def.id)
  el.setAttribute('data-color-scheme', def.mode)
  el.style.colorScheme = def.mode
  for (const [k, v] of Object.entries(def.vars)) {
    el.style.setProperty(k, v)
  }
}

export function buildPluginThemePayload(def: ThemeDefinition) {
  return {
    type: 'azur:theme',
    theme: def.id,
    mode: def.mode,
    vars: {
      bgChrome: def.vars['--bg-chrome'],
      bgSurface: def.vars['--bg-surface'],
      bgSubtle: def.vars['--bg-subtle'],
      bgHover: def.vars['--bg-subbar'],
      bgSelected: def.vars['--bg-selected'],
      border: def.vars['--border-color'],
      text: def.vars['--text-primary'],
      muted: def.vars['--text-muted'],
      accent: def.vars['--accent'],
      accentHover: def.vars['--accent-hover'],
      accentBtn: def.vars['--accent-btn'],
      accentBtnHover: def.vars['--accent-btn-hover'],
      accentLime: def.vars['--accent-lime'],
      danger: def.vars['--danger'],
      dangerBg: def.vars['--danger-bg'],
      ok: def.vars['--success']
    }
  }
}
