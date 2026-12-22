import { CheckIcon, ClipboardIcon } from '@heroicons/react/20/solid'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { Description, Field, Label } from '@/components/ui/Fieldset'
import { Input } from '@/components/ui/Input'
import { flash } from '@/lib/flash'

export function CopyButton({ text, label }: { text: string; label: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <Button
      outline
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(text)
        } catch {
          flash.info('Could not copy', 'Select the text and copy it instead.')
          return
        }
        setCopied(true)
        setTimeout(() => setCopied(false), 1500)
      }}
    >
      {copied ? <CheckIcon data-slot="icon" /> : <ClipboardIcon data-slot="icon" />}
      <span>
        {copied ? 'Copied' : 'Copy'} <span className="sr-only">{label}</span>
      </span>
    </Button>
  )
}

export function CopyField({
  label,
  description,
  value,
}: {
  label: string
  description?: string
  value: string
}) {
  return (
    <Field>
      <Label>{label}</Label>
      {description && <Description>{description}</Description>}
      <div data-slot="control" className="flex gap-2">
        <Input readOnly value={value} onFocus={(e) => e.target.select()} />
        <CopyButton text={value} label={label.toLowerCase()} />
      </div>
    </Field>
  )
}
