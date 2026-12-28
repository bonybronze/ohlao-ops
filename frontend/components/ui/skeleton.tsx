import { cn } from '@/lib/utils'

function Skeleton({ className, ...props }: React.ComponentProps<'div'>) {
  return (
    <div
      data-slot="skeleton"
      aria-hidden="true"
      className={cn('ui-skeleton ui-skel-block', className)}
      {...props}
    />
  )
}

export { Skeleton }
