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
        'ops-spring-track bg-transparent text-muted-foreground inline-flex h-9 w-fit max-w-full items-center justify-start overflow-x-auto rounded-[calc(var(--ops-radius-control)+3px)] border-0 p-[2px] transition-colors duration-[var(--ops-dur-normal)]',
        "[&[data-indicator-ready='true']_[data-slot='tabs-trigger'][data-state='active']]:border-transparent [&[data-indicator-ready='true']_[data-slot='tabs-trigger'][data-state='active']]:bg-transparent [&[data-indicator-ready='true']_[data-slot='tabs-trigger'][data-state='active']]:shadow-none",
        className,
      )}
      {...props}
    >
      <span
        aria-hidden="true"
        className="ops-spring-indicator rounded-[var(--ops-radius-control)] border border-[var(--ui-btn-border,var(--ops-base-border))] bg-[image:var(--ui-btn-bg)] bg-[var(--ops-surface-panel)] shadow-[var(--ui-btn-shadow,var(--ui-control-thumb-shadow))]"
        style={{
          top: 'var(--ui-tab-indicator-y, 2px)',
          height: 'var(--ui-tab-indicator-h, calc(100% - 4px))',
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
        "data-[state=active]:border-[var(--ui-btn-border,var(--ops-base-border))] data-[state=active]:bg-[image:var(--ui-btn-bg)] data-[state=active]:bg-[var(--ops-surface-panel)] data-[state=active]:text-[var(--ops-text-strong)] data-[state=active]:font-medium focus-visible:border-ring focus-visible:ring-[var(--ops-state-focus)] focus-visible:outline-ring text-muted-foreground hover:text-foreground inline-flex h-[calc(100%-1px)] min-w-max flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-[var(--ops-radius-control)] border border-transparent px-3 py-1 text-sm font-normal whitespace-nowrap transition-[color,background-color,border-color,box-shadow,transform] focus-visible:ring-[3px] focus-visible:outline-1 disabled:pointer-events-none disabled:text-muted-foreground/65 data-[state=active]:shadow-[var(--ui-btn-shadow,var(--ui-control-thumb-shadow))] [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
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
