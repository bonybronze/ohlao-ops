"use client"

import { useCallback, useEffect, useRef, useState } from "react"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { buttonVariants } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { cn } from "@/lib/utils"

interface ConfirmOptions {
  title: string
  description?: string
  confirmLabel?: string
  cancelLabel?: string
  destructive?: boolean
  /** 高危不可逆操作刻意摩擦：要求用户输入指定目标名后才解锁确认按钮 */
  requireText?: string
  requireTextHint?: string
}

interface ConfirmState extends ConfirmOptions {
  open: boolean
}

/**
 * useConfirm 把命令式 window.confirm 抽象成一个 Promise<boolean>。
 *
 *   const { confirm, dialog } = useConfirm()
 *   if (await confirm({ title: "..." })) doStuff()
 *
 * 调用方需要把 `dialog` 渲染在组件树里（一般放在根 JSX 末尾）。
 * Promise 在用户点击确认 / 取消 / 关闭弹窗时 resolve。
 */
export type ConfirmFn = ReturnType<typeof useConfirm>["confirm"]

export function useConfirm() {
  const [state, setState] = useState<ConfirmState>({ open: false, title: "" })
  const [typedText, setTypedText] = useState("")
  const resolverRef = useRef<((ok: boolean) => void) | null>(null)

  useEffect(() => {
    return () => {
      resolverRef.current?.(false)
      resolverRef.current = null
    }
  }, [])

  const confirm = useCallback((opts: ConfirmOptions) => {
    return new Promise<boolean>((resolve) => {
      resolverRef.current?.(false)
      resolverRef.current = resolve
      setTypedText("")
      setState({ ...opts, open: true })
    })
  }, [])

  const finish = useCallback((ok: boolean) => {
    const r = resolverRef.current
    resolverRef.current = null
    setTypedText("")
    setState((s) => ({ ...s, open: false }))
    r?.(ok)
  }, [])

  const requiredTarget = state.requireText?.trim() ?? ""
  const canConfirm = !requiredTarget || typedText.trim() === requiredTarget

  const dialog = (
    <AlertDialog
      open={state.open}
      onOpenChange={(o) => {
        if (!o) finish(false)
      }}
    >
      <AlertDialogContent className="overscroll-contain">
        <AlertDialogHeader>
          <AlertDialogTitle>{state.title}</AlertDialogTitle>
          {state.description ? (
            <AlertDialogDescription>{state.description}</AlertDialogDescription>
          ) : null}
        </AlertDialogHeader>
        {requiredTarget ? (
          <div className="space-y-1.5">
            <p className="text-xs text-muted-foreground">
              {state.requireTextHint ?? `请输入「${requiredTarget}」以确认此不可逆操作`}
            </p>
            <Input
              value={typedText}
              onChange={(event) => setTypedText(event.target.value)}
              onKeyDown={(event) => {
                if (event.nativeEvent.isComposing || event.keyCode === 229) return
                if (event.key === "Enter" && canConfirm) {
                  event.preventDefault()
                  finish(true)
                }
              }}
              placeholder={requiredTarget}
              aria-label={`输入 ${requiredTarget} 确认操作`}
              autoComplete="off"
              className="font-mono text-xs"
            />
          </div>
        ) : null}
        <AlertDialogFooter>
          <AlertDialogCancel onClick={() => finish(false)}>
            {state.cancelLabel ?? "取消"}
          </AlertDialogCancel>
          <AlertDialogAction
            disabled={!canConfirm}
            className={cn(
              state.destructive && buttonVariants({ variant: "destructive" }),
            )}
            onClick={(event) => {
              if (!canConfirm) {
                event.preventDefault()
                return
              }
              finish(true)
            }}
          >
            {state.confirmLabel ?? "确认"}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )

  return { confirm, dialog }
}
