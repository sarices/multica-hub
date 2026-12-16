import { PageHeader } from '../layout/PageHeader'

interface PlaceholderPageProps {
  title: string
  subtitle: string
  description: string
}

export function PlaceholderPage({ title, subtitle, description }: PlaceholderPageProps) {
  return (
    <>
      <PageHeader eyebrow="MULTICA HUB / 控制台" title={title} subtitle={subtitle} />
      <section className="card placeholder-card">
        <span className="placeholder-badge">阶段 2</span>
        <h2>{title}将在后续任务接入</h2>
        <p>{description}</p>
        <p className="placeholder-meta">公共壳、导航、路由与共享数据请求能力已经就绪。</p>
      </section>
    </>
  )
}
