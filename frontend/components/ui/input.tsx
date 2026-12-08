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
        'file:text-foreground placeholder:text-muted-foreground selection:bg-primary selection:text-primary-foreground dark:bg-input/30 border-input h-9 w-full min-w-0 rounded-md border bg-transparent px-3 py-1 text-base shadow-xs transition-[color,box-shadow] outline-none file:inline-flex file:h-7 file:border-0 file:bg-transparent file:text-sm file:font-medium disabled:pointer-events-none disabled:cursor-not-allowed disabled:opacity-50 md:text-sm',
        'focus-visible:border-ring focus-visible:ring-ring/50 focus-visible:ring-[3px]',
        'aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 aria-invalid:border-destructive',
        className,
      )}
      {...props}
    />
  )
}

export { Input }
