import { useSuspenseQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Check, FolderX } from 'lucide-react'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Trans, useTranslation } from 'react-i18next'

import type { Intake, Priority, ProjectTarget, SlaCalendar, Ticket, TicketType } from '../../api/client'
import { attachmentPolicyQueryOptions, usePriorityNames } from '../../api/queries'
import { AttachmentPicker } from '../../components/AttachmentPicker'
import { PriorityBadge } from '../../components/Badges'
import { BackLink } from '../../components/BackLink'
import { Button, buttonClasses } from '../../components/Button'
import { Card } from '../../components/Card'
import { Dropdown } from '../../components/Dropdown'
import { EmptyState } from '../../components/EmptyState'
import { ErrorAlert } from '../../components/ErrorAlert'
import { OptionCard, OptionCardGroup } from '../../components/OptionCard'
import { FileDropZone } from '../../components/FileDropZone'
import { RichTextField, type InlineImagesHandle } from '../../components/RichTextField'
import { TextInput } from '../../components/TextInput'
import { DATE_LOCALE } from '../../i18n/locale'
import { MAX_DESCRIPTION_LENGTH, paths } from '../../lib/constants'
import { megabytesOf } from '../../lib/files'
import { formatTarget } from '../../lib/formatDuration'
import { runeLength } from '../../lib/text'
import { workingHoursText } from '../../lib/workingHours'
import { priorityLong } from '../tickets/labels'
import { intakeQueryOptions, useCreateTicket } from '../tickets/queries'
import { targetFor } from '../tickets/sla'
import { SlaHoursField } from '../tickets/SlaHours'
import { useAttachmentUploads } from '../tickets/useAttachmentUploads'
import { PriorityCards } from './PriorityCards'

const TYPES: readonly TicketType[] = ['incident', 'request']
const list = new Intl.ListFormat(DATE_LOCALE, { type: 'conjunction' })

/** "Report an issue" (HANDOFF §4, NewTicket.dc.html). */
export function ReportIssuePage() {
  const [created, setCreated] = useState<Ticket | null>(null)
  const [formKey, setFormKey] = useState(0)
  return (
    <div className="mx-auto flex w-full max-w-form flex-col gap-4">
      {created ? (
        <ReportSuccess
          ticket={created}
          onAnother={() => {
            setCreated(null)
            setFormKey((k) => k + 1)
          }}
        />
      ) : (
        <ReportForm key={formKey} onCreated={setCreated} />
      )}
    </div>
  )
}

/**
 * "08:00 – 17:00 WIB" and "Monday – Friday" from the client's working hours, and which
 * priorities the project handles around the clock.
 */
function useWorkingHours(intake: Intake, targets: ReadonlyArray<ProjectTarget> | null) {
  const { t } = useTranslation()
  const always = (targets ?? []).filter((x) => x.calendar === 'always').map((x) => x.priority)
  return { ...workingHoursText(t, intake.businessHours), always }
}

/**
 * The ticket types the requester can report: incidents on the projects they are linked to, and
 * service requests when they are linked to the project that takes them (owner, 18 Nov).
 */
function usableTypes(intake: Intake): TicketType[] {
  return TYPES.filter((k) => (k === 'incident' ? intake.projects.length > 0 : intake.defaultProjectId !== null))
}

function ReportForm({ onCreated }: { onCreated: (t: Ticket) => void }) {
  const { data: intake } = useSuspenseQuery(intakeQueryOptions(null))
  // Every ticket belongs to a project; without one they can't report yet.
  const types = usableTypes(intake)
  if (types.length === 0) return <NoProject />
  return <ReportFormFields intake={intake} types={types} onCreated={onCreated} />
}

function NoProject() {
  const { t } = useTranslation()
  return (
    <>
      <BackLink to={paths.portal}>{t('portal.new.back')}</BackLink>
      <EmptyState icon={FolderX} title={t('portal.new.noProject.title')}>
        {t('portal.new.noProject.body')}
      </EmptyState>
    </>
  )
}

type ReportFormFieldsProps = { intake: Intake; types: readonly TicketType[]; onCreated: (t: Ticket) => void }

