import { create } from 'zustand'

interface ConfirmState {
  // Set while a call waits for someone to confirm it's them.
  answer: ((confirmed: boolean) => void) | null
}

export const useConfirm = create<ConfirmState>()(() => ({ answer: null }))

let asking: Promise<boolean> | null = null

// Opens ConfirmDialog and resolves to whether they confirmed. Calls that need
// it at the same time share one dialog.
export function askToConfirm(): Promise<boolean> {
  asking ??= new Promise<boolean>((resolve) => {
    useConfirm.setState({
      answer: (confirmed) => {
        asking = null
        useConfirm.setState({ answer: null })
        resolve(confirmed)
      },
    })
  })
  return asking
}
