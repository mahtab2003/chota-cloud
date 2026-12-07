import React from 'react'
import { createRoot } from 'react-dom/client'
import App from './App'
/* Geist Mono (the ChotaCloud config's mono face) via Fontsource —
   bundled locally, weights 400 + 500 per the mono tokens. */
import '@fontsource/geist-mono/400.css'
import '@fontsource/geist-mono/500.css'
import './theme.css'

// One-time hash-redirect shim (hardening): the panel used HashRouter
// before the Go server gained its SPA history fallback, so old
// preview links and bookmarks look like /#/claims. Rewrite them to
// the clean path form once, before the router reads the location.
if (window.location.hash.startsWith('#/')) {
  const path = window.location.hash.slice(1)
  window.history.replaceState(null, '', path + window.location.search)
}

createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
)
