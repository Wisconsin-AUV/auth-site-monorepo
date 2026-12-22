import { writeFile } from 'node:fs/promises'
import { chromium } from 'playwright-core'
import { isSignInPage, signIn } from './sign-in.mjs'

const { ISSUER, CLIENT, CLIENT2, LOGIN, PASSWORD } = process.env
const API = 'http://suite:8080/api'
const SUITE = 'https://localhost.emobix.co.uk:8443'
const RESULTS = '/results'
// Longer than the 30 seconds two modules spend waiting on purpose.
const IDLE_TIMEOUT = 45_000
const filters = process.argv.slice(2)

const client = JSON.parse(CLIENT)
const config = {
  alias: 'auth',
  server: { discoveryUrl: `${ISSUER}/.well-known/openid-configuration`, login_hint: LOGIN },
  client,
  client2: JSON.parse(CLIENT2),
  // The one module that sends the secret in the form reads its client from here.
  client_secret_post: client,
}

const plans = [
  {
    name: 'oidcc-basic-certification-test-plan',
    variant: { server_metadata: 'discovery', client_registration: 'static_client' },
  },
  { name: 'oidcc-config-certification-test-plan', variant: {} },
]

// Every other module has to pass. REVIEW means a person has to look at the
// screenshot, and SKIPPED means we don't offer an optional feature.
const allowed = {
  'oidcc-response-type-missing': ['PASSED', 'REVIEW'],
  'oidcc-prompt-login': ['REVIEW'],
  'oidcc-max-age-1': ['REVIEW'],
  'oidcc-ensure-registered-redirect-uri': ['REVIEW'],
  'oidcc-scope-address': ['SKIPPED'],
  'oidcc-scope-phone': ['SKIPPED'],
  'oidcc-scope-all': ['SKIPPED'],
  'oidcc-unsigned-request-object-supported-correctly-or-rejected-as-unsupported': ['SKIPPED'],
  'oidcc-ensure-request-object-with-redirect-uri': ['SKIPPED', 'REVIEW'],
}

// Warnings don't stop certification. Any other than these counts as a problem.
const knownWarnings = {
  // zitadel/oidc puts client_id in every ID token and can't be told not to, and
  // every app gets roles without asking. The last message sums up the others.
  'oidcc-server': [
    "EnsureIdTokenDoesNotContainNonRequestedClaims: id_token contains non-requested claim 'client_id'",
    "EnsureIdTokenDoesNotContainNonRequestedClaims: id_token contains non-requested claim 'roles'",
    'EnsureIdTokenDoesNotContainNonRequestedClaims: id_token contains non-requested claims.',
  ],
  // Apps get a name and username, not all 14 profile claims.
  'oidcc-scope-profile': ['VerifyScopesReturnedInUserInfoClaims'],
  // There are no levels of sign-in to report.
  'oidcc-ensure-request-with-acr-values-succeeds': [
    'ValidateIdTokenACRClaimAgainstAcrValuesRequest: An acr value was requested',
  ],
  // zitadel/oidc doesn't read the claims parameter.
  'oidcc-claims-essential': ['EnsureUserInfoContainsName'],
}

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms))
const onSuite = (page) => page.url().startsWith(SUITE)

async function api(method, path, body, type = 'application/json') {
  // The suite refuses plain HTTP that didn't come through an HTTPS proxy.
  const headers = { 'Content-Type': type, 'X-Forwarded-Proto': 'https' }
  const res = await fetch(API + path, { method, body, headers })
  const text = await res.text()
  if (!res.ok) throw new Error(`${method} ${path}: ${res.status} ${text.slice(0, 500)}`)
  return text ? JSON.parse(text) : undefined
}

async function suiteReady() {
  const deadline = Date.now() + 60_000
  for (;;) {
    try {
      return await api('GET', '/plan?length=1')
    } catch (err) {
      // fetch throws a TypeError when nothing answers.
      if (!(err instanceof TypeError)) throw err
      if (Date.now() > deadline) throw new Error('the suite did not start, see results/suite.log')
      await sleep(500)
    }
  }
}

async function open(page, { url, method }) {
  if (method !== 'POST') return page.goto(url)
  // Posted from the suite's address, since a real app's form is on another site.
  await page.goto(`${SUITE}/robots.txt`)
  const loaded = page.waitForEvent('load')
  await page.evaluate((target) => {
    const { origin, pathname, searchParams } = new URL(target)
    const form = Object.assign(document.createElement('form'), {
      method: 'POST',
      action: origin + pathname,
    })
    for (const [name, value] of searchParams) {
      form.append(Object.assign(document.createElement('input'), { name, value }))
    }
    document.body.append(form)
    form.submit()
  }, url)
  await loaded
}

