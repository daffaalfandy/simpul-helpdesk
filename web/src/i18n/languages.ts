import type { components } from '../api/schema.gen'

/** The languages people can read SimDesk in (owner, 29 Dec). */
export type Language = components['schemas']['Language']

export const LANGUAGES: readonly Language[] = ['id', 'en']

/** Shown until the browser or the API says otherwise; the API gives new organizations the same one. */
export const DEFAULT_LANGUAGE: Language = 'id'

export function isLanguage(value: unknown): value is Language {
  return LANGUAGES.includes(value as Language)
}

/** The language last used in this browser, so the pages before sign-in open in it. */
const STORAGE_KEY = 'simdesk.language'
/** Set when someone picks a language before signing in: their account takes it over once they do. */
const PICKED_KEY = 'simdesk.language.picked'

function read(storage: () => Storage, key: string): Language | null {
  try {
    const value = storage().getItem(key)
    return isLanguage(value) ? value : null
  } catch {
    return null
  }
}

function write(storage: () => Storage, key: string, language: Language | null): void {
  try {
    if (language) storage().setItem(key, language)
    else storage().removeItem(key)
  } catch {
    // Storage blocked: the choice still holds for this page's life.
  }
}

const local = () => window.localStorage
const session = () => window.sessionStorage

export const storedLanguage = () => read(local, STORAGE_KEY)
export const storeLanguage = (language: Language | null) => write(local, STORAGE_KEY, language)
export const pickedLanguage = () => read(session, PICKED_KEY)
export const setPickedLanguage = (language: Language | null) => write(session, PICKED_KEY, language)
