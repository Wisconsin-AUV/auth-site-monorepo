import { Button } from '@/components/ui/Button'
import { Heading } from '@/components/ui/Heading'
import PageContentBlock from '@/components/ui/PageContentBlock'

export function SignedOutPage() {
  return (
    <PageContentBlock title="Signed out · Wisconsin AUV Auth" width="w-full max-w-sm">
      <div className="grid grid-cols-1 gap-8">
        <Heading className="text-center">You’re signed out</Heading>
        <Button outline to="/login">
          Sign in
        </Button>
      </div>
    </PageContentBlock>
  )
}