function ReportFormFields({ intake, types, onCreated }: ReportFormFieldsProps) {
  const { t } = useTranslation()
  const { data: policy } = useSuspenseQuery(attachmentPolicyQueryOptions)
  const create = useCreateTicket()
  const images = useRef<InlineImagesHandle>(null)
  const uploads = useAttachmentUploads(policy, images)
  const addFiles = (files: File[]) => uploads.add(files, { asImages: true })

  const [type, setType] = useState<TicketType>(types[0] ?? 'incident')
  const [subject, setSubject] = useState('')
  // With one system there is nothing to choose.
  const [projectId, setProjectId] = useState<string | null>(intake.projects.length === 1 ? (intake.projects[0]?.id ?? null) : null)
  const [itemId, setItemId] = useState<string | null>(null)
  const [priority, setPriority] = useState<Priority | null>(null)
  const [slaHours, setSlaHours] = useState<SlaCalendar | null>(null)
  const [details, setDetails] = useState('')
  const [submitted, setSubmitted] = useState(false)

  // Incidents follow the chosen system's SLA; service requests go to the default project.
  const slaProjectId = type === 'incident' ? projectId : intake.defaultProjectId
  const targets = intake.projects.find((p) => p.id === slaProjectId)?.targets ?? null
  const working = useWorkingHours(intake, targets)
  const missing = {
    subject: subject.trim() === '',
    system: type === 'incident' && !projectId,
    item: type === 'request' && intake.catalogItems.length > 0 && !itemId,
    priority: priority === null,
    details: details.trim() === '',
  }
  const detailsTooLong = runeLength(details) > MAX_DESCRIPTION_LENGTH
  const target = targets?.find((x) => x.priority === priority)
  const eff = target ? targetFor(target, type, slaHours) : null

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setSubmitted(true)
    if (Object.values(missing).some(Boolean) || detailsTooLong || !priority || uploads.isBlocking) return
    create.mutate(
      {
        type,
        priority,
        subject: subject.trim(),
        description: details.trim(),
        projectId: type === 'incident' ? (projectId ?? undefined) : undefined,
        catalogItemId: type === 'request' ? (itemId ?? undefined) : undefined,
        attachmentIds: uploads.attachmentIds,
        slaCalendar: slaHours ?? undefined,
      },
      { onSuccess: onCreated },
    )
  }

  return (
    <>
      <BackLink to={paths.portal}>{t('portal.new.back')}</BackLink>
      <Card>
        <form onSubmit={submit} noValidate className="flex flex-col gap-6">
          <div className="flex flex-col gap-1">
            <h1 className="text-2xl font-extrabold tracking-title">{t('portal.new.title')}</h1>
            <p className="text-md text-muted">
              {t('portal.new.hours', { hours: working.hours, days: working.days })}{' '}
              {working.always.length > 0 && t('portal.new.hoursAlways', { priorities: list.format(working.always) })}
            </p>
          </div>

          {/* A single type needs no choice: the form below is for it. */}
          {types.length > 1 && (
            <OptionCardGroup label={t('portal.new.typeLegend')} value={type} onChange={setType}>
              {types.map((k) => (
                <OptionCard key={k} value={k}>
                  <span className="font-extrabold">{t(`portal.new.${k}.title`)}</span>
                  <span className="text-sm text-muted">{t(`portal.new.${k}.description`)}</span>
                </OptionCard>
              ))}
            </OptionCardGroup>
          )}

          <TextInput
            label={t('portal.new.subject')}
            placeholder={t('portal.new.subjectPlaceholder')}
            size="lg"
            value={subject}
            onChange={setSubject}
            isRequired
            maxLength={MAX_SUBJECT_LENGTH}
            isInvalid={submitted && missing.subject}
            errorMessage={t('portal.new.errors.subject')}
          />

          {type === 'incident' && (
            <Dropdown
              label={t('portal.new.system')}
              size="lg"
              placeholder={t('common.choose')}
              options={intake.projects.map((p) => ({ id: p.id, label: p.name, description: p.description ?? undefined }))}
              value={projectId}
              onChange={setProjectId}
              isRequired
              isInvalid={submitted && missing.system}
              errorMessage={t('portal.new.errors.system')}
            />
          )}
          {type === 'request' && intake.catalogItems.length > 0 && (
            <Dropdown
              label={t('portal.new.item')}
              size="lg"
              placeholder={t('common.choose')}
              options={intake.catalogItems.map((i) => ({ id: i.id, label: i.name, description: i.description ?? undefined }))}
              value={itemId}
              onChange={setItemId}
              isRequired
              isInvalid={submitted && missing.item}
              errorMessage={t('portal.new.errors.item')}
            />
          )}

          <PriorityCards
            targets={targets}
            type={type}
            slaHours={slaHours}
            workingHours={working.hours}
            value={priority}
            onChange={setPriority}
            isInvalid={submitted && missing.priority}
          />
          {target && (
            <SlaHoursField
              variant="cards"
              target={target}
              type={type}
              hours={intake.businessHours}
              value={slaHours}
              onChange={setSlaHours}
            />
          )}

          <FileDropZone
            label={t('attach.dropLabel')}
            dropHint={t('attach.dropHint')}
            onDropFiles={addFiles}
            className="flex flex-col gap-6 rounded-lg"
          >
            <RichTextField
              label={t('portal.new.details')}
              placeholder={t('portal.new.detailsPlaceholder')}
              size="lg"
              value={details}
              onChange={setDetails}
              maxLength={MAX_DESCRIPTION_LENGTH}
              isRequired
              isInvalid={submitted && missing.details}
              errorMessage={t('portal.new.errors.details')}
              onFiles={addFiles}
              imagesRef={images}
            />

            <AttachmentPicker
              items={uploads.items}
              onSelect={(files) => uploads.add(files)}
              onRemove={uploads.remove}
              onRetry={uploads.retry}
              accept={policy.extensions}
              buttonLabel={t('attach.buttonLong')}
              hint={t('attach.hint', { max: megabytesOf(policy.maxBytes) })}
              variant="dashed"
            />
          </FileDropZone>
          {submitted && uploads.isBlocking && <p className="text-xs font-semibold text-danger">{t('attach.waitForUploads')}</p>}

          <ErrorAlert error={create.error} />
          <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl bg-tint px-4 py-3">
            <p className="flex items-center gap-2 text-sm font-semibold" aria-live="polite">
              {priority && eff ? (
                <>
                  <PriorityBadge priority={priority} />
                  {t(type === 'request' ? 'portal.new.summaryRequest' : 'portal.new.summaryIncident', {
                    response: formatTarget(t, eff.firstResponse),
                    fix: formatTarget(t, eff.resolution),
                  })}
                </>
              ) : (
                <span className="text-muted">{t('portal.new.summaryChoose')}</span>
              )}
            </p>
            <Button type="submit" size="lg" isPending={create.isPending}>
              {t('portal.new.submit')}
            </Button>
          </div>
        </form>
      </Card>
    </>
  )
}

