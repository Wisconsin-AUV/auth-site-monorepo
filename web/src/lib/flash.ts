import { useUIStore } from '@/store/useUIStore'
import { errorMessage, isCancelled } from './errors'

const add = useUIStore.getState().addFlash

export const flash = {
  success: (title: string, message = '') => add({ type: 'success', title, message }),
  info: (title: string, message = '') => add({ type: 'info', title, message }),
  error: (title: string, err: unknown) => {
    if (!isCancelled(err)) add({ type: 'error', title, message: errorMessage(err) }, 8000)
  },
}
