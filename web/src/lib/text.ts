import { AFTERNOON_STARTS_AT_HOUR, EVENING_STARTS_AT_HOUR, LATE_AFTERNOON_STARTS_AT_HOUR, MAX_INITIALS } from './constants'

/** Joins class names, skipping falsy values. */
export function cx(...classes: Array<string | false | null | undefined>): string {
  return classes.filter(Boolean).join(' ')
}

/** "Rina Pratiwi" → "RP"; "Dinas Kominfo Jambi" → "DK". */
export function initials(name: string): string {
  return name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, MAX_INITIALS)
    .map((word) => word[0]?.toUpperCase() ?? '')
    .join('')
}

/** Length in characters as the API counts them (code points, so an emoji is one). */
export function runeLength(text: string): number {
  return [...text].length
}

export function firstName(name: string): string {
  return name.trim().split(/\s+/)[0] ?? name
}

export type DayPart = 'morning' | 'afternoon' | 'lateAfternoon' | 'evening'

export function dayPart(date: Date): DayPart {
  const hour = date.getHours()
  if (hour < AFTERNOON_STARTS_AT_HOUR) return 'morning'
  if (hour < LATE_AFTERNOON_STARTS_AT_HOUR) return 'afternoon'
  if (hour < EVENING_STARTS_AT_HOUR) return 'lateAfternoon'
  return 'evening'
}

/**
 * Only allow same-site paths as post-login redirects (no open redirects). Browsers read a
 * backslash as a slash, so "/\evil.example" would be another site.
 */
export function safeRedirect(target: unknown): string | undefined {
  if (typeof target !== 'string' || !target.startsWith('/') || target.startsWith('//') || target.includes('\\')) return undefined
  return target
}
