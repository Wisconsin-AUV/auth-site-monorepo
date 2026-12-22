import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import App from './App.tsx'
import './index.css'
import { currentSession } from './lib/pageSession'
import { preloadCodeWhenIdle, preloadLinks } from './lib/preload'
import { likelyRoutes, routes } from './router'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
)

const user = currentSession()?.user
preloadLinks(routes)
preloadCodeWhenIdle(likelyRoutes(user !== undefined, user?.admin ?? false))
