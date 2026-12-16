import { forwardRef, type ComponentPropsWithoutRef } from "react"
import { Link, useInRouterContext } from "react-router-dom"
import { withAppBase } from "@/lib/base-path"

export interface RouterSafeLinkProps extends Omit<ComponentPropsWithoutRef<"a">, "href"> {
  to: string
}

/**
 * 兼容无 Router 上下文（如单测或独立挂载）的链接组件：
 * 完整透传 ref、className 与 Radix Slot (`Button asChild`) 注入的所有 data/aria 属性。
 */
export const RouterSafeLink = forwardRef<HTMLAnchorElement, RouterSafeLinkProps>(
  function RouterSafeLink({ to, ...props }, ref) {
    const inRouter = useInRouterContext()
    if (inRouter) {
      return <Link ref={ref} to={to} {...props} />
    }
    return <a ref={ref} href={withAppBase(to)} {...props} />
  },
)
