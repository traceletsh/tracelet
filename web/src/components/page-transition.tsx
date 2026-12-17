import { Outlet, useChildMatches } from '@tanstack/react-router'

// PageTransition renders the child route and fades it in when it changes. Keying on the child
// route, not the full URL, keeps the surrounding layout still while only its content swaps.
export function PageTransition() {
  const child = useChildMatches({ select: (m) => m[0]?.routeId })
  return (
    <div
      key={child}
      className="motion-safe:animate-in motion-safe:fade-in-0 motion-safe:slide-in-from-bottom-1 motion-safe:duration-200"
    >
      <Outlet />
    </div>
  )
}
