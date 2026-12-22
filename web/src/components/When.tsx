import { timestampDate, type Timestamp } from '@bufbuild/protobuf/wkt'
import { formatDate, formatRelative } from '@/lib/format'

export function When({ at, empty }: { at?: Timestamp; empty?: string }) {
  if (!at) return empty
  const date = timestampDate(at)
  return (
    <time dateTime={date.toISOString()} title={formatDate(date)}>
      {formatRelative(date)}
    </time>
  )
}
