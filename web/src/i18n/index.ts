import i18n from 'i18next'
import { initReactI18next } from 'react-i18next'

import en from './en.json'
import id from './id.json'
import { DEFAULT_LANGUAGE, isLanguage, storedLanguage, storeLanguage, type Language } from './languages'

export const DEFAULT_NAMESPACE = 'translation'

export const resources = { en: { [DEFAULT_NAMESPACE]: en }, id: { [DEFAULT_NAMESPACE]: id } } as const

void i18n.use(initReactI18next).init({
  resources,
  lng: storedLanguage() ?? DEFAULT_LANGUAGE,
  fallbackLng: 'en' satisfies Language,
  defaultNS: DEFAULT_NAMESPACE,
  interpolation: { escapeValue: false }, // React already escapes
})

/** The language on screen. */
export function currentLanguage(): Language {
  return isLanguage(i18n.language) ? i18n.language : DEFAULT_LANGUAGE
}

const markDocument = () => {
  document.documentElement.lang = currentLanguage()
}
markDocument()
i18n.on('languageChanged', markDocument)

/** Shows the app in a language and remembers it for this browser. Everything on screen follows. */
export function applyLanguage(language: Language): void {
  storeLanguage(language)
  if (currentLanguage() !== language) void i18n.changeLanguage(language)
}

export default i18n
