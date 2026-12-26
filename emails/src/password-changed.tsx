import { Button } from 'react-email'
import { Layout, Paragraph, Strong, Subheading } from './_components/Layout'

export interface PasswordChangedProps {
  username: string
  by: string
  time: string
  resetUrl: string
  team: string
  year: string
}

export default function PasswordChanged({
  username,
  by,
  time,
  resetUrl,
  team,
  year,
}: PasswordChangedProps) {
  return (
    <Layout
      preview={`The password for @${username} was changed`}
      title="Your password was changed"
      team={team}
      year={year}
    >
      <Paragraph>
        The password for your Wisconsin AUV account, <Strong>@{username}</Strong>, was changed {by}{' '}
        at <Strong>{time}</Strong>.
      </Paragraph>
      <Paragraph>If you expected this, there's nothing to do.</Paragraph>
      <Subheading>Didn't expect this?</Subheading>
      <Paragraph>Reset your password right away, then tell an admin.</Paragraph>
      <Button
        href={resetUrl}
        className="mt-6 rounded-lg bg-sky-600 px-4 py-2.5 text-sm/6 font-semibold text-white"
      >
        Reset password
      </Button>
    </Layout>
  )
}

export function passwordChangedText({
  username,
  by,
  time,
  resetUrl,
  team,
  year,
}: PasswordChangedProps) {
  return `Your password was changed

The password for your Wisconsin AUV account, @${username}, was changed ${by} at ${time}.

If you expected this, there's nothing to do.

Didn't expect this?
Reset your password right away, then tell an admin:
${resetUrl}

© ${year} ${team}
`
}

PasswordChanged.PreviewProps = {
  username: 'wemby',
  by: 'from 128.104.24.71 (Firefox on macOS)',
  time: '14 October 2026, 05:04 UTC',
  resetUrl: 'https://auth.example.com/reset-password',
  team: 'Wisconsin Autonomous Underwater Vehicles',
  year: '2026',
} satisfies PasswordChangedProps
