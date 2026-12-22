export function isSignInPage(page) {
  return page.locator('input[name="username"]').isVisible()
}

export async function signIn(page, { login, password }) {
  await page.locator('input[name="username"]').fill(login)
  await page.getByRole('button', { name: 'Continue', exact: true }).click()
  await page.locator('input[type="password"]').fill(password)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
}
