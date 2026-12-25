import * as React from 'react'

import { cn } from '@/lib/utils'

function Input({ className, type, onWheel, ...props }: React.ComponentProps<'input'>) {
  const handleWheel: React.WheelEventHandler<HTMLInputElement> = (event) => {
    if (type === 'number' && document.activeElement === event.currentTarget) {
      // 防止滚动长配置页时误触鼠标滚轮意外篡改倍率、毛利红线或冷却秒数
      event.currentTarget.blur()
    }
    onWheel?.(event)
  }

  return (
    <input
      type={type}
      data-slot="input"
      onWheel={handleWheel}
      className={cn(
        'file:text-foreground placeholder:text-muted-foreground/75 selection:bg-primary selection:text-primary-foreground border-input h-9 w-full min-w-0 rounded-md border bg-[color-mix(in_srgb,var(--ops-surface-panel)_80%,var(--ops-surface-canvas-deep)_20%)] px-3 py-1 text-base transition-[color,border-color,box-shadow,background-color] outline-none file:inline-flex file:h-7 file:border-0 file:bg-transparent file:text-sm file:font-medium disabled:pointer-events-none disabled:cursor-not-allowed disabled:border-border/60 disabled:bg-muted/55 disabled:text-muted-foreground md:text-sm',
        'focus-visible:border-ring focus-visible:ring-[var(--ops-state-focus)] focus-visible:ring-[3px]',
        'aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 aria-invalid:border-destructive',
        className,
      )}
      {...props}
    />
  )
}

export { Input }
