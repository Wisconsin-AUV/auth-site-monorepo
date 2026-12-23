import { FlashMessageRender } from '@wisconsin-auv/ui/FlashMessageRender'
import ProgressBar from '@wisconsin-auv/ui/ProgressBar'
import { LazyMotion } from 'motion/react'
import { Outlet, ScrollRestoration } from 'react-router'
import { useSessionTheme } from '@/lib/theme'

// Nothing moves until someone does something, so the page shows before the animation code is here.
const motionFeatures = () => import('@/lib/motionFeatures').then((f) => f.default)

// Toasts and the progress bar live above every layout so they survive moving between the account
// page and the admin panel.
export function AppChrome() {
  useSessionTheme()
  return (
    <LazyMotion features={motionFeatures} strict>
      <ProgressBar />
      <FlashMessageRender />
      <Outlet />
      <ScrollRestoration />
    </LazyMotion>
  )
}
