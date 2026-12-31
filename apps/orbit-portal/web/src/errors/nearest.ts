/** The number of letters to add, drop or change to turn a into b. */
function distance(a: string, b: string): number {
  let previous = Array.from({ length: b.length + 1 }, (_, index) => index)
  for (let i = 1; i <= a.length; i++) {
    const row = [i]
    for (let j = 1; j <= b.length; j++) {
      row[j] = Math.min(row[j - 1]! + 1, previous[j]! + 1, previous[j - 1]! + (a[i - 1] === b[j - 1] ? 0 : 1))
    }
    previous = row
  }
  return previous[b.length]!
}

/** The name most like the one that was asked for, if any is close enough. */
export function nearest(wanted: string, names: string[]): string | undefined {
  const limit = Math.max(2, Math.floor(wanted.length / 2))
  return names
    .map((name) => ({ name, away: distance(wanted, name) }))
    .filter(({ away }) => away <= limit)
    .sort((a, b) => a.away - b.away || a.name.localeCompare(b.name))[0]?.name
}
