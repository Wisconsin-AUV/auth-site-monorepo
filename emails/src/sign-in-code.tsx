import { Code, Layout, NotYou, type Origin, Paragraph, Strong } from './_components/Layout'

export interface SignInCodeProps {
  username: string
  code: string
  minutes: string
  origin: Origin
  team: string
  year: string
}

export default function SignInCode({
  username,
  code,
  minutes,
  origin,
  team,
  year,
}: SignInCodeProps) {
  return (
    <Layout
      preview={`${code} is your Wisconsin AUV sign-in code`}
      title="Sign-in code"
      team={team}
      year={year}
    >
      <Paragraph>
        Enter this code to sign in to your Wisconsin AUV account, <Strong>@{username}</Strong>:
      </Paragraph>
      <Code code={code} />
      <Paragraph>
        It expires in {minutes} minutes. To protect your account, don't share it.
      </Paragraph>
      <NotYou origin={origin}>
        If you didn't try to sign in, you can ignore this email. Nobody can sign in without the
        code.
      </NotYou>
    </Layout>
  )
}

// Written by hand because the generated text runs inline elements together.
export function signInCodeText({ username, code, minutes, origin, team, year }: SignInCodeProps) {
  return `Sign-in code

Enter this code to sign in to your Wisconsin AUV account, @${username}:

${code}

It expires in ${minutes} minutes. To protect your account, don't share it.

Didn't request this?
This code was requested from ${origin.ip} (${origin.device}) at ${origin.time}. If you didn't try to sign in, you can ignore this email. Nobody can sign in without the code.

© ${year} ${team}
`
}

SignInCode.PreviewProps = {
  username: 'wemby',
  code: 'H3K8-W0RZ',
  minutes: '10',
  origin: { ip: '128.104.24.71', device: 'Firefox on macOS', time: '14 October 2026, 05:04 UTC' },
  team: 'Wisconsin Autonomous Underwater Vehicles',
  year: '2026',
} satisfies SignInCodeProps
