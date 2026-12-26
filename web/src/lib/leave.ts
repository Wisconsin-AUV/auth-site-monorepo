// Opens a page this app doesn't have here, because the API serves it or it's on
// another site. In its own file so tests can replace it, since jsdom can't
// load pages.
export function leaveTo(url: string) {
  window.location.replace(url)
}
