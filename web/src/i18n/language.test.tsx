import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it } from 'vitest'

import { renderApp } from '../test/renderApp'
import { PASSWORD, state, USERS } from '../test/server'
import en from './en.json'
import { applyLanguage, currentLanguage } from './index'
import id from './id.json'
import { storedLanguage } from './languages'

type Node = { [key: string]: string | Node }

/** English phrases with no placeholder that Indonesian writes differently: finding one means it leaked. */
function englishPhrases(a: Node = en, b: Node = id): string[] {
  return Object.entries(a).flatMap(([key, text]) => {
    const other = b[key]
    if (typeof text !== 'string') return other && typeof other !== 'string' ? englishPhrases(text, other) : []
    return typeof other === 'string' && other !== text && text.length >= MIN_PHRASE && !text.includes('{{') && !text.includes('<') ? [text] : []
  })
}
/** Shorter texts ("Edit", "All") turn up inside names and other words. */
const MIN_PHRASE = 9

function leftoverEnglish(): string[] {
  const shown = document.body.textContent ?? ''
  // Ticket subjects and names in the fixtures are English on purpose; none of them is a whole UI phrase.
  return englishPhrases().filter((phrase) => shown.includes(phrase))
}

async function pickIndonesian(name: string) {
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: `Account menu for ${name}` }))
  const menu = await screen.findByRole('menu')
  expect(within(menu).getByRole('menuitemradio', { name: 'English' })).toBeChecked()
  await user.click(within(menu).getByRole('menuitemradio', { name: 'Bahasa Indonesia' }))
  return user
}

describe('language', () => {
  it('changes the whole board at once, dates included, and saves the choice', async () => {
    state.me = USERS['rina@demo-vendor.test'] ?? null
    renderApp('/board')
    expect(await screen.findByText(/Wednesday,? 18 November 2026/)).toBeInTheDocument()
    // The check below finds English when there is some.
    expect(leftoverEnglish()).toContain('Open tickets')
    await pickIndonesian('Rina Pratiwi')

    expect(await screen.findByRole('navigation', { name: 'Utama' })).toHaveTextContent('PapanProyek')
    expect(screen.getByText(/Rabu, 18 November 2026/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Dilaporkan 1–30 Nov 2026' })).toBeInTheDocument()
    expect(leftoverEnglish()).toEqual([])
    expect(document.documentElement.lang).toBe('id')
    await waitFor(() => expect(state.languages).toEqual(['id']))
    expect(storedLanguage()).toBe('id')
  })

  it('goes back when the choice could not be saved', async () => {
    state.me = USERS['rina@demo-vendor.test'] ?? null
    state.failLanguage = true
    renderApp('/board')
    await pickIndonesian('Rina Pratiwi')
    await waitFor(() => expect(state.languages).toEqual(['id']))
    expect(await screen.findByRole('navigation', { name: 'Main' })).toBeInTheDocument()
    expect(currentLanguage()).toBe('en')
  })

  it('keeps a choice made before signing in, on the account too', async () => {
    const user = userEvent.setup()
    renderApp('/login')
    const picker = await screen.findByRole('radiogroup', { name: 'Language' })
    await user.click(within(picker).getByRole('radio', { name: 'Bahasa Indonesia' }))
    await user.type(await screen.findByLabelText('Email kerja'), 'rina@demo-vendor.test')
    await user.type(screen.getByLabelText('Kata sandi'), PASSWORD)
    await user.click(screen.getByRole('button', { name: 'Masuk' }))
    expect(await screen.findByRole('navigation', { name: 'Utama' })).toBeInTheDocument()
    expect(state.languages).toEqual(['id'])
  })

  it("opens the sign-in page in the install's language in a new browser", async () => {
    window.localStorage.clear()
    state.install = { ...state.install, defaultLanguage: 'id' }
    renderApp('/login')
    expect(await screen.findByRole('button', { name: 'Masuk' })).toBeInTheDocument()
  })

  describe('in Indonesian', () => {
    beforeEach(() => applyLanguage('id'))

    it.each([
      { page: 'the agent ticket', url: '/tickets/HD-24871', who: 'rina@demo-vendor.test', heading: 'Log aktivitas' },
      { page: 'the portal ticket', url: '/portal/tickets/HD-24871', who: 'hendra@kominfo-jambi.test', heading: 'Log aktivitas' },
      { page: 'the portal home', url: '/portal', who: 'hendra@kominfo-jambi.test', heading: 'Tiket saya' },
      { page: 'the report form', url: '/portal/new', who: 'hendra@kominfo-jambi.test', heading: 'Apa yang bisa kami bantu?' },
      { page: 'the SLA report', url: '/reports/sla', who: 'dewi@demo-vendor.test', heading: 'Laporan SLA' },
      { page: 'projects', url: '/projects', who: 'dewi@demo-vendor.test', heading: 'Proyek' },
      { page: 'notifications', url: '/notifications', who: 'rina@demo-vendor.test', heading: 'Notifikasi' },
      { page: 'MCP access', url: '/account/mcp', who: 'rina@demo-vendor.test', heading: 'Akses MCP' },
      { page: 'general settings', url: '/settings/general', who: 'admin@demo-vendor.test', heading: 'Umum' },
      { page: 'priorities', url: '/settings/priorities', who: 'admin@demo-vendor.test', heading: 'Prioritas' },
      { page: 'clients', url: '/settings/clients', who: 'admin@demo-vendor.test', heading: 'Klien' },
      { page: 'members', url: '/settings/members', who: 'admin@demo-vendor.test', heading: 'Anggota & peran' },
      { page: 'integrations', url: '/settings/integrations', who: 'admin@demo-vendor.test', heading: 'GitHub / GitLab' },
      { page: 'the catalogue', url: '/settings/catalog', who: 'admin@demo-vendor.test', heading: 'Katalog' },
    ])('leaves no English on $page', async ({ url, who, heading }) => {
      const me = USERS[who]
      state.me = me ? { ...me, language: 'id' } : null
      renderApp(url)
      expect((await screen.findAllByRole('heading', { name: heading }))[0]).toBeInTheDocument()
      expect(leftoverEnglish()).toEqual([])
    })
  })
})
