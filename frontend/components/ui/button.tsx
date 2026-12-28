import * as React from 'react'
import { Slot } from '@radix-ui/react-slot'
import { cva, type VariantProps } from 'class-variance-authority'

import { cn } from '@/lib/utils'

const buttonVariants = cva(
  "ops-btn ops-button-motion inline-flex cursor-pointer items-center justify-center gap-2 whitespace-nowrap rounded-md text-sm font-medium tracking-[-0.005em] transition-[color,background-color,border-color,box-shadow,opacity,transform] disabled:pointer-events-none disabled:cursor-not-allowed disabled:shadow-none [&_svg]:pointer-events-none [&_svg:not([class*='size-'])]:size-4 shrink-0 [&_svg]:shrink-0 outline-none focus-visible:border-ring focus-visible:ring-[var(--ops-state-focus)] focus-visible:ring-[3px] aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 aria-invalid:border-destructive",
  {
    variants: {
      variant: {
        default: 'bg-primary text-primary-foreground hover:bg-primary/92 disabled:bg-primary/45 disabled:text-primary-foreground/75',
        destructive:
          'bg-destructive text-white hover:bg-destructive/92 focus-visible:ring-destructive/25 dark:focus-visible:ring-destructive/40 dark:bg-destructive/85 disabled:bg-destructive/45 disabled:text-white/75',
        outline:
          'border border-[var(--ui-btn-border,color-mix(in_srgb,var(--ops-text-default)_16%,transparent))] bg-[image:var(--ui-btn-bg)] font-medium text-[var(--ops-text-strong)] shadow-[var(--ops-shadow-control)] hover:border-[var(--ui-btn-border-hover,color-mix(in_srgb,var(--ops-text-default)_24%,transparent))] hover:bg-[image:var(--ui-btn-bg-hover)] hover:shadow-[var(--ui-btn-shadow-hover,var(--ops-shadow-control))] disabled:border-border/60 disabled:bg-muted/45 disabled:text-muted-foreground/75',
        secondary:
          'border border-[var(--ui-btn-border,color-mix(in_srgb,var(--ops-text-default)_14%,transparent))] bg-[image:var(--ui-btn-bg)] font-medium text-[var(--ops-text-strong)] shadow-[var(--ops-shadow-control)] hover:border-[var(--ui-btn-border-hover,color-mix(in_srgb,var(--ops-text-default)_22%,transparent))] hover:bg-[image:var(--ui-btn-bg-hover)] hover:shadow-[var(--ui-btn-shadow-hover,var(--ops-shadow-control))] disabled:border-border/60 disabled:bg-muted/45 disabled:text-muted-foreground/75',
        ghost:
          'hover:bg-[var(--ops-state-hover)] hover:text-foreground disabled:text-muted-foreground/65 dark:hover:bg-[var(--ops-state-hover)]',
        link: 'text-primary underline-offset-4 hover:underline disabled:text-muted-foreground/65',
      },
      size: {
        default: 'h-9 px-4 py-2 has-[>svg]:px-3',
        sm: 'h-8 rounded-md gap-1.5 px-3 has-[>svg]:px-2.5',
        lg: 'h-10 rounded-md px-6 has-[>svg]:px-4',
        icon: 'size-9',
        'icon-sm': 'size-8',
        'icon-lg': 'size-10',
      },
    },
    defaultVariants: {
      variant: 'default',
      size: 'default',
    },
  },
)

function Button({
  className,
  variant,
  size,
  asChild = false,
  ...props
}: React.ComponentProps<'button'> &
  VariantProps<typeof buttonVariants> & {
    asChild?: boolean
  }) {
  const Comp = asChild ? Slot : 'button'

  return (
    <Comp
      data-slot="button"
      data-variant={variant ?? 'default'}
      className={cn(buttonVariants({ variant, size, className }))}
      {...props}
    />
  )
}

export { Button, buttonVariants }
