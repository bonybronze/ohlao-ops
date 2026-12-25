import * as React from 'react'
import * as SwitchPrimitive from '@radix-ui/react-switch'

import { cn } from '@/lib/utils'

function Switch({
  className,
  ...props
}: React.ComponentProps<typeof SwitchPrimitive.Root>) {
  return (
    <SwitchPrimitive.Root
      data-slot="switch"
      className={cn(
        'peer group/switch focus-visible:ring-[var(--ops-state-focus)] relative inline-flex h-[20px] w-[36px] shrink-0 cursor-pointer items-center rounded-full border-0 bg-[var(--ops-switch-track)] p-[2px] ring-1 ring-inset ring-[var(--ops-switch-track-ring)] transition-[background-color,box-shadow] duration-200 ease-out outline-none focus-visible:ring-[3px] disabled:cursor-not-allowed disabled:bg-muted/70 disabled:ring-border/50 data-[state=checked]:bg-primary data-[state=checked]:ring-black/10 dark:data-[state=checked]:ring-white/10',
        className,
      )}
      {...props}
    >
      <SwitchPrimitive.Thumb
        data-slot="switch-thumb"
        className="pointer-events-none block size-[16px] rounded-full bg-[var(--ops-switch-thumb)] shadow-[var(--ops-switch-thumb-shadow)] ring-0 transition-transform duration-200 ease-out data-[state=checked]:translate-x-[16px] data-[state=unchecked]:translate-x-0"
      />
    </SwitchPrimitive.Root>
  )
}

export { Switch }
