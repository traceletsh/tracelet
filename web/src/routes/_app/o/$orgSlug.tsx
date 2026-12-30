import { useQuery } from '@tanstack/react-query'
import { createFileRoute, Link, redirect, useRouterState } from '@tanstack/react-router'
import {
  Bug,
  CalendarClock,
  ChartGantt,
  Check,
  ChevronsUpDown,
  FolderCode,
  LayoutDashboard,
  LogOut,
  Logs,
  Plus,
  Settings,
  Tag,
} from 'lucide-react'
import { Fragment, type ReactNode, useState } from 'react'
import { LogoMark } from '@/components/auth-layout'
import { NameAvatar } from '@/components/name-avatar'
import { OrganizationContext, useOrganization } from '@/components/organization-context'
import { PageTransition } from '@/components/page-transition'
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
import { type Me, meQuery, type Organization, useMe } from '@/lib/auth'
import { issueQuery } from '@/lib/issues'
import { monitorQuery } from '@/lib/monitors'
import { projectQuery } from '@/lib/projects'
import { cn } from '@/lib/utils'

export const Route = createFileRoute('/_app/o/$orgSlug')({
  // An unknown slug may be one the cached user doesn't know yet, e.g. right after renaming the
  // organization, so check with the server once before giving up on it.
  beforeLoad: async ({ context, params }) => {
    const member = (me: Me | null) => !!me?.organizations.some((o) => o.slug === params.orgSlug)
    let me = await context.queryClient.ensureQueryData(meQuery)
    if (!member(me)) me = await context.queryClient.fetchQuery({ ...meQuery, staleTime: 0 })
    if (!member(me)) throw redirect({ to: '/' })
  },
  component: OrganizationShell,
})

// The shadcn sidebar stores its collapsed state in this cookie; reading it keeps the choice
// across reloads.
function sidebarInitiallyOpen() {
  return !document.cookie.split('; ').includes('sidebar_state=false')
}

function OrganizationShell() {
  const { orgSlug } = Route.useParams()
  const found = useMe().organizations.find((o) => o.slug === orgSlug)
  // After a slug change the user data has the new slug while this page, still on the old URL,
  // waits for the navigation to finish; keep showing the organization meanwhile.
  const [last, setLast] = useState(found)
  if (found && found !== last) setLast(found)
  const org = found ?? last
  if (!org) return null

  return (
    <OrganizationContext value={org}>
      <SidebarProvider defaultOpen={sidebarInitiallyOpen()}>
        <AppSidebar />
        <SidebarInset className="min-w-0">
          <header className="sticky top-0 z-10 flex h-14 shrink-0 items-center gap-2 border-b bg-background/95 px-4 backdrop-blur supports-[backdrop-filter]:bg-background/80">
            <SidebarTrigger className="-ml-1" />
            <Separator orientation="vertical" className="mr-2 data-[orientation=vertical]:h-4" />
            <Breadcrumb />
          </header>
          <div className="flex-1 p-4 md:p-8">
            <PageTransition />
          </div>
        </SidebarInset>
      </SidebarProvider>
    </OrganizationContext>
  )
}

// Breadcrumb names the page from the URL below the organization, e.g. Projects / web / Settings.
function Breadcrumb() {
  const org = useOrganization()
  const base = `/o/${org.slug}`
  const pathname = useRouterState({ select: (s) => s.location.pathname }).replace(/\/$/, '')
  const [section, slug, sub] = pathname.slice(base.length + 1).split('/')

  const crumbs: ReactNode[] = []
  if (section === 'issues') {
    crumbs.push(
      slug ? (
        <Link
          to="/o/$orgSlug/issues"
          params={{ orgSlug: org.slug }}
          className="hover:text-foreground"
        >
          Issues
        </Link>
      ) : (
        'Issues'
      ),
    )
    if (slug) crumbs.push(<IssueName orgSlug={org.slug} id={slug} />)
  } else if (section === 'traces') {
    crumbs.push(
      slug ? (
        <Link
          to="/o/$orgSlug/traces"
          params={{ orgSlug: org.slug }}
          className="hover:text-foreground"
        >
          Traces
        </Link>
      ) : (
        'Traces'
      ),
    )
    if (slug) crumbs.push(<span className="font-mono">{slug.slice(0, 8)}</span>)
  } else if (section === 'logs') {
    crumbs.push('Logs')
  } else if (section === 'crons') {
    crumbs.push(
      slug ? (
        <Link
          to="/o/$orgSlug/crons"
          params={{ orgSlug: org.slug }}
          className="hover:text-foreground"
        >
          Crons
        </Link>
      ) : (
        'Crons'
      ),
    )
    if (slug) crumbs.push(<MonitorName orgSlug={org.slug} id={slug} />)
  } else if (section === 'releases') {
    crumbs.push(
      slug ? (
        <Link
          to="/o/$orgSlug/releases"
          params={{ orgSlug: org.slug }}
          className="hover:text-foreground"
        >
          Releases
        </Link>
      ) : (
        'Releases'
      ),
    )
    if (slug && sub) crumbs.push(<span className="font-mono">{decodeURIComponent(sub)}</span>)
  } else if (section === 'projects') {
    crumbs.push(
      slug ? (
        <Link
          to="/o/$orgSlug/projects"
          params={{ orgSlug: org.slug }}
          className="hover:text-foreground"
        >
          Projects
        </Link>
      ) : (
        'Projects'
      ),
    )
    if (slug) crumbs.push(<ProjectName orgSlug={org.slug} slug={slug} />)
    if (slug && sub === 'settings') crumbs.push('Settings')
    if (slug && sub === 'setup') crumbs.push('Setup')
  } else if (section === 'settings') {
    crumbs.push('Settings')
    if (slug === 'members') crumbs.push('Members')
    if (slug === 'appearance') crumbs.push('Appearance')
  } else {
    crumbs.push('Overview')
  }

  return (
    <nav aria-label="Breadcrumb" className="flex min-w-0 items-center gap-2 text-sm">
      <span className="truncate text-muted-foreground">{org.name}</span>
      {crumbs.map((c, i) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: crumbs are positional
        <Fragment key={i}>
          <span className="text-muted-foreground/50">/</span>
          <span
            className={
              i === crumbs.length - 1 ? 'truncate font-medium' : 'truncate text-muted-foreground'
            }
          >
            {c}
          </span>
        </Fragment>
      ))}
    </nav>
  )
}

