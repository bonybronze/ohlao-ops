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
        'peer group/switch focus-visible:ring-[var(--ops-state-focus)] relative inline-flex h-[1.2rem] w-8.5 shrink-0 cursor-pointer items-center rounded-[var(--ops-radius-control)] border-0 bg-[var(--ui-control-track)] shadow-[var(--ops-shadow-inset)] backdrop-blur-sm transition-[background,box-shadow] duration-[var(--ui-dur-deliberate)] ease-[var(--ui-ease-out-soft)] outline-none focus-visible:ring-[3px] disabled:cursor-not-allowed disabled:opacity-50 data-[state=checked]:bg-[linear-gradient(180deg,color-mix(in_srgb,var(--primary)_82%,var(--ui-on-accent)),var(--primary))] data-[state=checked]:shadow-[var(--ops-shadow-primary)]',
        className,
      )}
      {...props}
    >
      <SwitchPrimitive.Thumb
        data-slot="switch-thumb"
        className="pointer-events-none block size-4 rounded-[var(--ops-radius-control)] bg-[var(--ui-control-thumb)] shadow-[var(--ui-control-thumb-shadow)] ring-0 transition-[transform,width] duration-[var(--ui-dur-deliberate)] ease-[var(--ui-ease-spring-soft)] group-active/switch:w-[1.15rem] data-[state=checked]:translate-x-[calc(100%-1px)] data-[state=unchecked]:translate-x-0.5"
      />
    </SwitchPrimitive.Root>
  )
}

export { Switch }
