import { act, cleanup, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { renderToString } from 'react-dom/server'
import { afterEach, expect, it } from 'vitest'
import { Table, TableBody, TableCell, TableRow } from './Table'

afterEach(cleanup)

function list(count: number) {
  return (
    <MemoryRouter>
      <Table>
        <TableBody>
          {Array.from({ length: count }, (_, i) => (
            <TableRow key={i}>
              <TableCell>Row {i}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </MemoryRouter>
  )
}

it('shows the top of a long table first and then every row', async () => {
  // Rendering to a string stops at the first pass.
  expect(renderToString(list(100)).match(/<tr/g)).toHaveLength(30)

  await act(async () => render(list(100)))
  expect(screen.getAllByRole('row')).toHaveLength(100)
})
