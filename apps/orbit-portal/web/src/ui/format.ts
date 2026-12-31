/** Two digits are enough to read at a glance: 0.017, 4.6, 120. */
export function short(value: number): string {
  return value.toLocaleString('en', value < 10 ? { maximumSignificantDigits: 2 } : { maximumFractionDigits: 0 })
}

export function formatShare(share: number): string {
  // Never 0 % when there were errors, and never 100 % when some answers were good.
  if (share > 0 && share < 0.001) {
    return '< 0.1 %'
  }
  const percent = share < 1 ? Math.min(share * 100, 99.9) : 100
  return `${percent.toLocaleString('en', { maximumFractionDigits: 1 })} %`
}

export function formatDuration(seconds: number): string {
  return seconds < 1 ? `${short(seconds * 1000)} ms` : `${short(seconds)} s`
}

export function mebibytes(bytes: number): string {
  return Math.round(bytes / 1024 ** 2).toLocaleString('en')
}

export function formatMemory(used: number, limit: number): string {
  return `${mebibytes(used)} of ${mebibytes(limit)} MiB`
}

export function formatAge(milliseconds: number): string {
  const seconds = Math.max(0, Math.round(milliseconds / 1000))
  if (seconds < 60) {
    return `${seconds} ${seconds === 1 ? 'second' : 'seconds'} ago`
  }
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) {
    return `${minutes} min ago`
  }
  return `${Math.floor(minutes / 60)} h ago`
}

export function formatClock(time: number): string {
  return new Date(time).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })
}
