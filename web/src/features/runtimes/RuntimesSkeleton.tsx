export function RuntimesSkeleton() {
  return (
    <div className="runtimes" aria-hidden="true">
      <div className="runtime-stats">
        {[0, 1, 2].map((item) => (
          <div className="card runtime-stat-card skeleton-card" key={item}>
            <span className="skeleton skeleton-line skeleton-line-sm" />
            <span className="skeleton skeleton-line skeleton-line-lg" />
            <span className="skeleton skeleton-line skeleton-line-md" />
          </div>
        ))}
      </div>
      <div className="card runtime-list-card skeleton-card">
        <span className="skeleton skeleton-line skeleton-line-md" />
        <span className="skeleton skeleton-line skeleton-line-full" />
        <span className="skeleton skeleton-line skeleton-line-full" />
        <span className="skeleton skeleton-line skeleton-line-full" />
        <span className="skeleton skeleton-line skeleton-line-full" />
      </div>
      <p className="skeleton-caption">正在加载运行时数据…</p>
    </div>
  )
}
