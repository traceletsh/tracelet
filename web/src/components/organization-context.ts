import { createContext, useContext } from 'react'
import type { Organization } from '@/lib/auth'

// The context lives in its own module: route files are code-split, and a context declared in
// one would be duplicated into its chunk, leaving pages reading a different, empty context.
export const OrganizationContext = createContext<Organization | null>(null)

// useOrganization returns the organization in the URL, as the current user sees it.
export function useOrganization(): Organization {
  const org = useContext(OrganizationContext)
  if (!org) throw new Error('useOrganization outside an organization page')
  return org
}
