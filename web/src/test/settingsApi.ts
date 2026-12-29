import { http, HttpResponse } from 'msw'

import type { BusinessHours, BusinessHoursInput, Client, ClientBusinessHoursInput, Holiday, HolidayImportInput, HolidayImportRow, HolidayPreset, User } from '../api/client'

const API = '*/api/v1'
const WORKING_DAY = 540
const MINUTES_PER_HOUR = 60
const ISO_DATE = /^\d{4}-\d{2}-\d{2}$/

export const IDS = {
  jambi: '01a1cedf-0000-7000-8000-0000000000c1',
  batam: '01a1cedf-0000-7000-8000-0000000000c2',
  rina: '01a1cedf-0000-7000-8000-000000000001',
  adi: '01a1cedf-0000-7000-8000-000000000004',
  holiday: '01a1cedf-0000-7000-8000-00000000d001',
} as const

export const THIS_YEAR = new Date().getFullYear()

export const orgHours: BusinessHours = {
  timezone: 'Asia/Jakarta',
  weekdays: ['mon', 'tue', 'wed', 'thu', 'fri'],
  opens: '08:00',
  closes: '17:00',
  workingDayMinutes: WORKING_DAY,
}

function fixtures() {
  const clients: Client[] = [
    {
      id: IDS.batam,
      name: 'BPKAD Kota Batam',
      contractNo: 'KTR/BPKAD-BTM/014/2026',
      contractStart: '2026-03-01',
      contractEnd: '2027-02-28',
      picName: 'Sri Lestari',
      picEmail: 'sri@batam.test',
      projects: [{ id: '01a1cedf-0000-7000-8000-00000000e003', name: 'Network & infra support' }],
      requesterCount: 0,
      agents: [],
      businessHours: orgHours,
      ownBusinessHours: false,
      createdAt: '2026-11-12T00:00:00Z',
      updatedAt: '2026-11-12T00:00:00Z',
    },
    {
      id: IDS.jambi,
      name: 'Dinas Kominfo Jambi',
      contractNo: 'KTR/KOMINFO-JMB/006/2026',
      contractStart: '2026-01-01',
      contractEnd: '2026-12-31',
      picName: 'Hendra Gunawan',
      picEmail: null,
      projects: [
        { id: '01a1cedf-0000-7000-8000-00000000e001', name: 'e-Office' },
        { id: '01a1cedf-0000-7000-8000-00000000e002', name: 'Email' },
      ],
      requesterCount: 46,
      agents: [{ id: IDS.rina, name: 'Rina Pratiwi' }],
      businessHours: orgHours,
      ownBusinessHours: false,
      createdAt: '2026-11-12T00:00:00Z',
      updatedAt: '2026-11-12T00:00:00Z',
    },
  ]
  const hours = orgHours
  const holidays: Holiday[] = [{ id: IDS.holiday, date: `${THIS_YEAR}-06-01`, name: 'Hari Lahir Pancasila' }]
  const presets: HolidayPreset[] = [{ year: THIS_YEAR, country: 'ID', holidayCount: 25, missingCount: 3 }]
  const users: User[] = [
    { id: IDS.adi, email: 'adi@demo-vendor.test', name: 'Adi Saputra', role: 'agent', status: 'active', jobTitle: 'L2' },
    { id: IDS.rina, email: 'rina@demo-vendor.test', name: 'Rina Pratiwi', role: 'agent', status: 'active', jobTitle: 'L2' },
    { id: 'u-dewi', email: 'dewi@demo-vendor.test', name: 'Dewi Wulandari', role: 'supervisor', status: 'active' },
  ]
  return { clients, hours, holidays, presets, users }
}

type Recorded = { method: string; path: string; body: unknown }

/** Fake settings data; reset after each test. */
export const settings = { ...fixtures(), requests: [] as Recorded[] }

export function resetSettings() {
  Object.assign(settings, fixtures(), { requests: [] })
}

function problem(status: number, code: string) {
  return HttpResponse.json(
    { type: 'about:blank', title: code, status, code },
    { status, headers: { 'Content-Type': 'application/problem+json' } },
  )
}

async function record(request: Request) {
  const text = await request.text()
  const body: unknown = text ? JSON.parse(text) : undefined
  settings.requests.push({ method: request.method, path: new URL(request.url).pathname, body })
  return body
}

const minutesOf = (s: string) => Number(s.slice(0, 2)) * MINUTES_PER_HOUR + Number(s.slice(3))

/** Working hours as the API answers them: the input plus the zone and the length of a day. */
const hoursFrom = (input: BusinessHoursInput): BusinessHours => ({
  ...input,
  timezone: orgHours.timezone,
  workingDayMinutes: minutesOf(input.closes) - minutesOf(input.opens),
})

let nextId = 0
const newId = () => `01a1cedf-0000-7000-8000-${String(++nextId).padStart(12, '0')}`

