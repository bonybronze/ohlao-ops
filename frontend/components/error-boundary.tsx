import { Component, type ErrorInfo, type ReactNode } from "react"
import { AlertTriangle, RefreshCw, RotateCcw } from "lucide-react"
import { Button } from "@/components/ui/button"

const CHUNK_RELOAD_GUARD_KEY = "ohlao_ops_chunk_reload"

interface Props {
  children: ReactNode
}

interface State {
  error: Error | null
}

function isChunkLoadFailure(error: Error): boolean {
  const msg = error.message || ""
  return (
    /Failed to fetch dynamically imported module/i.test(msg) ||
    /Importing a module script failed/i.test(msg) ||
    /Loading chunk [\w-]+ failed/i.test(msg)
  )
}

export class WorkspaceErrorBoundary extends Component<Props, State> {
  state: State = { error: null }

  static getDerivedStateFromError(error: Error): State {
    return { error }
  }

  componentDidCatch(error: Error, _info: ErrorInfo) {
    if (typeof window === "undefined" || !isChunkLoadFailure(error)) {
      return
    }
    try {
      const currentTarget = `${window.location.pathname}${window.location.search}`
      const lastReloaded = window.sessionStorage.getItem(CHUNK_RELOAD_GUARD_KEY)
      if (lastReloaded !== currentTarget) {
        window.sessionStorage.setItem(CHUNK_RELOAD_GUARD_KEY, currentTarget)
        window.location.reload()
      }
    } catch {
      // Ignore storage access restrictions and fall back to manual recovery UI.
    }
  }

  private handleReset = () => {
    this.setState({ error: null })
  }

  private handleReload = () => {
    if (typeof window !== "undefined") {
      try {
        window.sessionStorage.removeItem(CHUNK_RELOAD_GUARD_KEY)
      } catch {
        // ignore
      }
      window.location.reload()
    }
  }

  render() {
    if (!this.state.error) {
      return this.props.children
    }

    return (
      <div className="flex min-h-[60vh] w-full items-center justify-center p-4">
        <div
          role="alert"
          className="ops-panel w-full max-w-lg space-y-4 p-6 text-foreground"
        >
          <div className="flex items-start gap-3">
            <span className="flex size-10 shrink-0 items-center justify-center rounded-lg border border-destructive/30 bg-destructive/10 text-destructive">
              <AlertTriangle className="size-5" />
            </span>
            <div className="min-w-0 space-y-1">
              <h2 className="text-base font-semibold tracking-tight">工作台视图加载异常</h2>
              <p className="text-xs text-muted-foreground">
                可能由版本刚升级引发静态资源更新，或当前视图遇到了未捕获的运行错误。
              </p>
            </div>
          </div>

          <div className="rounded-md border border-border bg-muted/40 px-3 py-2 font-mono text-xs text-muted-foreground break-words">
            {this.state.error.message || "未知前端渲染错误"}
          </div>

          <div className="flex flex-wrap items-center justify-end gap-2 pt-1">
            <Button type="button" variant="outline" size="sm" onClick={this.handleReset}>
              <RotateCcw className="mr-1.5 size-3.5" />
              重试渲染
            </Button>
            <Button type="button" size="sm" onClick={this.handleReload}>
              <RefreshCw className="mr-1.5 size-3.5" />
              刷新工作台
            </Button>
          </div>
        </div>
      </div>
    )
  }
}
