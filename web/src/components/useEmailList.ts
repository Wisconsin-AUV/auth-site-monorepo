import { useState } from 'react'
import { looksLikeEmail, parseEmails } from '@/lib/emails'

export type EmailList = ReturnType<typeof useEmailList>

// The emails in an EmailsField. draft is the one still being typed.
export function useEmailList(max = Infinity) {
  const [added, setAdded] = useState<string[]>([])
  const [draft, setDraft] = useState('')
  const all = [...new Set([...added, ...parseEmails(draft)])]

  return {
    tooMany: all.length > max,
    added,
    draft,
    setDraft,
    all,
    add: (text: string) => {
      setAdded((a) => [...new Set([...a, ...parseEmails(text)])])
      setDraft('')
    },
    // Puts one back in the box, keeping whatever was being typed.
    edit: (email: string) => {
      setAdded(all.filter((e) => e !== email))
      setDraft(email)
    },
    remove: (emails: string[]) => setAdded((a) => a.filter((e) => !emails.includes(e))),
    clear: () => {
      setAdded([])
      setDraft('')
    },
    // Adds the draft and returns every email, or null if any need fixing.
    submit: () => {
      setAdded(all)
      setDraft('')
      return all.length <= max && all.every(looksLikeEmail) ? all : null
    },
  }
}
