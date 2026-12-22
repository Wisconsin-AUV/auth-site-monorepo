// Opens a page the API serves rather than this app. In its own file so tests
// can replace it, since jsdom can't load pages.
export function leaveTo(path: string) {
  window.location.replace(path)
}
