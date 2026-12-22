import { useSearchParams } from 'react-router'
import { Heading } from '@/components/ui/Heading'
import PageContentBlock from '@/components/ui/PageContentBlock'
import { Text } from '@/components/ui/Text'

const reasons: Record<string, { heading: string; text: string }> = {
  expired: {
    heading: 'This sign-in expired',
    text: 'Go back to the app and try again.',
  },
  app: {
    heading: 'This app isn’t set up right',
    text: 'Its client ID or redirect address isn’t registered here. Tell an admin.',
  },
}
const other = {
  heading: 'Something went wrong',
  text: 'Go back to the app and try again. If it keeps happening, tell an admin.',
}

export function ErrorPage() {
  const [params] = useSearchParams()
  const { heading, text } = reasons[params.get('reason') ?? ''] ?? other

  return (
    <PageContentBlock title={`${heading} · Wisconsin AUV Auth`} width="w-full max-w-sm">
      <div className="grid grid-cols-1 gap-8 text-center">
        <Heading>{heading}</Heading>
        <Text>{text}</Text>
      </div>
    </PageContentBlock>
  )
}
