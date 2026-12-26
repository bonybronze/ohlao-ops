import { HelpCircle } from "lucide-react"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"

export function NewAPITokenHelp({ kind = "cookie" }: { kind?: "api_key" | "cookie" | "access_token" }) {
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="inline-flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground"
        >
          <HelpCircle className="size-3" />
          如何获取？
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-80 text-xs" align="end">
        {kind === "api_key" ? (
          <>
            <p className="font-medium text-foreground">使用 NewAPI API Key (sk-...)</p>
            <ol className="mt-1 ml-4 list-decimal space-y-0.5 text-muted-foreground">
              <li>在 NewAPI「令牌」页面创建任意一个 <span className="font-mono text-foreground">sk-...</span> 令牌</li>
              <li>系统将通过 <span className="font-mono text-foreground">/v1/dashboard/billing/*</span> 与公开 <span className="font-mono">/api/pricing</span> 获取余额、消费和倍率</li>
              <li>免登录、无需 User ID、不会创建用户登录会话</li>
            </ol>
          </>
        ) : kind === "access_token" ? (
          <>
            <p className="font-medium text-foreground">获取系统访问令牌</p>
            <ol className="mt-1 ml-4 list-decimal space-y-0.5 text-muted-foreground">
              <li>在浏览器登录 NewAPI 站点，进入「个人设置」页</li>
              <li>找到「生成的系统访问令牌」区块并复制 32 位令牌</li>
            </ol>
            <p className="mt-2 font-medium text-foreground">获取 User ID</p>
            <p className="mt-1 text-muted-foreground">
              同页面顶部展示的用户数字 ID（需填入右侧 User ID 框）。
            </p>
          </>
        ) : (
          <>
            <p className="font-medium text-foreground">获取 Cookie</p>
            <ol className="mt-1 ml-4 list-decimal space-y-0.5 text-muted-foreground">
              <li>在浏览器登录 NewAPI 站点后按 F12 打开 DevTools</li>
              <li>在 Application → Cookies 复制 <span className="font-mono">session=...</span></li>
            </ol>
            <p className="mt-2 font-medium text-foreground">获取 User ID</p>
            <p className="mt-1 text-muted-foreground">
              在「个人设置」页查看用户数字 ID 并填入 User ID。
            </p>
          </>
        )}
      </PopoverContent>
    </Popover>
  )
}

export function Sub2APITokenHelp({ kind = "api_key" }: { kind?: "api_key" | "access_token" }) {
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="inline-flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground"
        >
          <HelpCircle className="size-3" />
          如何获取？
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-96 text-xs" align="end">
        {kind === "api_key" ? (
          <>
            <p className="font-medium text-foreground">使用 Sub2API API Key (sk-...)</p>
            <ol className="mt-1 ml-4 list-decimal space-y-0.5 text-muted-foreground">
              <li>在上游 Sub2API「API Keys」页生成一个 Key 并复制</li>
              <li>工作台通过 <span className="font-mono text-foreground">/v1/usage</span> 获取余额与消费，通过 <span className="font-mono text-foreground">/v1/sub2api/billing</span> 读取分组倍率</li>
              <li>完全免登录、无过期续期问题、适合长期稳定监控</li>
            </ol>
          </>
        ) : (
          <>
            <p className="font-medium text-foreground">获取 Access Token / Refresh Token</p>
            <ol className="mt-1 ml-4 list-decimal space-y-0.5 text-muted-foreground">
              <li>浏览器登录 Sub2API 站点后按 F12 打开 DevTools</li>
              <li>Application → Local Storage 复制 <span className="font-mono text-foreground">auth_token</span> 与 <span className="font-mono text-foreground">refresh_token</span></li>
            </ol>
          </>
        )}
      </PopoverContent>
    </Popover>
  )
}
