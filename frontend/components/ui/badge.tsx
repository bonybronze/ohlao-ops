import * as React from 'react'
import { Slot } from '@radix-ui/react-slot'
import { cva, type VariantProps } from 'class-variance-authority'

import { cn } from '@/lib/utils'

const badgeVariants = cva(
  'inline-flex items-center justify-center ops-badge-radius border px-2 py-[2px] ops-text-2xs leading-[1.35] font-medium tracking-[0.01em] w-fit whitespace-nowrap shrink-0 [&>svg]:size-3 gap-1.5 [&>svg]:pointer-events-none focus-visible:border-ring focus-visible:ring-[var(--ops-state-focus)] focus-visible:ring-[3px] aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 aria-invalid:border-destructive transition-[color,background-color,border-color,box-shadow] overflow-hidden',
  {
    variants: {
      variant: {
        default:
          'border-primary/20 bg-primary text-primary-foreground [a&]:hover:bg-primary/90',
        secondary:
          'border-border/75 bg-secondary/85 text-secondary-foreground [a&]:hover:bg-[var(--ops-state-hover)]',
        destructive:
          'border-destructive/25 bg-destructive text-white [a&]:hover:bg-destructive/90 focus-visible:ring-destructive/20 dark:focus-visible:ring-destructive/40 dark:bg-destructive/75',
        outline:
          'border-border/80 bg-card/80 text-foreground/90 shadow-[inset_0_1px_0_rgba(255,255,255,0.65)] dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.06)] [a&]:hover:bg-[var(--ops-state-hover)] [a&]:hover:text-foreground',
        success:
          'border-success/25 bg-success/[0.09] text-success shadow-[inset_0_1px_0_rgba(255,255,255,0.75),0_1px_2px_rgba(16,185,129,0.07)] dark:border-success/28 dark:bg-success/[0.14]  dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.08)]',
        warning:
          'border-warning/28 bg-warning/[0.10] text-warning shadow-[inset_0_1px_0_rgba(255,255,255,0.72),0_1px_2px_rgba(245,158,11,0.07)] dark:border-warning/30 dark:bg-warning/[0.15]  dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.08)]',
        danger:
          'border-danger/28 bg-danger/[0.09] text-danger shadow-[inset_0_1px_0_rgba(255,255,255,0.68),0_1px_2px_rgba(220,38,38,0.07)] dark:border-danger/35 dark:bg-danger/[0.16] dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.08)]',
        info:
          'border-brand/25 bg-brand/[0.09] text-brand shadow-[inset_0_1px_0_rgba(255,255,255,0.72),0_1px_2px_rgba(0,102,214,0.07)] dark:border-brand/32 dark:bg-brand/[0.16] dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.08)]',
      },
    },
    defaultVariants: {
      variant: 'default',
    },
  },
)

function Badge({
  className,
  variant,
  asChild = false,
  ...props
}: React.ComponentProps<'span'> &
  VariantProps<typeof badgeVariants> & { asChild?: boolean }) {
  const Comp = asChild ? Slot : 'span'

  return (
    <Comp
      data-slot="badge"
      className={cn(badgeVariants({ variant }), className)}
      {...props}
    />
  )
}

export { Badge, badgeVariants }
