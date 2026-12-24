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
        'peer group/switch focus-visible:ring-[var(--ops-state-focus)] relative inline-flex h-[1.2rem] w-8.5 shrink-0 cursor-pointer items-center rounded-[var(--ops-radius-control)] border-0 bg-[linear-gradient(180deg,color-mix(in_srgb,var(--foreground)_10%,transparent),color-mix(in_srgb,var(--foreground)_16%,transparent))] shadow-[inset_0_1px_2px_rgba(15,23,42,0.14),inset_0_-1px_0_rgba(255,255,255,0.45)] backdrop-blur-sm transition-[background,box-shadow] duration-500 ease-[cubic-bezier(.25,.8,.35,1)] outline-none focus-visible:ring-[3px] disabled:cursor-not-allowed disabled:opacity-50 dark:bg-[linear-gradient(180deg,rgba(255,255,255,0.10),rgba(255,255,255,0.16))] dark:shadow-[inset_0_1px_2px_rgba(0,0,0,0.45),inset_0_-1px_0_rgba(255,255,255,0.07)] data-[state=checked]:bg-[linear-gradient(180deg,color-mix(in_srgb,var(--primary)_82%,white),var(--primary))] data-[state=checked]:shadow-[inset_0_1px_0_rgba(255,255,255,0.35),inset_0_-1px_2px_rgba(15,23,42,0.18),0_2px_8px_-2px_color-mix(in_srgb,var(--primary)_55%,transparent)]',
        className,
      )}
      {...props}
    >
      <SwitchPrimitive.Thumb
        data-slot="switch-thumb"
        className="pointer-events-none block size-4 rounded-[var(--ops-radius-control)] bg-[linear-gradient(180deg,#ffffff,#eef1f6)] shadow-[inset_0_1px_0_rgba(255,255,255,0.9),inset_0_-1px_1px_rgba(15,23,42,0.08),0_1px_2px_rgba(15,23,42,0.18),0_3px_6px_-2px_rgba(15,23,42,0.22)] ring-0 transition-[transform,width] duration-500 ease-[cubic-bezier(.34,1.35,.4,1)] group-active/switch:w-[1.15rem] data-[state=checked]:translate-x-[calc(100%-1px)] data-[state=unchecked]:translate-x-0.5 dark:bg-[linear-gradient(180deg,#f4f6fa,#d7dce6)]"
      />
    </SwitchPrimitive.Root>
  )
}

export { Switch }
