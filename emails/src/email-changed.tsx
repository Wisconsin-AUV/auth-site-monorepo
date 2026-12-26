import { Layout, Paragraph, Strong, Subheading } from './_components/Layout'

export interface EmailChangedProps {
  username: string
  newEmail: string
  by: string
  time: string
  team: string
  year: string
}

export default function EmailChanged({
  username,
  newEmail,
  by,
  time,
  team,
  year,
}: EmailChangedProps) {
  return (
    <Layout
      preview={`The email for @${username} was changed`}
      title="Your email was changed"
      team={team}
      year={year}
    >
      <Paragraph>
        The email for your Wisconsin AUV account, <Strong>@{username}</Strong>, was changed to{' '}
        <Strong>{newEmail}</Strong> {by} at <Strong>{time}</Strong>.
      </Paragraph>
      <Paragraph>If you expected this, there's nothing to do.</Paragraph>
      <Subheading>Didn't expect this?</Subheading>
      <Paragraph>
        Tell an admin right away, and change your password if you're still signed in. Password reset
        codes go to the new address now.
      </Paragraph>
    </Layout>
  )
}

export function emailChangedText({ username, newEmail, by, time, team, year }: EmailChangedProps) {
  return `Your email was changed

The email for your Wisconsin AUV account, @${username}, was changed to ${newEmail} ${by} at ${time}.

If you expected this, there's nothing to do.

Didn't expect this?
Tell an admin right away, and change your password if you're still signed in. Password reset codes go to the new address now.

© ${year} ${team}
`
}

EmailChanged.PreviewProps = {
  username: 'wemby',
  newEmail: 'giddey@wisc.edu',
  by: 'from 128.104.24.71 (Firefox on macOS)',
  time: '14 October 2026, 05:04 UTC',
  team: 'Wisconsin Autonomous Underwater Vehicles',
  year: '2026',
} satisfies EmailChangedProps
