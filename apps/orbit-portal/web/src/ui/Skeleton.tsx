/** Grey shapes in the layout of what is coming, so that nothing jumps. */
export function Skeleton({ className, count = 1 }: { className: string; count?: number }) {
  return (
    <div className={`bones ${className}`} aria-hidden="true">
      {Array.from({ length: count }, (_, index) => (
        <div key={index} className="bone" />
      ))}
    </div>
  )
}
