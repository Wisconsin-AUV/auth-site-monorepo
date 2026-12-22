import { AnimatePresence } from 'motion/react'
import * as m from 'motion/react-m'
import { useNavigation } from 'react-router'

// Shows while a page's code loads. The width eases toward the end because the
// real progress isn't known, and waits a moment so quick loads don't flash it.
export default function ProgressBar() {
  const loading = useNavigation().state === 'loading'

  return (
    <div className="fixed z-50 h-0.5 w-full">
      <AnimatePresence>
        {loading && (
          <m.div
            className="h-full bg-zinc-900 dark:bg-white"
            initial={{ width: '0%' }}
            animate={{ width: '90%', transition: { delay: 0.15, duration: 5, ease: 'easeOut' } }}
            exit={{ opacity: 0, transition: { duration: 0.15 } }}
          />
        )}
      </AnimatePresence>
    </div>
  )
}
