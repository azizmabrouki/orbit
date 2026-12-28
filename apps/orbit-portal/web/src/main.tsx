import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { AppCatalog } from './AppCatalog.tsx'
import './styles.css'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <main>
      <h1>Applications</h1>
      <p className="intro">
        The image tags set in Git for each environment. This page does not show what is running in
        the cluster.
      </p>
      <AppCatalog />
    </main>
  </StrictMode>,
)
