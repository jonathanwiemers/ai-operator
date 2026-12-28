import { ApiError } from './client'

// connectGitLab is the way to the GitLab connection after a request that
// needs one: the server answers 409 with its login path. back is where it
// returns to, a path of the Desk. The buttons are for a toast or an alert;
// undefined when the error is another one or its path is not safe.
export function connectGitLab(e: unknown, back: string) {
  const login = e instanceof ApiError ? e.data.login : undefined
  if (typeof login !== 'string' || !/^\/(?!\/)/.test(login)) return undefined
  return [{ label: 'Connect GitLab', to: `${login}?return=${encodeURIComponent(back)}`, external: true, color: 'neutral' as const, variant: 'outline' as const }]
}
