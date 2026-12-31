import type { ReactNode } from 'react'

/**
 * A ring around an icon, filled to the share of ready replicas. Without the
 * numbers it is dashed.
 */
export function Ring({ share, children }: { share?: number; children: ReactNode }) {
  const size = 44
  const width = 2.4
  const radius = size / 2 - width
  const length = 2 * Math.PI * radius
  return (
    <span className="ringed">
      <svg viewBox={`0 0 ${size} ${size}`} aria-hidden="true" fill="none" stroke="currentColor" strokeWidth={width}>
        <circle
          cx={size / 2}
          cy={size / 2}
          r={radius}
          strokeOpacity={share === undefined ? 0.8 : 0.2}
          strokeDasharray={share === undefined ? '4 5' : undefined}
        />
        {share !== undefined && share > 0 && (
          <circle
            cx={size / 2}
            cy={size / 2}
            r={radius}
            strokeLinecap="round"
            strokeDasharray={`${length * Math.min(share, 1)} ${length}`}
            transform={`rotate(-90 ${size / 2} ${size / 2})`}
          />
        )}
      </svg>
      {children}
    </span>
  )
}
