import { useData } from '../api/data.tsx'
import { useTitle } from '../shell/router.tsx'
import { ErrorBoundary } from '../ui/ErrorBoundary.tsx'
import { Skeleton } from '../ui/Skeleton.tsx'
import { CreateForm } from './CreateForm.tsx'

export function CreatePage() {
  const { selfService } = useData()
  useTitle('Create application - Orbit')
  return (
    <div className="enter narrow">
      <h1 className="big">Create application</h1>
      <ErrorBoundary what="The form">
        {selfService === 'loading' ? (
          <Skeleton className="page" count={1} />
        ) : selfService === 'ready' ? (
          <CreateForm />
        ) : (
          <p className="card">
            {selfService === 'not configured'
              ? 'Applications cannot be created here: this portal has no access to GitHub configured.'
              : 'Applications cannot be created now: the portal cannot get access to GitHub. Reload the page to try again.'}
          </p>
        )}
      </ErrorBoundary>
    </div>
  )
}
