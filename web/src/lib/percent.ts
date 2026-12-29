import { numberFormat } from '../i18n/locale'

/** "95.3", "100" ("95,3" in Indonesian): one decimal at most, as in the Excel file. */
export function formatPercent(value: number): string {
  return numberFormat({ maximumFractionDigits: 1 }).format(value)
}
