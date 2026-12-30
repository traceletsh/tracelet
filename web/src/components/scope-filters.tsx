import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { MultiSelect } from '@/components/multi-select'
import { useOrganization } from '@/components/organization-context'
import { PlatformIcon } from '@/components/platform-icon'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { environmentsQuery, listParam, organizationReleasesQuery } from '@/lib/issues'
import { projectsQuery } from '@/lib/projects'

export interface Scope {
  projects: string[]
  environments: string[]
  releases: string[]
}

export interface ScopeSearch {
  project?: string
  environment?: string
  release?: string
}

// ScopeFilters narrows a list to some projects, environments and releases.
export function ScopeFilters({
  filters,
  onChange,
}: {
  filters: Scope
  onChange: (next: ScopeSearch) => void
}) {
  return (
    <>
      <ProjectFilter picked={filters.projects} onChange={onChange} />
      <EnvironmentFilter
        projects={filters.projects}
        picked={filters.environments}
        onChange={onChange}
      />
      <ReleaseFilter projects={filters.projects} picked={filters.releases} onChange={onChange} />
    </>
  )
}

export function ProjectFilter({
  picked,
  onChange,
}: {
  picked: string[]
  onChange: (next: ScopeSearch) => void
}) {
  const org = useOrganization()
  const projects = useQuery(projectsQuery(org.slug))
  return (
    <MultiSelect
      name="Projects"
      allLabel="All projects"
      className="w-44"
      options={(projects.data ?? []).map((p) => ({
        value: p.slug,
        label: p.name,
        icon: (
          <PlatformIcon
            platform={p.platform}
            className="size-4 rounded-sm border-0 bg-transparent p-0 dark:bg-transparent"
          />
        ),
      }))}
      picked={picked}
      onChange={(next) => onChange({ project: listParam(next) })}
    />
  )
}

// EnvironmentFilter offers the environments seen in the given projects, or in all of them.
export function EnvironmentFilter({
  projects,
  picked,
  onChange,
}: {
  projects: string[]
  picked: string[]
  onChange: (next: ScopeSearch) => void
}) {
  const org = useOrganization()
  const environments = useQuery(environmentsQuery(org.slug, projects))
  return (
    <MultiSelect
      name="Environments"
      allLabel="All environments"
      className="w-40"
      options={(environments.data ?? []).map((e) => ({ value: e, label: e }))}
      picked={picked}
      onChange={(next) => onChange({ environment: listParam(next) })}
      emptyText="No environments yet. SDKs set one with the environment option."
    />
  )
}

function ReleaseFilter({
  projects,
  picked,
  onChange,
}: {
  projects: string[]
  picked: string[]
  onChange: (next: ScopeSearch) => void
}) {
  const org = useOrganization()
  const [search, setSearch] = useState('')
  const releases = useQuery({
    ...organizationReleasesQuery(org.slug, projects, search),
    placeholderData: keepPreviousData,
  })
  return (
    <MultiSelect
      name="Releases"
      allLabel="All releases"
      className="w-40"
      options={(releases.data ?? []).map((r) => ({ value: r.version, label: r.version }))}
      picked={picked}
      onChange={(next) => onChange({ release: listParam(next) })}
      search={{ value: search, onChange: setSearch, placeholder: 'Find a release…' }}
      emptyText={search ? 'No release matches.' : 'No releases yet.'}
    />
  )
}

// PeriodFilter picks how far back a list looks; the default period is left out of the URL.
export function PeriodFilter<T extends string>({
  value,
  periods,
  defaultValue,
  onChange,
}: {
  value: T
  periods: readonly { value: T; label: string }[]
  defaultValue: T
  onChange: (period: T | undefined) => void
}) {
  return (
    <Select
      value={value}
      onValueChange={(v) => onChange(v === defaultValue ? undefined : (v as T))}
    >
      <SelectTrigger size="sm" className="w-36" aria-label="Period">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {periods.map((p) => (
          <SelectItem key={p.value} value={p.value}>
            {p.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}
