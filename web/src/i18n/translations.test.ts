import { describe, expect, it } from 'vitest'

import en from './en.json'
import id from './id.json'

type Node = { [key: string]: string | Node }

/** "ticket.status.agent.new" → its text, for every string. */
function flatten(node: Node, prefix = ''): Map<string, string> {
  const out = new Map<string, string>()
  for (const [key, value] of Object.entries(node)) {
    if (typeof value === 'string') out.set(prefix + key, value)
    else for (const [k, v] of flatten(value, `${prefix}${key}.`)) out.set(k, v)
  }
  return out
}

const english = flatten(en)
const indonesian = flatten(id)

/** Placeholders and tags, sorted: "{{count}}", "<b>". */
const slots = (text: string) => (text.match(/\{\{\w+\}\}|<\/?\w+>/g) ?? []).sort()

/**
 * Texts that read the same in both languages: names, technical terms and words Indonesian shares.
 * Anything else that equals the English was probably never translated.
 */
const SAME_IN_BOTH = new Set([
  'account.mcp.token', 'agent.logTicket.channel', 'board.stats.percent', 'code.event', 'common.range', 'dod.branchLabel',
  'dod.sentence', 'dod.summary.uat', 'notifications.page.channels.web', 'notifications.page.channels.webEmail',
  'notifications.page.filters.sla', 'notifications.page.filters.status', 'notifications.settings.email', 'notifications.settings.web',
  'projects.sla.alerts.supervisor', 'reports.downloadPdf', 'reports.kpi.withinSub', 'roles.admin', 'roles.supervisor', 'settings.clients.cols.pic',
  'settings.integrations.rules.cols.contains', 'settings.integrations.setupEventsLabel.gitlab', 'settings.members.cols.status',
  'settings.sections.integrations.title', 'ticket.channel.email', 'ticket.channel.whatsapp', 'ticket.channelOption.email',
  'ticket.channelOption.whatsapp', 'ticket.fields.status', 'language.names.en', 'language.names.id',
])
/** Copied from another product's screen, or sample text in English on purpose. */
const QUOTED = [/^settings\.integrations\.(setup|contentType|tester\.(initial|samples)|rules\.\w+\.example)/, /^settings\.general\.zones\./, /^editor\.keys\./, /^code\.(providers|request)\./]

const hasWords = (text: string) => /\p{L}{2,}/u.test(text.replace(/\{\{\w+\}\}|<\/?\w+>/g, ''))

describe('translations', () => {
  it('has the same strings in Indonesian, which needs no singular', () => {
    const expected = [...english.keys()].filter((key) => !key.endsWith('_one'))
    expect([...indonesian.keys()].sort()).toEqual(expected.sort())
  })

  it('keeps every placeholder and tag', () => {
    const wrong = [...indonesian].filter(([key, text]) => slots(text).join() !== slots(english.get(key) ?? '').join()).map(([key]) => key)
    expect(wrong).toEqual([])
  })

  it('leaves nothing empty, and has no em dash', () => {
    const wrong = [...english, ...indonesian].filter(([, text]) => text === '' || text.includes('—')).map(([key]) => key)
    expect(wrong).toEqual([])
  })

  it('leaves no English behind', () => {
    const untranslated = [...indonesian]
      .filter(([key, text]) => text === english.get(key) && hasWords(text))
      .map(([key]) => key)
      .filter((key) => !SAME_IN_BOTH.has(key) && !QUOTED.some((pattern) => pattern.test(key)))
    expect(untranslated).toEqual([])
  })
})
