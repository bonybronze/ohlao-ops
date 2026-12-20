import { useTheme } from 'next-themes'
import { Toaster as Sonner, ToasterProps } from 'sonner'

const Toaster = ({
  position = 'top-center',
  offset = { top: 68 },
  mobileOffset = { top: 68 },
  duration = 2500,
  visibleToasts = 3,
  ...props
}: ToasterProps) => {
  const { theme = 'system' } = useTheme()

  return (
    <Sonner
      theme={theme as ToasterProps['theme']}
      position={position}
      offset={offset}
      mobileOffset={mobileOffset}
      duration={duration}
      visibleToasts={visibleToasts}
      className="toaster group"
      style={
        {
          '--normal-bg': 'var(--popover)',
          '--normal-text': 'var(--popover-foreground)',
          '--normal-border': 'var(--ops-surface-border)',
          '--border-radius': 'var(--ui-panel-radius)',
        } as React.CSSProperties
      }
      toastOptions={{
        style: {
          boxShadow: 'var(--ops-shadow-overlay)',
        },
      }}
      {...props}
    />
  )
}

export { Toaster }
