import { ArrowRight, Database, ShieldCheck } from "lucide-react"
import { Link } from "react-router-dom"
import { UiBadge, UiEmptyState } from "@ai-design-system/react/core"
import { Button } from "@/components/ui/button"

export function Sub2APIRequiredNotice({
  feature,
  description,
}: {
  feature: string
  description?: string
}) {
  return (
    <div className="ops-panel p-6">
      <UiEmptyState
        illustration="offline"
        title={`${feature}需接入主站数据源`}
        description={
          description ||
          "当前处于「纯上游监控模式」，所有上游渠道余额、倍率变化监控与多渠道告警均已可独立运行。接入 Sub2API 主站 PostgreSQL / Admin API 后，将自动解锁本页全部能力。"
        }
      >
        <div className="mt-2 flex flex-wrap items-center justify-center gap-2">
          <UiBadge tone="info">通用模式运行中</UiBadge>
          <UiBadge tone="neutral">可选增强联动</UiBadge>
        </div>
        <div className="mt-4 flex flex-wrap items-center justify-center gap-2">
          <Button asChild size="sm" className="gap-1.5">
            <Link to="/settings">
              <Database className="size-3.5" />
              前往配置主站联动
              <ArrowRight className="size-3.5" />
            </Link>
          </Button>
          <Button asChild variant="outline" size="sm" className="gap-1.5">
            <Link to="/channels">
              <ShieldCheck className="size-3.5" />
              管理上游渠道
            </Link>
          </Button>
        </div>
      </UiEmptyState>
    </div>
  )
}
