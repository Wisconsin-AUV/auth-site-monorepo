export interface AppFields {
  name: string
  url: string
  // One address per line.
  signInUris: string
  signOutUris: string
  backchannelLogoutUri: string
}

export function parseUris(text: string): string[] {
  return text.split(/\s+/).filter(Boolean)
}