/** Must match the API (tickets.MaxSubjectLen). */
const MAX_SUBJECT_LENGTH = 200

function ReportSuccess({ ticket, onAnother }: { ticket: Ticket; onAnother: () => void }) {
  const { t } = useTranslation()
  const names = usePriorityNames()
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => heading.current?.focus(), [])
  const response = formatTarget(t, ticket.sla.firstResponse)
  return (
    <>
      <BackLink to={paths.portal}>{t('portal.new.back')}</BackLink>
      <Card>
        <div className="flex animate-enter flex-col items-start gap-4 py-6">
          <span className="inline-flex size-13 items-center justify-center rounded-full bg-chip-success-bg text-chip-success-fg">
            <Check aria-hidden="true" className="size-6.5" strokeWidth={3} />
          </span>
          <h1 ref={heading} tabIndex={-1} className="text-2xl font-extrabold outline-none">
            {t('portal.new.success.title', { key: ticket.key })}
          </h1>
          <p className="max-w-xl text-md leading-relaxed text-ink-2">
            <Trans
              i18nKey="portal.new.success.body"
              values={{ priority: priorityLong(t, names, ticket.priority, ticket.type), response }}
              components={{ b: <strong className="text-ink" />, home: <Link to={paths.portal} className="font-bold" /> }}
            />
          </p>
          <div className="flex flex-wrap gap-3">
            <Button variant="outline" onPress={onAnother}>
              {t('portal.new.success.another')}
            </Button>
            <Link to={paths.portalTicket} params={{ key: ticket.key }} className={buttonClasses('primary')}>
              {t('portal.new.success.view')}
            </Link>
          </div>
        </div>
      </Card>
    </>
  )
}
