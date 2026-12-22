import { useEffect, useState } from 'react'
import { detectPasskeys, type PasskeySupport, passkeysWork } from '@/lib/passkeys'

// Null until it's known.
export function usePasskeySupport(): PasskeySupport | null {
  const [support, setSupport] = useState<PasskeySupport | null>(() =>
    passkeysWork() ? null : { manager: false, unlock: null },
  )
  useEffect(() => {
    let active = true
    void detectPasskeys().then((found) => {
      if (active) setSupport(found)
    })
    return () => {
      active = false
    }
  }, [])
  return support
}
