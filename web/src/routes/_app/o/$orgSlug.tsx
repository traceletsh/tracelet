import {
  createFileRoute,
  Link,
  Outlet,
  redirect,
  useParams,
  useRouterState,
} from '@tanstack/react-router'
import { Check, ChevronsUpDown, LayoutDashboard, LogOut, Plus, Settings } from 'lucide-react'
import { LogoMark } from '@/components/auth-layout'
import { NameAvatar } from '@/components/name-avatar'
import { roles } from '@/components/roles'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Separator } from '@/components/ui/separator'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarHeader,
  SidebarInset,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarRail,
  SidebarTrigger,
  useSidebar,
} from '@/components/ui/sidebar'
import { useLogout } from '@/components/use-logout'
import { meQuery, type Organization, useMe } from '@/lib/auth'

export const Route = createFileRoute('/_app/o/$orgSlug')({
  beforeLoad: async ({ context, params }) => {
    const me = await context.queryClient.ensureQueryData(meQuery)
    if (!me?.organizations.some((o) => o.slug === params.orgSlug)) throw redirect({ to: '/' })
  },
  component: OrganizationShell,
})

// useOrganization returns the organization in the URL, as the current user sees it.
export function useOrganization(): Organization {
  const { orgSlug } = useParams({ from: '/_app/o/$orgSlug' })
  const org = useMe().organizations.find((o) => o.slug === orgSlug)
  if (!org) throw new Error(`not a member of ${orgSlug}`)
  return org
}

// The shadcn sidebar stores its collapsed state in this cookie; reading it keeps the choice
// across reloads.
function sidebarInitiallyOpen() {
  return !document.cookie.split('; ').includes('sidebar_state=false')
}

function OrganizationShell() {
  const { orgSlug } = Route.useParams()
  const me = useMe()
  if (!me.organizations.some((o) => o.slug === orgSlug)) return null

  return (
    <SidebarProvider defaultOpen={sidebarInitiallyOpen()}>
      <AppSidebar />
      <SidebarInset>
        <header className="sticky top-0 z-10 flex h-14 shrink-0 items-center gap-2 border-b bg-background/95 px-4 backdrop-blur supports-[backdrop-filter]:bg-background/80">
          <SidebarTrigger className="-ml-1" />
          <Separator orientation="vertical" className="mr-2 data-[orientation=vertical]:h-4" />
          <Breadcrumb />
        </header>
        <div className="flex-1 p-4 md:p-8">
          <Outlet />
        </div>
      </SidebarInset>
    </SidebarProvider>
  )
}

const sections: { suffix: string; label: string }[] = [
  { suffix: '/settings/members', label: 'Settings / Members' },
  { suffix: '/settings', label: 'Settings' },
]

function Breadcrumb() {
  const org = useOrganization()
  const pathname = useRouterState({ select: (s) => s.location.pathname }).replace(/\/$/, '')
  const section = sections.find((s) => pathname.endsWith(s.suffix))?.label ?? 'Overview'
  return (
    <nav aria-label="Breadcrumb" className="flex min-w-0 items-center gap-2 text-sm">
      <span className="truncate text-muted-foreground">{org.name}</span>
      <span className="text-muted-foreground/50">/</span>
      <span className="truncate font-medium">{section}</span>
    </nav>
  )
}

function AppSidebar() {
  const org = useOrganization()
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const base = `/o/${org.slug}`
  const inSettings = pathname.startsWith(`${base}/settings`)

  return (
    <Sidebar collapsible="icon">
      <SidebarHeader>
        <OrganizationSwitcher />
      </SidebarHeader>
      <SidebarContent>
        <SidebarGroup>
          <SidebarGroupContent>
            <SidebarMenu>
              <SidebarMenuItem>
                <SidebarMenuButton
                  asChild
                  tooltip="Overview"
                  isActive={!inSettings && pathname.replace(/\/$/, '') === base}
                >
                  <Link to="/o/$orgSlug" params={{ orgSlug: org.slug }}>
                    <LayoutDashboard />
                    <span>Overview</span>
                  </Link>
                </SidebarMenuButton>
              </SidebarMenuItem>
              <SidebarMenuItem>
                <SidebarMenuButton asChild tooltip="Settings" isActive={inSettings}>
                  <Link to="/o/$orgSlug/settings" params={{ orgSlug: org.slug }}>
                    <Settings />
                    <span>Settings</span>
                  </Link>
                </SidebarMenuButton>
              </SidebarMenuItem>
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
      </SidebarContent>
      <SidebarFooter>
        <UserMenu />
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  )
}

