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
        'peer data-[state=checked]:bg-primary data-[state=unchecked]:bg-muted-foreground/28 dark:data-[state=unchecked]:bg-white/15 focus-visible:border-ring focus-visible:ring-[var(--ops-state-focus)] inline-flex h-[1.2rem] w-8.5 shrink-0 cursor-pointer items-center rounded-full border border-black/8 dark:border-white/10 shadow-[inset_0_1px_2px_rgba(15,23,42,0.16)] transition-colors outline-none focus-visible:ring-[3px] disabled:cursor-not-allowed disabled:opacity-50',
        className,
      )}
      {...props}
    >
      <SwitchPrimitive.Thumb
        data-slot="switch-thumb"
        className="bg-white pointer-events-none block size-4 rounded-full shadow-[0_1px_2.5px_rgba(15,23,42,0.28)] ring-0 transition-transform data-[state=checked]:translate-x-[calc(100%-1px)] data-[state=unchecked]:translate-x-0.5"
      />
    </SwitchPrimitive.Root>
  )
}

export { Switch }