export const settingsHandlers = [
  http.get(`${API}/clients`, () => HttpResponse.json(settings.clients)),
  http.post(`${API}/clients`, async ({ request }) => {
    const body = (await record(request)) as Client
    if (settings.clients.some((c) => c.name === body.name)) return problem(409, 'client_name_taken')
    const client: Client = {
      ...body,
      id: newId(),
      contractNo: body.contractNo ?? null,
      contractStart: body.contractStart ?? null,
      contractEnd: body.contractEnd ?? null,
      picName: body.picName ?? null,
      picEmail: body.picEmail ?? null,
      projects: [],
      requesterCount: 0,
      agents: [],
      businessHours: orgHours,
      ownBusinessHours: false,
      createdAt: '2026-11-12T00:00:00Z',
      updatedAt: '2026-11-12T00:00:00Z',
    }
    settings.clients.push(client)
    return HttpResponse.json(client, { status: 201 })
  }),
  http.put(`${API}/clients/:id`, async ({ request, params }) => {
    const body = (await record(request)) as Client
    const c = settings.clients.find((x) => x.id === params.id)
    if (!c) return problem(404, 'not_found')
    Object.assign(c, body)
    return HttpResponse.json(c)
  }),
  http.delete(`${API}/clients/:id`, async ({ request, params }) => {
    await record(request)
    const c = settings.clients.find((x) => x.id === params.id)
    if (!c) return problem(404, 'not_found')
    if (c.requesterCount > 0) return problem(409, 'client_in_use')
    settings.clients = settings.clients.filter((x) => x !== c)
    return new HttpResponse(null, { status: 204 })
  }),
  http.put(`${API}/clients/:id/agents`, async ({ request, params }) => {
    const { userIds } = (await record(request)) as { userIds: string[] }
    const c = settings.clients.find((x) => x.id === params.id)
    if (!c) return problem(404, 'not_found')
    c.agents = settings.users.filter((u) => userIds.includes(u.id)).map((u) => ({ id: u.id, name: u.name }))
    return HttpResponse.json(c)
  }),
  http.put(`${API}/clients/:id/business-hours`, async ({ request, params }) => {
    const { hours } = (await record(request)) as ClientBusinessHoursInput
    const c = settings.clients.find((x) => x.id === params.id)
    if (!c) return problem(404, 'not_found')
    c.businessHours = hours ? hoursFrom(hours) : settings.hours
    c.ownBusinessHours = hours != null
    return HttpResponse.json(c)
  }),
  http.get(`${API}/users`, () => HttpResponse.json(settings.users)),
  http.get(`${API}/business-hours`, () => HttpResponse.json(settings.hours)),
  http.put(`${API}/business-hours`, async ({ request }) => {
    settings.hours = hoursFrom((await record(request)) as BusinessHoursInput)
    return HttpResponse.json(settings.hours)
  }),
  http.get(`${API}/holidays`, ({ request }) => {
    const year = new URL(request.url).searchParams.get('year')
    return HttpResponse.json(settings.holidays.filter((h) => !year || h.date.startsWith(year)))
  }),
  http.post(`${API}/holidays`, async ({ request }) => {
    const body = (await record(request)) as Omit<Holiday, 'id'>
    if (settings.holidays.some((h) => h.date === body.date)) return problem(409, 'holiday_date_taken')
    const h = { ...body, id: newId() }
    settings.holidays.push(h)
    return HttpResponse.json(h, { status: 201 })
  }),
  http.delete(`${API}/holidays/:id`, async ({ request, params }) => {
    await record(request)
    settings.holidays = settings.holidays.filter((h) => h.id !== params.id)
    return new HttpResponse(null, { status: 204 })
  }),
  // A small stand-in for the API's CSV reader: comma-separated ISO dates, no header.
  http.post(`${API}/holidays/import`, async ({ request }) => {
    const body = (await record(request)) as HolidayImportInput
    const rows: HolidayImportRow[] = body.csv
      .split('\n')
      .map((text, i) => ({ text, line: i + 1 }))
      .filter((l) => l.text.trim() !== '')
      .map(({ text, line }) => {
        const [dateText = '', name = ''] = text.split(',').map((x) => x.trim())
        if (!ISO_DATE.test(dateText)) return { line, dateText, name, status: 'invalid', problem: 'bad_date' }
        const existing = settings.holidays.find((h) => h.date === dateText)
        if (!existing) return { line, dateText, date: dateText, name, status: 'new' }
        if (existing.name === name) return { line, dateText, date: dateText, name, status: 'same' }
        return { line, dateText, date: dateText, name, status: 'rename', previousName: existing.name }
      })
    if (rows.length === 0) return problem(400, 'holiday_csv_empty')
    const count = (status: HolidayImportRow['status']) => rows.filter((r) => r.status === status).length
    const result = {
      rows,
      addedCount: count('new'),
      renamedCount: count('rename'),
      unchangedCount: count('same'),
      invalidCount: count('invalid'),
    }
    if (body.dryRun) return HttpResponse.json(result)
    if (result.invalidCount > 0) return problem(400, 'holiday_import_invalid')
    for (const r of rows) {
      const existing = settings.holidays.find((h) => h.date === r.date)
      if (existing) existing.name = r.name
      else if (r.date) settings.holidays.push({ id: newId(), date: r.date, name: r.name })
    }
    return HttpResponse.json(result)
  }),
  http.get(`${API}/holiday-presets`, () => HttpResponse.json(settings.presets)),
  http.post(`${API}/holiday-presets/:year/load`, async ({ request, params }) => {
    await record(request)
    const p = settings.presets.find((x) => x.year === Number(params.year))
    if (!p) return problem(404, 'not_found')
    const added = p.missingCount
    p.missingCount = 0
    return HttpResponse.json({ year: p.year, addedCount: added, skippedCount: p.holidayCount - added })
  }),
]
