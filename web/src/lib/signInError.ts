// The sign-in page's messages for errors the server redirects to it with. They
// are looked up so that a link can't put its own words on the page. Keep the
// names the same as in api/internal/auth/slack.go.
const messages: Record<string, string> = {
  slack_off: 'Sign in with Slack is turned off.',
  slack_cancelled: 'Slack sign-in was cancelled.',
  slack_expired: 'Slack sign-in expired. Try again.',
  slack_busy: 'Too many sign-ins from your network. Try again in a few minutes.',
  slack_unreachable: 'Could not reach Slack. Try again.',
  slack_workspace: 'That Slack workspace can’t sign in here.',
  slack_no_email: 'Your Slack profile has no usable email.',
  slack_linked: 'That email belongs to an account linked to a different Slack user.',
  email_taken:
    'An account with your Slack email already exists. Sign in with your password instead.',
  invite_used: 'This invite link has expired or been used up.',
  disabled: 'This account is disabled.',
}

export function signInError(name: string | null): string | null {
  if (!name) return null
  return Object.hasOwn(messages, name) ? messages[name] : 'Could not sign in with Slack.'
}
