import { createFileRoute } from '@tanstack/react-router'

import { ClientsPage } from '../../../features/settings/ClientsPage'
import { businessHoursQueryOptions, clientsQueryOptions, usersQueryOptions } from '../../../features/settings/queries'

export const Route = createFileRoute('/_agent/settings/clients')({
  loader: ({ context }) =>
    Promise.all([
      context.queryClient.ensureQueryData(clientsQueryOptions),
      context.queryClient.ensureQueryData(usersQueryOptions),
      context.queryClient.ensureQueryData(businessHoursQueryOptions),
    ]),
  component: ClientsPage,
})
