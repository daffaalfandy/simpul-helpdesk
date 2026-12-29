import { useNavigate } from '@tanstack/react-router'
import { Check, ChevronDown, KeyRound, LogOut } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button, Header, Menu, MenuItem, MenuSection, MenuTrigger, Popover, Separator } from 'react-aria-components'

import type { Me } from '../../api/client'
import { useLogout, useSetLanguage } from '../../api/queries'
import { Avatar } from '../../components/Avatar'
import { currentLanguage } from '../../i18n'
import { isLanguage, LANGUAGES } from '../../i18n/languages'
import { paths } from '../../lib/constants'
import { can } from '../../lib/roles'
import { cx } from '../../lib/text'

const SIGN_OUT_ACTION = 'sign-out'
const MCP_ACCESS_ACTION = 'mcp-access'

const itemClasses =
  'flex min-h-(--control-h-md) cursor-pointer items-center gap-2.5 rounded-md px-3 text-base font-semibold text-ink outline-none data-focused:bg-primary-tint'

/** User chip with an account menu: language, MCP access for staff working in an organization, and sign out. */
export function UserMenu({ me }: { me: Me }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const logout = useLogout()
  const setLanguage = useSetLanguage()
  const role = me.role ? t(`roles.${me.role}`) : t('roles.none')
  const roleLine = me.jobTitle ? t('roleWithTitle', { role, title: me.jobTitle }) : role

  const staff = me.role !== null && can.useAgentApp(me.role)

  const onAction = (key: React.Key) => {
    if (key === MCP_ACCESS_ACTION) {
      void navigate({ to: paths.mcpAccess })
      return
    }
    if (key !== SIGN_OUT_ACTION) return
    logout.mutate(undefined, { onSettled: () => void navigate({ to: paths.login }) })
  }

  return (
    <MenuTrigger>
      <Button
        aria-label={t('nav.account', { name: me.name })}
        className="flex min-h-(--control-h-md) cursor-pointer items-center gap-2.5 rounded-lg px-2 text-left data-hovered:bg-surface-subtle"
      >
        <Avatar name={me.name} seed={me.id} />
        <span className="flex flex-col text-sm">
          <span className="font-bold text-ink">{me.name}</span>
          <span className="text-muted">{roleLine}</span>
        </span>
        <ChevronDown aria-hidden="true" className="size-(--icon-md) text-muted" />
      </Button>
      <Popover
        placement="bottom end"
        className="min-w-48 rounded-xl border border-border bg-surface p-1.5 shadow-popover outline-none"
      >
        <Menu onAction={onAction} className="outline-none">
          <MenuSection
            selectionMode="single"
            disallowEmptySelection
            selectedKeys={[currentLanguage()]}
            onSelectionChange={(keys) => {
              const [language] = keys === 'all' ? [] : keys
              if (isLanguage(language) && language !== currentLanguage()) setLanguage.mutate(language)
            }}
          >
            <Header className="px-3 pt-1.5 pb-1 text-xs font-bold text-muted">{t('language.label')}</Header>
            {LANGUAGES.map((language) => (
              <MenuItem key={language} id={language} textValue={t(`language.names.${language}`)} className={itemClasses}>
                {({ isSelected }) => (
                  <>
                    <Check aria-hidden="true" className={cx('size-(--icon-md) text-primary', !isSelected && 'invisible')} />
                    <span lang={language}>{t(`language.names.${language}`)}</span>
                  </>
                )}
              </MenuItem>
            ))}
          </MenuSection>
          <Separator className="my-1.5 border-t border-border-subtle" />
          {staff && (
            <MenuItem id={MCP_ACCESS_ACTION} className={itemClasses}>
              <KeyRound aria-hidden="true" className="size-(--icon-md)" />
              {t('account.mcp.menu')}
            </MenuItem>
          )}
          <MenuItem id={SIGN_OUT_ACTION} className={itemClasses}>
            <LogOut aria-hidden="true" className="size-(--icon-md)" />
            {t('common.signOut')}
          </MenuItem>
        </Menu>
      </Popover>
    </MenuTrigger>
  )
}
