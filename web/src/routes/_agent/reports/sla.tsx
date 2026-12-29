import { createFileRoute, redirect } from '@tanstack/react-router'

import { ApiError, ErrorCode } from '../../../api/client'
import { useOrgTimeZone } from '../../../api/queries'
import { slaReportQueryOptions } from '../../../api/reports'
import { SlaReportPage } from '../../../features/reports/SlaReportPage'
import { paths } from '../../../lib/constants'
import { searchFromRange, validateDateRangeSearch } from '../../../lib/dateRange'

/** Refusals for days that are real dates but outside the report's window. */
const UNSERVED_RANGE: ReadonlySet<string> = new Set([ErrorCode.DateInFuture, ErrorCode.DateOutOfRange])

/** Days the report doesn't serve (an old link or a hand-typed URL) open the current month. */
const currentMonth = () => redirect({ to: paths.reportsSla, search: {}, replace: true })

export const Route = createFileRoute('/_agent/reports/sla')({
  validateSearch: validateDateRangeSearch,
  loaderDeps: ({ search }) => search,
  loader: async ({ context: { queryClient }, deps }) => {
    // The router keeps what validateSearch dropped, such as half a range or a month.
    if ((deps.from || deps.to) && !validateDateRangeSearch(deps).from) throw currentMonth()
    try {
      return await queryClient.ensureQueryData(slaReportQueryOptions(deps))
    } catch (error) {
      if (deps.from && error instanceof ApiError && UNSERVED_RANGE.has(error.code)) throw currentMonth()
      throw error
    }
  },
  component: SlaReportRoute,
})

function SlaReportRoute() {
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  const timeZone = useOrgTimeZone()
  return <SlaReportPage search={search} onRangeChange={(range) => navigate({ search: searchFromRange(range, timeZone) })} />
}
