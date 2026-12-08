import { FileUp } from 'lucide-react'
import { useState } from 'react'
import { FileTrigger } from 'react-aria-components'
import { useTranslation } from 'react-i18next'

import type { HolidayImportResult, HolidayImportRow, HolidayImportStatus } from '../../api/client'
import { Alert } from '../../components/Alert'
import { Pill, type PillTone } from '../../components/Badges'
import { Button } from '../../components/Button'
import { FormDialog } from '../../components/Dialog'
import { FileDropZone } from '../../components/FileDropZone'
import { RowHeader, Table, Td, Th } from '../../components/Table'
import { HOLIDAY_CSV_MAX_BYTES } from '../../lib/constants'
import { formatLongDate } from '../../lib/dates'
import { useImportHolidays } from './queries'
import { ErrorAlert } from './shared'

const CSV_TYPES = ['.csv', 'text/csv']

const statusTone: Record<HolidayImportStatus, PillTone> = {
  new: 'success',
  rename: 'info',
  same: 'neutral',
  invalid: 'danger',
}

type Picked = { name: string; text: string; preview: HolidayImportResult }

/**
 * Imports holidays from a CSV: choosing (or dropping) a file previews what each row does, and
 * importing applies it. A file with invalid rows can't be imported until it is fixed.
 */
export function HolidayImportDialog({ onClose, onImported }: { onClose: () => void; onImported: (r: HolidayImportResult) => void }) {
  const { t } = useTranslation()
  const preview = useImportHolidays()
  const apply = useImportHolidays()
  const [picked, setPicked] = useState<Picked | null>(null)
  const [localError, setLocalError] = useState<string | null>(null)

  const choose = async (files: File[]) => {
    const file = files[0]
    if (!file) return
    setPicked(null)
    apply.reset()
    if (file.size > HOLIDAY_CSV_MAX_BYTES) {
      preview.reset()
      setLocalError(t('errors.holiday_csv_too_large'))
      return
    }
    setLocalError(null)
    const text = await file.text()
    preview.mutate({ csv: text, dryRun: true }, { onSuccess: (r) => setPicked({ name: file.name, text, preview: r }) })
  }

  const result = picked?.preview
  const changes = result ? result.addedCount + result.renamedCount : 0
  const blocked = !result || result.invalidCount > 0 || changes === 0

  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => !open && onClose()}
      title={t('settings.holidays.import.title')}
      subtitle={t('settings.holidays.import.format')}
      submitLabel={t('settings.holidays.import.submit', { count: changes })}
      isSubmitDisabled={blocked}
      isPending={apply.isPending}
      onSubmit={() => {
        if (!picked || blocked) return
        apply.mutate({ csv: picked.text, dryRun: false }, { onSuccess: onImported })
      }}
      error={<ErrorAlert error={apply.error} />}
    >
      <FileDropZone
        label={t('settings.holidays.import.dropLabel')}
        dropHint={t('settings.holidays.import.dropHint')}
        onDropFiles={(files) => void choose(files)}
        className="rounded-lg"
      >
        <div className="flex flex-wrap items-center gap-3 rounded-lg border border-dashed border-border-strong px-4 py-5">
          <FileTrigger acceptedFileTypes={CSV_TYPES} onSelect={(list) => list && void choose(Array.from(list))}>
            <Button variant="outline" isPending={preview.isPending} icon={<FileUp aria-hidden="true" className="size-(--icon-md)" />}>
              {picked ? t('settings.holidays.import.chooseAnother') : t('settings.holidays.import.choose')}
            </Button>
          </FileTrigger>
          <span className="min-w-0 text-sm text-muted">
            {picked ? <span className="font-semibold break-all text-ink">{picked.name}</span> : t('settings.holidays.import.orDrop')}
          </span>
        </div>
      </FileDropZone>
      {localError && <Alert tone="error">{localError}</Alert>}
      <ErrorAlert error={preview.error} />
      {result && <ImportPreview result={result} />}
    </FormDialog>
  )
}

function ImportPreview({ result }: { result: HolidayImportResult }) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-col gap-3">
      {result.invalidCount > 0 ? (
        <Alert tone="error">{t('settings.holidays.import.fixRows', { count: result.invalidCount })}</Alert>
      ) : (
        <p className="text-sm text-ink" role="status">
          {t('settings.holidays.import.summary', {
            added: result.addedCount,
            renamed: result.renamedCount,
            unchanged: result.unchangedCount,
          })}
        </p>
      )}
      <div className="max-h-80 overflow-x-hidden overflow-y-auto">
        <Table caption={t('settings.holidays.import.caption')} minWidth="min-w-0">
          <thead>
            <tr>
              <Th className="text-right">{t('settings.holidays.import.colLine')}</Th>
              <Th>{t('settings.holidays.colDate')}</Th>
              <Th>{t('settings.holidays.colName')}</Th>
              <Th>{t('settings.holidays.import.colResult')}</Th>
            </tr>
          </thead>
          <tbody>
            {result.rows.map((row) => (
              <tr key={row.line}>
                <Td className="text-right text-muted tabular-nums">{row.line}</Td>
                <RowHeader className="whitespace-nowrap tabular-nums">
                  {row.date ? formatLongDate(row.date) : row.dateText || t('settings.holidays.import.blank')}
                </RowHeader>
                <Td className="break-words">{row.name || t('settings.holidays.import.blank')}</Td>
                <Td>
                  <RowResult row={row} />
                </Td>
              </tr>
            ))}
          </tbody>
        </Table>
      </div>
    </div>
  )
}

function RowResult({ row }: { row: HolidayImportRow }) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-col items-start gap-1">
      <Pill tone={statusTone[row.status]}>{t(`settings.holidays.import.status.${row.status}`)}</Pill>
      {row.status === 'rename' && row.previousName && (
        <span className="text-xs text-muted">{t('settings.holidays.import.was', { name: row.previousName })}</span>
      )}
      {row.problem && <span className="text-xs font-semibold text-danger">{t(`settings.holidays.import.problem.${row.problem}`)}</span>}
    </div>
  )
}