function ProjectName({ orgSlug, slug }: { orgSlug: string; slug: string }) {
  const project = useQuery({ ...projectQuery(orgSlug, slug), enabled: false })
  return project.data?.name ?? slug
}

function MonitorName({ orgSlug, id }: { orgSlug: string; id: string }) {
  const monitor = useQuery({ ...monitorQuery(orgSlug, id), enabled: false })
  return monitor.data?.name ?? id
}

function IssueName({ orgSlug, id }: { orgSlug: string; id: string }) {
  const issue = useQuery({ ...issueQuery(orgSlug, id), enabled: false })
  return issue.data?.short_id ?? id
}

// The page you are on is marked in the brand colour, like the dot in the logo.
// Items other than the open one are muted, so the open one stands out by contrast; the
// sidebar's own accent is too close to its background to show it alone.
const navItem = cn(
  'h-9 gap-2.5 px-2.5 text-sidebar-foreground/65 [&>svg]:size-[18px]',
  'hover:bg-sidebar-foreground/5 hover:text-sidebar-foreground',
  'data-[active=true]:bg-sidebar-foreground/10 data-[active=true]:font-semibold data-[active=true]:text-sidebar-foreground',
)

function AppSidebar() {
  const org = useOrganization()
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const base = `/o/${org.slug}`
  const inSettings = pathname.startsWith(`${base}/settings`)
  const inProjects = pathname.startsWith(`${base}/projects`)
  const inIssues = pathname.startsWith(`${base}/issues`)
  const inTraces = pathname.startsWith(`${base}/traces`)
  const inCrons = pathname.startsWith(`${base}/crons`)
  const inReleases = pathname.startsWith(`${base}/releases`)
  const inLogs = pathname.startsWith(`${base}/logs`)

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
                  className={navItem}
                  isActive={pathname.replace(/\/$/, '') === base}
                >
                  <Link to="/o/$orgSlug" params={{ orgSlug: org.slug }}>
                    <LayoutDashboard />
                    <span>Overview</span>
                  </Link>
                </SidebarMenuButton>
              </SidebarMenuItem>
              <SidebarMenuItem>
                <SidebarMenuButton asChild tooltip="Issues" className={navItem} isActive={inIssues}>
                  <Link to="/o/$orgSlug/issues" params={{ orgSlug: org.slug }}>
                    <Bug />
                    <span>Issues</span>
                  </Link>
                </SidebarMenuButton>
              </SidebarMenuItem>
              <SidebarMenuItem>
                <SidebarMenuButton asChild tooltip="Traces" className={navItem} isActive={inTraces}>
                  <Link to="/o/$orgSlug/traces" params={{ orgSlug: org.slug }}>
                    <ChartGantt />
                    <span>Traces</span>
                  </Link>
                </SidebarMenuButton>
              </SidebarMenuItem>
              <SidebarMenuItem>
                <SidebarMenuButton asChild tooltip="Logs" className={navItem} isActive={inLogs}>
                  <Link to="/o/$orgSlug/logs" params={{ orgSlug: org.slug }}>
                    <Logs />
                    <span>Logs</span>
                  </Link>
                </SidebarMenuButton>
              </SidebarMenuItem>
              <SidebarMenuItem>
                <SidebarMenuButton asChild tooltip="Crons" className={navItem} isActive={inCrons}>
                  <Link to="/o/$orgSlug/crons" params={{ orgSlug: org.slug }}>
                    <CalendarClock />
                    <span>Crons</span>
                  </Link>
                </SidebarMenuButton>
              </SidebarMenuItem>
              <SidebarMenuItem>
                <SidebarMenuButton
                  asChild
                  tooltip="Releases"
                  className={navItem}
                  isActive={inReleases}
                >
                  <Link to="/o/$orgSlug/releases" params={{ orgSlug: org.slug }}>
                    <Tag />
                    <span>Releases</span>
                  </Link>
                </SidebarMenuButton>
              </SidebarMenuItem>
              <SidebarMenuItem>
                <SidebarMenuButton
                  asChild
                  tooltip="Projects"
                  className={navItem}
                  isActive={inProjects}
                >
                  <Link to="/o/$orgSlug/projects" params={{ orgSlug: org.slug }}>
                    <FolderCode />
                    <span>Projects</span>
                  </Link>
                </SidebarMenuButton>
              </SidebarMenuItem>
              <SidebarMenuItem>
                <SidebarMenuButton
                  asChild
                  tooltip="Settings"
                  className={navItem}
                  isActive={inSettings}
                >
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
