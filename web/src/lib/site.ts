import type { GetSessionResponse } from '@/gen/wisconsinauv/auth/v1/auth_pb'

// One build is served on two origins: auth has the sign-in pages, and id has
// accounts and the admin panel.
export type Site = 'auth' | 'id'

export function siteUrl(session: GetSessionResponse, site: Site): string {
  return site === 'auth' ? session.authUrl : session.idUrl
}

export function onSite(session: GetSessionResponse, site: Site): boolean {
  return new URL(siteUrl(session, site)).origin === window.location.origin
}
