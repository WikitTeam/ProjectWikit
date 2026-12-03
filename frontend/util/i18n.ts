import zhHans from '../locales/zh-hans.json'
import en from '../locales/en.json'

type Catalog = Record<string, string>

const catalogs: Record<string, Catalog> = {
  'zh-hans': zhHans,
  en: en,
}

const FALLBACK = 'zh-hans'

let current = FALLBACK

export function setLanguage(lang: string) {
  current = lang in catalogs ? lang : FALLBACK
}

export function language(): string {
  return current
}

export function t(key: string, vars?: Record<string, string | number>): string {
  const text = catalogs[current]?.[key] ?? catalogs.en[key] ?? catalogs[FALLBACK][key] ?? key
  if (!vars) {
    return text
  }
  return text.replace(/\{(\w+)\}/g, (whole, name) => (name in vars ? String(vars[name]) : whole))
}
