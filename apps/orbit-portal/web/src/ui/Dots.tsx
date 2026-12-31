import type { ReactNode } from 'react'
// The 5×7 dot numerals, for live values and error numbers only.
const font: Record<string, string> = {
  '0': '01110 10001 10001 10001 10001 10001 01110',
  '1': '00100 01100 00100 00100 00100 00100 01110',
  '2': '01110 10001 00001 00110 01000 10000 11111',
  '3': '11110 00001 00001 01110 00001 00001 11110',
  '4': '00010 00110 01010 10010 11111 00010 00010',
  '5': '11111 10000 11110 00001 00001 10001 01110',
  '6': '01110 10000 10000 11110 10001 10001 01110',
  '7': '11111 00001 00010 00100 01000 01000 01000',
  '8': '01110 10001 10001 01110 10001 10001 01110',
  '9': '01110 10001 10001 01111 00001 00001 01110',
  '.': '0 0 0 0 0 0 1',
  ',': '0 0 0 0 0 1 1',
  '–': '000 000 000 111 000 000 000',
  '<': '0001 0010 0100 1000 0100 0010 0001',
}

/**
 * A short number drawn in dots. pitch is the distance of two dots in pixels.
 * label is what a screen reader says, such as "0.078 requests per second".
 */
export function Dots({ text, pitch, label }: { text: string; pitch: number; label?: string }) {
  const dots: ReactNode[] = []
  let column = 0
  for (const char of text) {
    const rows = font[char]?.split(' ')
    if (!rows) {
      continue
    }
    rows.forEach((row, y) => {
      ;[...row].forEach((dot, x) => {
        dots.push(
          <circle
            key={`${column + x} ${y}`}
            className={dot === '1' ? undefined : 'o'}
            cx={(column + x + 0.5) * pitch}
            cy={(y + 0.5) * pitch}
            r={0.4 * pitch}
          />,
        )
      })
    })
    column += rows[0]!.length + 1
  }
  const width = Math.max(column - 1, 0) * pitch
  return (
    <svg
      className="dots"
      viewBox={`0 0 ${width} ${7 * pitch}`}
      width={width}
      height={7 * pitch}
      role="img"
      aria-label={label ?? (text === '–' ? 'No data' : text)}
    >
      {dots}
    </svg>
  )
}
