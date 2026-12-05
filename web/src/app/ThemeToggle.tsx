import { Moon, Sun } from 'lucide-react'
import { useTheme } from './theme'

/** Theme toggle (Design3): sun in dark mode (switch to light),
 * moon in light mode (switch to dark). Rendered in the top bar —
 * which is also the mobile app bar — and again inside the mobile
 * drawer. Icon-only in the bar; the drawer variant carries a label. */
export default function ThemeToggle({ labelled = false }: { labelled?: boolean }) {
  const [theme, toggle] = useTheme()
  const toLight = theme === 'dark'
  const label = toLight ? 'Switch to light mode' : 'Switch to dark mode'
  const Icon = toLight ? Sun : Moon
  if (labelled) {
    return (
      <button type="button" className="nav-item" onClick={toggle} aria-label={label} data-testid="theme-toggle">
        <Icon size={18} strokeWidth={2} aria-hidden="true" /> {toLight ? 'Light mode' : 'Dark mode'}
      </button>
    )
  }
  return (
    <button
      type="button"
      className="icon-btn"
      onClick={toggle}
      aria-label={label}
      title={label}
      data-testid="theme-toggle"
    >
      <Icon size={18} aria-hidden="true" />
    </button>
  )
}
