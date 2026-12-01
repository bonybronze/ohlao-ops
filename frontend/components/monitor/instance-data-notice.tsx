import { ArrowLeft, Layers3 } from "lucide-react"
import { Link } from "react-router-dom"
import { Card, CardContent } from "@/components/ui/card"

export function InstanceDataNotice({ title, detail }: { title: string; detail: string }) {
  return (
    <Card className="ops-surface border shadow-none">
      <CardContent className="flex flex-col items-center justify-center gap-3 px-6 py-14 text-center">
        <span className="flex size-10 items-center justify-center rounded-full bg-brand/10 text-brand">
          <Layers3 className="size-5" />
        </span>
        <div>
          <p className="font-semibold text-foreground">{title}</p>
          <p className="mt-1 max-w-xl text-sm text-muted-foreground">{detail}</p>
        </div>
        <Link
          to="/"
          className="inline-flex h-8 items-center gap-1.5 rounded-md border border-border px-3 text-xs font-medium text-foreground transition-colors hover:border-brand/40 hover:bg-brand/5"
        >
          <ArrowLeft className="size-3.5" />
          回到当前实例工作台
        </Link>
      </CardContent>
    </Card>
  )
}
