import { ApiError } from './client'

// connectGitLab is the way to the GitLab connection after a request that
// needs one: the server answers 409 with its login path. back is where it
// returns to, a path of the Desk. The buttons are for a toast or an alert;
// undefined when the error is another one or its path is not safe.
export function connectGitLab(e: unknown, back: string) {
  const login = e instanceof ApiError ? e.data.login : undefined
  if (typeof login !== 'string' || !/^\/(?!\/)/.test(login)) return undefined
  return [{ label: 'Connect GitLab', to: connectURL(login, back), external: true, color: 'neutral' as const, variant: 'outline' as const }]
}

// connectURL is the login of the user's GitLab status, which returns to back.
export const connectURL = (login: string, back: string) => `${login}?return=${encodeURIComponent(back)}`

// A connection that failed comes back with its reason as a code in the address
// (gitlab_error): connectError is the fixed text for it.
const errorTexts: Record<string, string> = {
  expired: 'the connection took too long',
  state: 'the answer did not match the request',
  refused: 'GitLab refused it',
  token: 'GitLab did not hand out a token',
}
export const connectError = (code: string) => `Connecting GitLab did not work: ${errorTexts[code] ?? 'it failed'}. Try again.`