const roleLabel = (role: Organization['role']) => roles.find((r) => r.value === role)?.label

function OrganizationSwitcher() {
  const me = useMe()
  const current = useOrganization()
  const { isMobile } = useSidebar()

  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <SidebarMenuButton
              size="lg"
              className="data-[state=open]:bg-sidebar-accent data-[state=open]:text-sidebar-accent-foreground"
            >
              <LogoMark className="size-8 shrink-0" />
              <div className="grid flex-1 text-left text-sm leading-tight">
                <span className="truncate font-semibold">{current.name}</span>
                <span className="truncate text-xs text-muted-foreground">
                  {roleLabel(current.role)}
                </span>
              </div>
              <ChevronsUpDown className="ml-auto" />
            </SidebarMenuButton>
          </DropdownMenuTrigger>
          <DropdownMenuContent
            className="w-(--radix-dropdown-menu-trigger-width) min-w-56 rounded-lg"
            align="start"
            side={isMobile ? 'bottom' : 'right'}
            sideOffset={4}
          >
            <DropdownMenuLabel className="text-xs text-muted-foreground">
              Organizations
            </DropdownMenuLabel>
            {me.organizations.map((o) => (
              <DropdownMenuItem key={o.id} asChild className="gap-2 p-2">
                <Link to="/o/$orgSlug" params={{ orgSlug: o.slug }}>
                  <NameAvatar
                    name={o.name}
                    className="size-6 rounded-md"
                    fallbackClassName="rounded-md text-[10px]"
                  />
                  <span className="flex-1 truncate">{o.name}</span>
                  {o.slug === current.slug && <Check className="size-4" />}
                </Link>
              </DropdownMenuItem>
            ))}
            <DropdownMenuSeparator />
            <DropdownMenuItem asChild className="gap-2 p-2">
              <Link to="/organizations/new">
                <span className="flex size-6 items-center justify-center rounded-md border bg-transparent">
                  <Plus className="size-4" />
                </span>
                <span className="text-muted-foreground">Create organization</span>
              </Link>
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </SidebarMenuItem>
    </SidebarMenu>
  )
}

function UserMenu() {
  const { user } = useMe()
  const logout = useLogout()
  const { isMobile } = useSidebar()

  const identity = (
    <>
      <NameAvatar name={user.name} className="size-8 rounded-lg" fallbackClassName="rounded-lg" />
      <div className="grid flex-1 text-left text-sm leading-tight">
        <span className="truncate font-medium">{user.name}</span>
        <span className="truncate text-xs text-muted-foreground">{user.email}</span>
      </div>
    </>
  )

  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <SidebarMenuButton
              size="lg"
              className="data-[state=open]:bg-sidebar-accent data-[state=open]:text-sidebar-accent-foreground"
            >
              {identity}
              <ChevronsUpDown className="ml-auto size-4" />
            </SidebarMenuButton>
          </DropdownMenuTrigger>
          <DropdownMenuContent
            className="w-(--radix-dropdown-menu-trigger-width) min-w-56 rounded-lg"
            side={isMobile ? 'bottom' : 'right'}
            align="end"
            sideOffset={4}
          >
            <DropdownMenuLabel className="p-0 font-normal">
              <div className="flex items-center gap-2 px-1 py-1.5">{identity}</div>
            </DropdownMenuLabel>
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={() => logout.mutate()}>
              <LogOut />
              Log out
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </SidebarMenuItem>
    </SidebarMenu>
  )
}
