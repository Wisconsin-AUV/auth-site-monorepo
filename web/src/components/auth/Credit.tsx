import { REPO_URL, WISCONSIN_AUV_NAME, WISCONSIN_AUV_URL } from '@/lib/links'

function CreditLink({ href, children }: { href: string; children: React.ReactNode }) {
  return (
    <a
      href={href}
      target="_blank"
      rel="noreferrer"
      className="text-zinc-600 underline decoration-zinc-950/20 hover:text-zinc-950 dark:text-zinc-300 dark:decoration-white/20 dark:hover:text-white"
    >
      {children}
    </a>
  )
}

export function Credit({ team }: { team: string }) {
  const auth = <CreditLink href={REPO_URL}>Wisconsin AUV Auth</CreditLink>
  const wisconsinAuv = <CreditLink href={WISCONSIN_AUV_URL}>{WISCONSIN_AUV_NAME}</CreditLink>
  const ours = !team || team === WISCONSIN_AUV_NAME
  return (
    <div className="space-y-0.5 text-xs/5 text-zinc-500 dark:text-zinc-400">
      <p>
        {ours ? (
          <>
            {auth} manages accounts for {wisconsinAuv}.
          </>
        ) : (
          <>
            {auth} manages accounts for {team}. Made by {wisconsinAuv}.
          </>
        )}
      </p>
      <p>For {ours ? 'team' : team} members only. Not for public use.</p>
    </div>
  )
}
