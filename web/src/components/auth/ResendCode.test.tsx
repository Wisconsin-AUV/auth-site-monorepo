import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { ResendCode } from './ResendCode'

beforeEach(() => void vi.useFakeTimers())
afterEach(() => {
  cleanup()
  vi.useRealTimers()
})

const wait = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))

it('waits a minute between codes, but not after one that failed', async () => {
  const onResend = vi.fn().mockRejectedValueOnce(new Error('no')).mockResolvedValue({})
  render(<ResendCode onResend={onResend} />)
  const button = screen.getByRole('button')
  expect(button).toHaveTextContent('Send a new code in 60s')
  expect(button).toBeDisabled()

  await wait(30_000)
  expect(button).toHaveTextContent('Send a new code in 30s')
  await wait(30_000)
  expect(button).toBeEnabled()

  fireEvent.click(button)
  await wait(0)
  expect(button).toBeEnabled()
  fireEvent.click(button)
  await wait(0)
  expect(onResend).toHaveBeenCalledTimes(2)
  expect(button).toHaveTextContent('Send a new code in 60s')
})
