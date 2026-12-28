import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { AppCatalog } from './AppCatalog.tsx'
import { CreateApp } from './CreateApp.tsx'
import './styles.css'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <main>
      <h1>Applications</h1>
      <p className="intro">
        The image tags set in Git for each environment and, in the cluster, the live Argo CD
        sync and health status of each environment.
      </p>
      <CreateApp />
      <AppCatalog />
    </main>
  </StrictMode>,
)
