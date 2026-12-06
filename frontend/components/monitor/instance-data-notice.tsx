import { ArrowLeft, Layers3 } from "lucide-react"
import { Link } from "react-router-dom"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"

export function InstanceDataNotice({ title, detail }: { title: string; detail: string }) {
  return (
    <Card className="ops-surface rounded-[var(--ui-panel-radius)] border py-0 shadow-none">
      <CardContent className="flex flex-col items-center justify-center gap-3 px-6 py-12 text-center">
        <span className="flex size-10 items-center justify-center rounded-[var(--ui-radius)] border border-brand/20 bg-brand/10 text-brand">
          <Layers3 className="size-5" aria-hidden="true" />
        </span>
        <div className="space-y-1">
          <h2 className="text-base font-semibold text-foreground">{title}</h2>
          <p className="max-w-xl text-sm leading-relaxed text-muted-foreground">{detail}</p>
        </div>
        <div className="flex flex-wrap items-center justify-center gap-2">
          <Badge variant="outline" className="border-brand/30 bg-brand/5 text-brand">
            副站实例隔离
          </Badge>
          <Badge variant="outline" className="text-muted-foreground">
            独立数据源
          </Badge>
        </div>
        <div className="mt-1 flex flex-wrap items-center justify-center gap-2">
          <Button
            asChild
            variant="outline"
            size="sm"
            className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
          >
            <Link to="/">
              <ArrowLeft className="size-3.5" />
              回到当前实例工作台
            </Link>
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}
