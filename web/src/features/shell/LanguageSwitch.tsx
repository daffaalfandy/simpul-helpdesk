import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ToggleButton, ToggleButtonGroup } from 'react-aria-components'

import { meQueryOptions, useSetLanguage } from '../../api/queries'
import { applyLanguage, currentLanguage } from '../../i18n'
import { isLanguage, LANGUAGES, setPickedLanguage } from '../../i18n/languages'

/**
 * The language on the pages around sign-in: both names side by side, each in its own language, so
 * people find theirs whatever the page is in. Signed out, the choice waits in the browser and goes
 * to the account once they sign in.
 */
export function LanguageSwitch() {
  const { t } = useTranslation()
  // Only what the page already knows: these pages don't all ask who is signed in.
  const { data: me } = useQuery({ ...meQueryOptions, enabled: false })
  const save = useSetLanguage()
  const change = (keys: Set<React.Key>) => {
    const [language] = keys
    if (!isLanguage(language)) return
    if (me) {
      save.mutate(language)
      return
    }
    setPickedLanguage(language)
    applyLanguage(language)
  }
  return (
    <ToggleButtonGroup
      aria-label={t('language.label')}
      selectionMode="single"
      disallowEmptySelection
      selectedKeys={[currentLanguage()]}
      onSelectionChange={change}
      className="flex justify-center gap-1"
    >
      {LANGUAGES.map((language) => (
        <ToggleButton
          key={language}
          id={language}
          className={
            'min-h-(--control-h-md) cursor-pointer rounded-md px-3 text-sm font-semibold text-muted underline-offset-4 outline-none ' +
            'data-hovered:text-ink data-pressed:bg-tint data-selected:font-bold data-selected:text-ink data-selected:underline ' +
            'data-focus-visible:shadow-(--focus-ring)'
          }
        >
          <span lang={language}>{t(`language.names.${language}`)}</span>
        </ToggleButton>
      ))}
    </ToggleButtonGroup>
  )
}
