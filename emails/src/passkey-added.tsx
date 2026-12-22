import { Button } from 'react-email'
import { Layout, Paragraph, Strong, Subheading } from './_components/Layout'

export interface PasskeyAddedProps {
  username: string
  passkey: string
  by: string
  time: string
  accountUrl: string
  team: string
  year: string
}

export default function PasskeyAdded({
  username,
  passkey,
  by,
  time,
  accountUrl,
  team,
  year,
}: PasskeyAddedProps) {
  return (
    <Layout
      preview={`A passkey was added to @${username}`}
      title="A passkey was added"
      team={team}
      year={year}
    >
      <Paragraph>
        A passkey (<Strong>{passkey}</Strong>) was added to your Wisconsin AUV account,{' '}
        <Strong>@{username}</Strong>, {by} at <Strong>{time}</Strong>. It can sign in without your
        password.
      </Paragraph>
      <Paragraph>If you expected this, there's nothing to do.</Paragraph>
      <Subheading>Didn't expect this?</Subheading>
      <Paragraph>Remove it right away, change your password, then tell an admin.</Paragraph>
      <Button
        href={accountUrl}
        className="mt-6 rounded-lg bg-sky-600 px-4 py-2.5 text-sm/6 font-semibold text-white"
      >
        Go to your account
      </Button>
    </Layout>
  )
}

export function passkeyAddedText({
  username,
  passkey,
  by,
  time,
  accountUrl,
  team,
  year,
}: PasskeyAddedProps) {
  return `A passkey was added

A passkey (${passkey}) was added to your Wisconsin AUV account, @${username}, ${by} at ${time}. It can sign in without your password.

If you expected this, there's nothing to do.

Didn't expect this?
Remove it right away, change your password, then tell an admin:
${accountUrl}

© ${year} ${team}
`
}

PasskeyAdded.PreviewProps = {
  username: 'wemby',
  passkey: 'Bitwarden',
  by: 'from 128.104.24.71 (Firefox on macOS)',
  time: '14 October 2026, 05:04 UTC',
  accountUrl: 'https://id.example.com/account',
  team: 'Wisconsin Autonomous Underwater Vehicles',
  year: '2026',
} satisfies PasskeyAddedProps
