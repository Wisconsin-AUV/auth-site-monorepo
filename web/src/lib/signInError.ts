// The sign-in page's messages for errors the server redirects to it with. They
// are looked up so that a link can't put its own words on the page. Keep the
// names the same as in api/internal/auth/slack.go.
const messages: Record<string, string> = {
  slack_off: 'An admin turned off Slack sign-in. Sign in another way.',
  slack_cancelled: 'Slack didn’t get your OK. Try again, or sign in another way.',
  slack_expired: 'It took too long or was opened twice. Try again.',
  slack_busy: 'There were too many sign-ins from your network. Try again in a few minutes.',
  slack_unreachable: 'We couldn’t get your details from Slack. Try again, or sign in another way.',
  slack_workspace: 'That’s not our Slack workspace. Try again and pick the team’s workspace.',
  slack_no_email:
    'Your Slack profile has no confirmed email. Confirm one in Slack, then try again.',
  slack_linked:
    'Your Slack email belongs to an account linked to a different Slack user. Ask an admin for help.',
  email_taken:
    'An account with your Slack email already exists. Sign in with your password instead.',
  invite_used: 'Your invite has expired or been used up. Ask an admin for a new one.',
  disabled: 'An admin turned off this account. Ask them if that’s a mistake.',
}

export function signInError(name: string | null): string | null {
  if (!name) return null
  return Object.hasOwn(messages, name)
    ? messages[name]
    : 'There was a problem on our end. Try again, or sign in another way.'
}
