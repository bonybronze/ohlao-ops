import { useCallback, useEffect, useState } from "react"
import { RefreshCw, ShieldCheck } from "lucide-react"
import { UiBadge } from "@ai-design-system/react/core"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { DataPagination } from "@/components/ui/data-pagination"
import { SearchInput } from "@/components/ui/search-input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { fetchOperationAuditLogs } from "@/features/security/api"
import { dateTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import type { OperationAuditLogPage } from "@/lib/api-types"

const ACTION_FILTERS = [
  { value: "all", label: "全部操作" },
  { value: "auth.*", label: "登录与 2FA" },
  { value: "key.*", label: "密钥与查看明文" },
  { value: "channel.*", label: "渠道与充值兑换" },
  { value: "scheduler.*", label: "分组与调度" },
  { value: "autopilot.*", label: "智能调控" },
  { value: "pricing.*", label: "模型定价" },
  { value: "settings.*", label: "系统配置" },
  { value: "backup.*", label: "数据备份" },
]

export function OperationAuditPanel() {
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [actionFilter, setActionFilter] = useState("all")
  const [statusFilter, setStatusFilter] = useState("all")
  const [query, setQuery] = useState("")
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [data, setData] = useState<OperationAuditLogPage | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const res = await fetchOperationAuditLogs({
        page,
        pageSize,
        action: actionFilter === "all" ? undefined : actionFilter,
        status: statusFilter === "all" ? undefined : statusFilter,
        q: query.trim() || undefined,
      })
      setData(res)
    } catch (err) {
      setError(err instanceof Error ? err.message : "加载操作审计日志失败")
    } finally {
      setLoading(false)
    }
  }, [actionFilter, page, pageSize, query, statusFilter])

  useEffect(() => {
    void load()
  }, [load])

  const items = data?.items ?? []

  return (
    <Card className="ops-surface ops-panel-radius border shadow-none">
      <CardHeader className="flex flex-col gap-2.5 border-b border-border/60 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex items-center gap-2">
          <ShieldCheck className="size-4 text-brand" />
          <CardTitle className="text-sm font-semibold">OPS 管理端操作审计日志</CardTitle>
          <UiBadge variant="quiet" mono>{data?.total ?? 0}</UiBadge>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <SearchInput
            value={query}
            onChange={(next) => {
              setQuery(next)
              setPage(1)
            }}
            placeholder="搜动作 / 路径 / IP"
            className="w-full sm:w-56"
          />
          <Select
            value={actionFilter}
            onValueChange={(next) => {
              setActionFilter(next)
              setPage(1)
            }}
          >
            <SelectTrigger className="h-9 w-36 text-xs" aria-label="按操作类型筛选审计日志">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {ACTION_FILTERS.map((opt) => (
                <SelectItem key={opt.value} value={opt.value}>
                  {opt.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select
            value={statusFilter}
            onValueChange={(next) => {
              setStatusFilter(next)
              setPage(1)
            }}
          >
            <SelectTrigger className="h-9 w-28 text-xs" aria-label="按结果状态筛选审计日志">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">全部结果</SelectItem>
              <SelectItem value="success">成功</SelectItem>
              <SelectItem value="failed">失败/拒绝</SelectItem>
            </SelectContent>
          </Select>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-9 gap-1.5 text-xs"
            disabled={loading}
            onClick={() => void load()}
          >
            <RefreshCw className={cn("size-3.5", loading && "animate-spin")} />
            刷新
          </Button>
        </div>
      </CardHeader>
      <CardContent className="space-y-3 p-4">
        {error ? (
          <p className="rounded-md border border-danger/35 bg-danger/10 px-3 py-2 text-xs text-danger" role="alert">
            {error}
          </p>
        ) : null}

        <div className="min-w-0 overflow-x-auto ops-radius border border-border">
          <Table className="w-full min-w-[780px] table-fixed" ariaLabel="OPS 操作审计日志">
            <colgroup>
              <col className="w-[16%]" />
              <col className="w-[14%]" />
              <col className="w-[16%]" />
              <col className="w-[28%]" />
              <col className="w-[14%]" />
              <col className="w-[12%]" />
            </colgroup>
            <TableHeader className="bg-muted/35">
              <TableRow>
                <TableHead>时间</TableHead>
                <TableHead>操作人 / 角色</TableHead>
                <TableHead>动作</TableHead>
                <TableHead>摘要与接口</TableHead>
                <TableHead>来源 IP</TableHead>
                <TableHead className="text-right">结果</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {loading && items.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={6} className="h-24 text-center text-xs text-muted-foreground">
                    加载审计日志中…
                  </TableCell>
                </TableRow>
              ) : items.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={6} className="h-24 text-center text-xs text-muted-foreground">
                    暂无匹配的 OPS 操作审计记录
                  </TableCell>
                </TableRow>
              ) : (
                items.map((item) => (
                  <TableRow key={item.id}>
                    <TableCell className="whitespace-nowrap font-mono text-xs text-muted-foreground">
                      {dateTime(item.created_at)}
                    </TableCell>
                    <TableCell>
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="truncate text-xs font-medium text-foreground">{item.actor || "unknown"}</span>
                        <UiBadge variant="quiet">
                          {item.actor_role === "viewer" ? "只读" : "管理员"}
                        </UiBadge>
                      </div>
                    </TableCell>
                    <TableCell>
                      <UiBadge
                        variant="dot"
                        tone={
                          !item.success
                            ? "danger"
                            : item.action === "key.reveal" || item.action.startsWith("auth.totp")
                              ? "warning"
                              : "accent"
                        }
                        mono
                      >
                        {item.action}
                      </UiBadge>
                    </TableCell>
                    <TableCell className="whitespace-normal">
                      <p className="truncate text-xs font-medium text-foreground" title={item.summary}>
                        {item.summary}
                      </p>
                      <p className="truncate font-mono text-xs text-muted-foreground" title={`${item.method} ${item.path}`}>
                        {item.method} {item.path}
                      </p>
                    </TableCell>
                    <TableCell className="truncate font-mono text-xs text-muted-foreground" title={item.client_ip}>
                      {item.client_ip || "—"}
                    </TableCell>
                    <TableCell className="text-right">
                      <UiBadge variant="dot" tone={item.success ? "success" : "danger"} mono>
                        {item.status_code}
                      </UiBadge>
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </div>

        <DataPagination
          page={data?.page ?? page}
          pageSize={data?.page_size ?? pageSize}
          total={data?.total ?? 0}
          pageSizeOptions={[20, 50, 100]}
          onPageChange={setPage}
          onPageSizeChange={(next) => {
            setPageSize(next)
            setPage(1)
          }}
          itemLabel="条审计记录"
          className="border-t-0 px-0 py-0"
        />
      </CardContent>
    </Card>
  )
}
