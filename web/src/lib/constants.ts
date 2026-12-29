/** Product brand. Not translated. */
export const BRAND_NAME = 'SimDesk'
export const BRAND_MONOGRAM = 'SD'

/**
 * The public source repository, linked from the footer (AGPL-3.0 offers the source to everyone
 * who uses the app). Installs that change the code should point these at their own fork (M10).
 */
export const SOURCE_URL = 'https://github.com/daffaalfandy/simpul-helpdesk'
export const DOCS_URL = `${SOURCE_URL}#readme`
export const ISSUES_URL = `${SOURCE_URL}/issues`

/** App routes, shared by navigation and redirects. */
export const paths = {
  home: '/',
  login: '/login',
  forgotPassword: '/forgot-password',
  resetPassword: '/reset-password',
  acceptInvite: '/accept-invite',
  setup: '/setup',
  setupOrganization: '/setup/organization',
  selectOrganization: '/select-organization',
  noOrganization: '/no-organization',
  board: '/board',
  projects: '/projects',
  reports: '/reports',
  reportsSla: '/reports/sla',
  settings: '/settings',
  mcpAccess: '/account/mcp',
  settingsGeneral: '/settings/general',
  settingsMembers: '/settings/members',
  settingsPriorities: '/settings/priorities',
  settingsClients: '/settings/clients',
  settingsIntegrations: '/settings/integrations',
  settingsCatalog: '/settings/catalog',
  settingsOrganizations: '/settings/organizations',
  ticket: '/tickets/$key',
  portal: '/portal',
  portalNew: '/portal/new',
  portalTicket: '/portal/tickets/$key',
  notifications: '/notifications',
  portalNotifications: '/portal/notifications',
} as const

/** Gap between a popover and the control that opened it. */
export const POPOVER_OFFSET_PX = 8

/** Fragment that opens the notifications page at its settings card. */
export const NOTIFICATION_SETTINGS_HASH = 'settings'

/** Must match the API's password policy (api/internal/auth). */
export const MIN_PASSWORD_LENGTH = 10
export const MAX_PASSWORD_LENGTH = 128

/** Prefix of the reset token in the reset link's URL fragment. */
export const RESET_TOKEN_HASH_KEY = 'token'

export const SECONDS_PER_MINUTE = 60
export const MS_PER_MINUTE = 60_000

/** Greeting changes at these local hours. */
export const AFTERNOON_STARTS_AT_HOUR = 12
/** Indonesian greets with "siang" until about 15:00 and "sore" after it. */
export const LATE_AFTERNOON_STARTS_AT_HOUR = 15
export const EVENING_STARTS_AT_HOUR = 18

/** Initials shown in avatars and logo placeholders. */
export const MAX_INITIALS = 2

/** How long the signed-in user is considered fresh before refetching. */
export const ME_STALE_TIME_MS = 60_000

export const MINUTES_PER_HOUR = 60
export const HOURS_PER_DAY = 24
export const MINUTES_PER_DAY = MINUTES_PER_HOUR * HOURS_PER_DAY

/** Holiday years offered around the current year, besides years with a bundled preset. */
export const HOLIDAY_YEARS_AROUND = 1
/** Largest holiday CSV the API reads, in bytes (holidaycsv.MaxBytes). Checked before sending. */
export const HOLIDAY_CSV_MAX_BYTES = 64 * 1024

/** A timestamp this recent reads "Just now". */
export const JUST_NOW_MS = 60_000

/** Tickets fetched per page in lists. */
export const TICKET_PAGE_SIZE = 50

/** Longest search the API takes (the `q` parameter's maxLength). */
export const MAX_SEARCH_LENGTH = 100
/** A staff reason (priority change, resolving without the DoD, a ticket's own DoD); API MaxReasonLen. */
export const MAX_REASON_LENGTH = 500
/** A reply, an internal note, or what a client writes when a fix still fails (Markdown); API MaxMessageLen. */
export const MAX_MESSAGE_LENGTH = 20000
/** A ticket's description (Markdown); API MaxDescriptionLen. */
export const MAX_DESCRIPTION_LENGTH = 20000
/** A branch a Definition of Done names; API dod.MaxBranchLen. */
export const MAX_BRANCH_LENGTH = 255

/** A personal access token's name; API MaxTokenNameLen. */
export const MAX_TOKEN_NAME_LENGTH = 100
/** Token lifetimes the API takes, in days, and the one the form starts on (API TokenLifetimeDays). */
export const TOKEN_LIFETIME_DAYS = [30, 90, 365] as const
export const DEFAULT_TOKEN_LIFETIME_DAYS = 90
/** The name an MCP client gives the SimDesk server in the snippets on the MCP access page. */
export const MCP_SERVER_NAME = 'simdesk'

/** How long typing pauses before a search box updates the URL and asks the API. */
export const SEARCH_DEBOUNCE_MS = 300

/** How often the board asks for moves others made (polling, like the bell). */
export const BOARD_REFRESH_MS = 30_000

/** How often the bell asks for its unread count (ARCHITECTURE: polling, not SSE). */
export const NOTIFICATION_POLL_MS = 30_000

/** How often a ticket page refreshes so its SLA clocks move. */
export const SLA_REFRESH_MS = 60_000

/** Inbox items per page; the bell shows the first page's newest few. */
export const NOTIFICATION_PAGE_SIZE = 30
export const BELL_ITEM_COUNT = 8
