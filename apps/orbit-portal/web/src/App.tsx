import { useEffect } from 'react'
import { AppPage } from './app/AppPage.tsx'
import { DataProvider, useData } from './api/data.tsx'
import { CreatePage } from './changes/CreatePage.tsx'
import { PromotePage } from './changes/PromotePage.tsx'
import { LostNote, NotFound, Offline } from './errors/pages.tsx'
import { Home } from './home/Home.tsx'
import { watchPreferences } from './shell/preferences.ts'
import { parseRoute, usePath, type Route } from './shell/router.tsx'
import { Shell } from './shell/Shell.tsx'
import { ErrorBoundary } from './ui/ErrorBoundary.tsx'
import { ToastProvider } from './ui/toast.tsx'

function Page({ route }: { route: Route }) {
  switch (route.page) {
    case 'home':
      return <Home />
    case 'create':
      return <CreatePage />
    case 'promote':
      return <PromotePage key={route.app} name={route.app} />
    case 'overview':
      return <AppPage name={route.app} env={route.env} />
    case 'unknown':
      return <NotFound />
  }
}

function Frame() {
  const path = usePath()
  const route = parseRoute(path)
  const { apps, lost } = useData()

  // Without any answer there is no menu to show.
  if (lost && !apps.data) {
    return (
      <main>
        <Offline />
      </main>
    )
  }
  return (
    <Shell path={path} route={route}>
      <LostNote />
      <ErrorBoundary key={path} what="This page">
        <Page route={route} />
      </ErrorBoundary>
    </Shell>
  )
}

export function App() {
  useEffect(() => watchPreferences(), [])
  return (
    <DataProvider>
      <ToastProvider>
        <Frame />
      </ToastProvider>
    </DataProvider>
  )
}
