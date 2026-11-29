import { Navigate } from "react-router-dom"

export default function NotificationsPage() {
  return <Navigate to="/settings?tab=notifications&scope=routes" replace />
}
