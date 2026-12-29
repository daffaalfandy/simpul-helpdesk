import { currentLanguage } from './index'
import type { Language } from './languages'

/**
 * Locale for dates, times and numbers per language. en-GB gives day-first dates and a 24-hour
 * clock, which is what people in Indonesia expect in English too.
 */
const LOCALES: Record<Language, string> = { en: 'en-GB', id: 'id-ID' }

export function currentLocale(): string {
  return LOCALES[currentLanguage()]
}

/** The locale of a language, for React Aria's I18nProvider. */
export function localeOf(language: Language): string {
  return LOCALES[language]
}

/** Builds a formatter once per locale and options: making one is slow, and the language can change. */
function perLocale<Options extends object, Format>(make: (locale: string, options: Options) => Format) {
  const made = new Map<string, Format>()
  return (options: Options): Format => {
    const locale = currentLocale()
    const key = locale + JSON.stringify(options)
    let format = made.get(key)
    if (!format) {
      format = make(locale, options)
      made.set(key, format)
    }
    return format
  }
}

/** Date and time formats in the current language. Call it when formatting, never at import. */
export const dateFormat = perLocale((locale, options: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat(locale, options))

/** Number formats in the current language. */
export const numberFormat = perLocale((locale, options: Intl.NumberFormatOptions) => new Intl.NumberFormat(locale, options))

const listFormat = perLocale((locale, options: Intl.ListFormatOptions) => new Intl.ListFormat(locale, options))

/** "Email, e-Office and Website" in the current language. */
export function formatList(items: readonly string[]): string {
  return listFormat({ style: 'long', type: 'conjunction' }).format(items)
}
