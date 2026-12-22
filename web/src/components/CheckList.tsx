import { MagnifyingGlassIcon } from '@heroicons/react/20/solid'
import { useState } from 'react'
import { Checkbox, CheckboxField } from '@/components/ui/Checkbox'
import { Label } from '@/components/ui/Fieldset'
import { Input, InputGroup } from '@/components/ui/Input'

const SEARCH_FROM = 8

export interface CheckListOption {
  id: string
  name: string
  // Shown after the name, and searched as well.
  detail?: string
}

export function CheckList({
  label,
  options,
  selected,
  onChange,
}: {
  label: string
  options: CheckListOption[]
  selected: string[]
  onChange: (ids: string[]) => void
}) {
  const [search, setSearch] = useState('')
  const query = search.trim().toLowerCase()
  const shown = options.filter((o) => `${o.name} ${o.detail ?? ''}`.toLowerCase().includes(query))

  return (
    <fieldset className="min-w-0">
      <legend className="text-base/6 font-medium sm:text-sm/6">{label}</legend>
      {options.length >= SEARCH_FROM && (
        <div className="mt-3">
          <InputGroup>
            <MagnifyingGlassIcon data-slot="icon" />
            <Input
              type="search"
              aria-label={`Search ${label.toLowerCase()}`}
              placeholder="Search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              onKeyDown={(e) => {
                // Enter would submit the form around the list.
                if (e.key === 'Enter') e.preventDefault()
              }}
            />
          </InputGroup>
        </div>
      )}
      <div className="mt-3 max-h-64 space-y-3 overflow-y-auto rounded-lg p-3 ring-1 ring-zinc-950/10 ring-inset dark:ring-white/10">
        {shown.map((o) => (
          <CheckboxField key={o.id}>
            <Checkbox
              color="sky"
              checked={selected.includes(o.id)}
              onChange={(on) =>
                onChange(on ? [...selected, o.id] : selected.filter((s) => s !== o.id))
              }
            />
            <Label className="min-w-0 truncate">
              {o.name}
              {o.detail && <span className="text-zinc-500 dark:text-zinc-400"> {o.detail}</span>}
            </Label>
          </CheckboxField>
        ))}
        {shown.length === 0 && (
          <p className="text-sm/6 text-zinc-500 dark:text-zinc-400">
            {query ? `Nothing matches “${search.trim()}”` : 'Nothing to choose from'}
          </p>
        )}
      </div>
    </fieldset>
  )
}
