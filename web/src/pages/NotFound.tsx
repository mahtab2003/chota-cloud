import { Link } from 'react-router-dom'
import { Compass } from 'lucide-react'
import { EmptyState } from '../app/ui'

export default function NotFoundPage({ home = '/' }: { home?: string }) {
  return (
    <EmptyState
      icon={Compass}
      title="Page not found"
      text="That address does not match anything in the panel. Check the link, or head back to the dashboard."
      action={
        <Link to={home} className="btn btn-primary">
          Back to dashboard
        </Link>
      }
    />
  )
}
