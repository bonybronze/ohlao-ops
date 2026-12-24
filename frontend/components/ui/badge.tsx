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
          'border-[color-mix(in_srgb,var(--ops-text-default)_22%,transparent)] bg-[var(--ops-surface-raised)] font-semibold text-[var(--ops-text-strong)] [a&]:hover:bg-[var(--ops-state-hover-strong)]',
        destructive:
          'border-destructive/25 bg-destructive text-white [a&]:hover:bg-destructive/90 focus-visible:ring-destructive/20 dark:focus-visible:ring-destructive/40 dark:bg-destructive/75',
        outline:
          'border-border/80 bg-card/80 text-foreground/90 shadow-[inset_0_1px_0_rgba(255,255,255,0.65)] dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.06)] [a&]:hover:bg-[var(--ops-state-hover)] [a&]:hover:text-foreground',
        success:
          'border-[var(--ops-status-success-border)] bg-[var(--ops-status-success-bg)] font-semibold text-[var(--ops-status-success-fg)]',
        warning:
          'border-[var(--ops-status-warning-border)] bg-[var(--ops-status-warning-bg)] font-semibold text-[var(--ops-status-warning-fg)]',
        danger:
          'border-[var(--ops-status-danger-border)] bg-[var(--ops-status-danger-bg)] font-semibold text-[var(--ops-status-danger-fg)]',
        info:
          'border-[var(--ops-status-info-border)] bg-[var(--ops-status-info-bg)] font-semibold text-[var(--ops-status-info-fg)]',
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
