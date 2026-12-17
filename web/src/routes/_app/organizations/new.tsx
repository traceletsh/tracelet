import { createFileRoute, Link } from '@tanstack/react-router'
import { AuthLayout } from '@/components/auth-layout'
import { CreateOrganizationForm } from '@/components/create-organization-form'
import { Button } from '@/components/ui/button'

export const Route = createFileRoute('/_app/organizations/new')({
  component: NewOrganization,
})

function NewOrganization() {
  return (
    <AuthLayout
      title="Create an organization"
      description="Organizations hold projects and the people who work on them."
    >
      <div className="grid gap-4">
        <CreateOrganizationForm />
        <Button asChild variant="ghost">
          <Link to="/">Cancel</Link>
        </Button>
      </div>
    </AuthLayout>
  )
}