async function uploadScreenshot(page, id, file) {
  const log = await api('GET', `/log/${id}`)
  const wanted = log.find((entry) => entry.upload && !entry.img)
  if (!wanted) return
  const image = await page.screenshot({ path: `${file}.jpg`, type: 'jpeg', quality: 80 })
  await api(
    'POST',
    `/log/${id}/images/${wanted.upload}`,
    `data:image/jpeg;base64,${image.toString('base64')}`,
    'text/plain',
  )
}

// Goes where the suite asks and does what a person would: sign in if there's a
// sign-in page, or leave an error page on screen.
async function visit(page, request, id, file) {
  await open(page, request)
  await Promise.race([
    page.waitForURL((url) => url.origin === SUITE),
    page.waitForLoadState('networkidle'),
  ])
  if (onSuite(page)) return
  await uploadScreenshot(page, id, file)
  if (!(await isSignInPage(page))) return
  // The suite only sees the redirect at the end, so it can't tell.
  if (new URL(request.url).searchParams.get('prompt') === 'none') {
    throw new Error('prompt=none showed the sign-in page')
  }
  await signIn(page, { login: LOGIN, password: PASSWORD })
  await page.waitForURL((url) => url.origin === SUITE)
}

async function drive(page, id, file) {
  let deadline = Date.now() + IDLE_TIMEOUT
  for (;;) {
    const { status } = await api('GET', `/info/${id}`)
    if (status === 'FINISHED' || status === 'INTERRUPTED') return
    if (Date.now() > deadline) {
      throw new Error(`still ${status}, with the browser on ${page.url().split('?')[0]}`)
    }
    if (status === 'WAITING') {
      const { browser } = await api('GET', `/runner/${id}`)
      const [request] = browser.urlsWithMethod
      if (request) {
        const url = encodeURIComponent(request.url)
        await api('POST', `/runner/browser/${id}/visit?url=${url}`)
        await visit(page, request, id, file)
        deadline = Date.now() + IDLE_TIMEOUT
        continue
      }
    }
    await sleep(200)
  }
}

async function runModule(browser, plan, { testModule, variant }) {
  const started = Date.now()
  const query = new URLSearchParams({
    test: testModule,
    plan: plan.id,
    variant: JSON.stringify(variant ?? {}),
  })
  const { id } = await api('POST', `/runner?${query}`)
  const file = `${RESULTS}/${testModule}`
  // A new context has no cookies, so every module starts signed out.
  const context = await browser.newContext({ ignoreHTTPSErrors: true })
  context.setDefaultTimeout(20_000)
  const page = await context.newPage()
  const problems = []
  let ok = true
  try {
    await drive(page, id, file)
  } catch (err) {
    ok = false
    problems.push(`runner: ${err.message}`)
    await page.screenshot({ path: `${file}-stuck.jpg`, type: 'jpeg' }).catch(() => {})
    await api('DELETE', `/runner/${id}`).catch(() => {})
  }
  await context.close()

  const [info, log] = await Promise.all([api('GET', `/info/${id}`), api('GET', `/log/${id}`)])
  await writeFile(`${file}.json`, JSON.stringify({ info, log }, null, 2))
  const known = knownWarnings[testModule] ?? []
  for (const { result, src, msg } of log) {
    if (result !== 'FAILURE' && result !== 'WARNING') continue
    const problem = `${src}: ${msg}`
    problems.push(`${result} ${problem}`)
    if (result === 'FAILURE' || !known.some((start) => problem.startsWith(start))) ok = false
  }
  const result = info.status === 'FINISHED' ? info.result : info.status
  const expected = allowed[testModule] ?? ['PASSED']
  if (!expected.includes(result) && !(result === 'WARNING' && known.length)) ok = false
  const seconds = Math.round((Date.now() - started) / 1000)
  console.log(`${ok ? ' ' : '✗'} ${testModule.padEnd(78)} ${result.padEnd(11)} ${seconds}s`)
  for (const problem of problems) console.log(`    ${problem}`)
  return ok
}

await suiteReady()
const browser = await chromium.launch()
let ran = 0
let bad = 0
for (const { name, variant } of plans) {
  const query = new URLSearchParams({ planName: name, variant: JSON.stringify(variant) })
  const plan = await api('POST', `/plan?${query}`, JSON.stringify(config))
  const modules = plan.modules.filter(
    ({ testModule }) => !filters.length || filters.some((filter) => testModule.includes(filter)),
  )
  if (!modules.length) continue
  console.log(`\n${name}`)
  // One at a time, because starting a module stops any other one that has the
  // same alias, and the alias is part of the redirect address.
  for (const module of modules) {
    if (!(await runModule(browser, plan, module))) bad++
    ran++
  }
}
await browser.close()

console.log(`\n${ran - bad} of ${ran} modules came out as expected`)
if (bad || !ran) process.exit(1)
