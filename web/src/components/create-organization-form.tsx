import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Field, FormError, formValues } from '@/components/form'
import { Button } from '@/components/ui/button'
import { api } from '@/lib/api'
import { meQuery, type Organization } from '@/lib/auth'

export function CreateOrganizationForm() {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const create = useMutation({
    mutationFn: (body: Record<string, string>) => api<Organization>('POST', '/organizations', body),
    onSuccess: async (org) => {
      await queryClient.invalidateQueries({ queryKey: meQuery.queryKey })
      await navigate({ to: '/o/$orgSlug', params: { orgSlug: org.slug } })
    },
  })

  return (
    <form
      className="grid gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        create.mutate(formValues(e.currentTarget))
      }}
    >
      <FormError error={create.error} />
      <Field name="name" label="Organization name" required maxLength={32} error={create.error} />
      <Button type="submit" loading={create.isPending}>
        Create organization
      </Button>
    </form>
  )
}
