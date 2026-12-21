import { ArrowRight, Database, Server, ShieldCheck } from "lucide-react"
import { Link } from "react-router-dom"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { openMainInstanceConfigDialog, useOptionalAddOwnedSite } from "@/lib/add-owned-site-context"

export function Sub2APIRequiredNotice({
  feature,
  description,
}: {
  feature: string
  description?: string
}) {
  const addOwnedSite = useOptionalAddOwnedSite()
  return (
    <Card className="ops-surface rounded-[var(--ui-panel-radius)] border py-0">
      <CardContent className="flex flex-col items-center justify-center gap-3 px-6 py-12 text-center">
        <span className="flex size-10 items-center justify-center rounded-[var(--ui-radius)] border border-brand/20 bg-brand/10 text-brand">
          <Database className="size-5" aria-hidden="true" />
        </span>
        <div className="space-y-1">
          <h2 className="text-base font-semibold text-foreground">{`${feature}需接入主站数据源`}</h2>
          <p className="max-w-xl text-sm leading-relaxed text-muted-foreground">
            {description || "当前为「纯上游监控模式」；接入 Sub2API 主站或添加 NewAPI 实例后即可解锁对应联动能力。"}
          </p>
        </div>
        <div className="flex flex-wrap items-center justify-center gap-2">
          <Badge variant="outline" className="border-brand/30 bg-brand/5 text-brand">
            通用模式运行中
          </Badge>
          <Badge variant="outline" className="text-muted-foreground">
            可选增强联动
          </Badge>
        </div>
        <div className="mt-1 flex flex-wrap items-center justify-center gap-2">
          {addOwnedSite ? (
            <>
              <Button
                type="button"
                size="sm"
                className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
                onClick={() => openMainInstanceConfigDialog()}
              >
                <Database className="size-3.5" />
                配置 Sub2API 主站
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
                onClick={addOwnedSite.openAddSite}
              >
                <Server className="size-3.5" />
                添加 NewAPI 实例
              </Button>
            </>
          ) : (
            <Button asChild size="sm" className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs">
              <Link to="/settings">
                <Database className="size-3.5" />
                前往配置主站联动
                <ArrowRight className="size-3.5" />
              </Link>
            </Button>
          )}
          <Button
            asChild
            variant="outline"
            size="sm"
            className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
          >
            <Link to="/channels">
              <ShieldCheck className="size-3.5" />
              管理上游渠道
            </Link>
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}
