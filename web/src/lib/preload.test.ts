import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { preloadLinks } from './preload'

const lazy = vi.fn(async () => ({}))
const loader = vi.fn<(args: { params: object }) => null>(() => null)

preloadLinks([{ path: '/users/:id', lazy, loader }])

beforeEach(() => {
  vi.useFakeTimers()
  document.body.innerHTML = `
    <a id="user" href="/users/giddey"><span>Josh Giddey</span></a>
    <a id="elsewhere" href="https://krill.test/users/giddey">Krill</a>`
})
afterEach(() => {
  vi.useRealTimers()
  vi.clearAllMocks()
})

function send(type: string, selector: string) {
  document.querySelector(selector)?.dispatchEvent(new Event(type, { bubbles: true }))
}

it('gets a page ready when someone rests on its link', () => {
  send('pointerover', '#user span')
  vi.advanceTimersByTime(100)
  expect(lazy).toHaveBeenCalledOnce()
  expect(loader.mock.calls[0]?.[0].params).toEqual({ id: 'giddey' })
})

it('ignores links the pointer only crosses', () => {
  send('pointerover', '#user')
  vi.advanceTimersByTime(20)
  send('pointerover', 'body')
  vi.advanceTimersByTime(100)
  expect(loader).not.toHaveBeenCalled()
})

it('ignores links to other sites', () => {
  send('pointerdown', '#elsewhere')
  expect(loader).not.toHaveBeenCalled()
})
