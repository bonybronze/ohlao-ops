import * as React from 'react'
import * as TabsPrimitive from '@radix-ui/react-tabs'

import { useDualSpringIndicator } from '@/lib/ui-motion'
import { cn } from '@/lib/utils'

function Tabs({
  className,
  ...props
}: React.ComponentProps<typeof TabsPrimitive.Root>) {
  return (
    <TabsPrimitive.Root
      data-slot="tabs"
      className={cn('flex flex-col gap-2', className)}
      {...props}
    />
  )
}

function TabsList({
  className,
  children,
  ref,
  ...props
}: React.ComponentProps<typeof TabsPrimitive.List>) {
  const innerRef = React.useRef<HTMLDivElement>(null)
  useDualSpringIndicator(innerRef, { selector: '[data-state="active"]' })

  const setMergedRef = React.useCallback(
    (node: HTMLDivElement | null) => {
      innerRef.current = node
      if (typeof ref === 'function') {
        ref(node)
      } else if (ref && 'current' in ref) {
        ;(ref as React.MutableRefObject<HTMLDivElement | null>).current = node
      }
    },
    [ref],
  )

  return (
    <TabsPrimitive.List
      ref={setMergedRef}
      data-slot="tabs-list"
      className={cn(
        'ops-spring-track bg-muted/65 dark:bg-muted/35 text-muted-foreground inline-flex h-9 w-fit max-w-full items-center justify-start overflow-x-auto rounded-[var(--ui-radius)] border border-border/75 p-[3px] shadow-[var(--ops-shadow-track)] transition-colors duration-200',
        "[&[data-indicator-ready='true']_[data-slot='tabs-trigger'][data-state='active']]:border-transparent [&[data-indicator-ready='true']_[data-slot='tabs-trigger'][data-state='active']]:bg-transparent [&[data-indicator-ready='true']_[data-slot='tabs-trigger'][data-state='active']]:shadow-none",
        className,
      )}
      {...props}
    >
      <span
        aria-hidden="true"
        className="ops-spring-indicator rounded-[max(0px,calc(var(--ui-radius)-2px))] border border-border/75 bg-card shadow-[var(--ops-shadow-control)] dark:border-white/10 dark:bg-popover"
        style={{
          top: 'var(--ui-tab-indicator-y, 3px)',
          height: 'var(--ui-tab-indicator-h, calc(100% - 6px))',
        }}
      />
      {children}
    </TabsPrimitive.List>
  )
}

function TabsTrigger({
  className,
  ...props
}: React.ComponentProps<typeof TabsPrimitive.Trigger>) {
  return (
    <TabsPrimitive.Trigger
      data-slot="tabs-trigger"
      className={cn(
        "data-[state=active]:bg-card data-[state=active]:text-foreground data-[state=active]:font-semibold data-[state=active]:border-border/75 dark:data-[state=active]:border-white/10 dark:data-[state=active]:bg-popover focus-visible:border-ring focus-visible:ring-ring/25 focus-visible:outline-ring text-muted-foreground hover:text-foreground inline-flex h-[calc(100%-1px)] min-w-max flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-[max(0px,calc(var(--ui-radius)-2px))] border border-transparent px-2.5 py-1 text-sm font-medium whitespace-nowrap transition-[color,background-color,border-color,box-shadow,transform] focus-visible:ring-[3px] focus-visible:outline-1 disabled:pointer-events-none disabled:opacity-50 data-[state=active]:shadow-[var(--ops-shadow-control)] [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
        className,
      )}
      {...props}
    />
  )
}

function TabsContent({
  className,
  ...props
}: React.ComponentProps<typeof TabsPrimitive.Content>) {
  return (
    <TabsPrimitive.Content
      data-slot="tabs-content"
      className={cn('flex-1 outline-none', className)}
      {...props}
    />
  )
}

export { Tabs, TabsList, TabsTrigger, TabsContent }
