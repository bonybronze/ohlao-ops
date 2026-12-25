import * as React from 'react'

import { cn } from '@/lib/utils'

function Textarea({ className, ...props }: React.ComponentProps<'textarea'>) {
  return (
    <textarea
      data-slot="textarea"
      className={cn(
        'border-input placeholder:text-muted-foreground/75 focus-visible:border-ring focus-visible:ring-[var(--ops-state-focus)] aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 aria-invalid:border-destructive flex field-sizing-content min-h-16 w-full rounded-md border bg-[color-mix(in_srgb,var(--ops-surface-panel)_80%,var(--ops-surface-canvas-deep)_20%)] px-3 py-2 text-base transition-[color,border-color,box-shadow,background-color] outline-none focus-visible:ring-[3px] disabled:cursor-not-allowed disabled:border-border/60 disabled:bg-muted/55 disabled:text-muted-foreground md:text-sm',
        className,
      )}
      {...props}
    />
  )
}

export { Textarea }
