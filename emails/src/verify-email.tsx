import { Code, Layout, NotYou, type Origin, Paragraph, Strong } from './_components/Layout'

export interface VerifyEmailProps {
  email: string
  code: string
  minutes: string
  origin: Origin
  team: string
  year: string
}

export default function VerifyEmail({
  email,
  code,
  minutes,
  origin,
  team,
  year,
}: VerifyEmailProps) {
  return (
    <Layout
      preview={`${code} is your Wisconsin AUV verification code`}
      title="Verification code"
      team={team}
      year={year}
    >
      <Paragraph>
        Enter this code to verify <Strong>{email}</Strong> for your Wisconsin AUV account:
      </Paragraph>
      <Code code={code} />
      <Paragraph>
        It expires in {minutes} minutes. To protect your account, don't share it.
      </Paragraph>
      <NotYou origin={origin}>
        If you didn't sign up for a Wisconsin AUV account, you can ignore this email.
      </NotYou>
    </Layout>
  )
}

// Written by hand because the generated text runs inline elements together.
export function verifyEmailText({ email, code, minutes, origin, team, year }: VerifyEmailProps) {
  return `Verification code

Enter this code to verify ${email} for your Wisconsin AUV account:

${code}

It expires in ${minutes} minutes. To protect your account, don't share it.

Didn't request this?
This code was requested from ${origin.ip} (${origin.device}) at ${origin.time}. If you didn't sign up for a Wisconsin AUV account, you can ignore this email.

© ${year} ${team}
`
}

VerifyEmail.PreviewProps = {
  email: 'wemby@wisc.edu',
  code: '4F9X-T61C',
  minutes: '10',
  origin: { ip: '128.104.24.71', device: 'Firefox on macOS', time: '14 October 2026, 05:04 UTC' },
  team: 'Wisconsin Autonomous Underwater Vehicles',
  year: '2026',
} satisfies VerifyEmailProps
