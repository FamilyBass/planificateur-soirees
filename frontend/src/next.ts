/**
 * Adresse de retour après connexion (`?next=`), utilisée par les applications
 * sœurs (ex. le téléchargeur sur dl.familybass.com) qui délèguent leur
 * authentification à Family Planning.
 *
 * Pour éviter toute redirection ouverte, seules les adresses du même domaine
 * sont acceptées : depuis planning.familybass.com, `familybass.com` et ses
 * sous-domaines ; en local (localhost / IP), le même hôte quel que soit le port.
 */
export function safeNext(search: string = window.location.search, here: Location | URL = window.location): string | null {
  const raw = new URLSearchParams(search).get('next')
  if (!raw) return null
  let target: URL
  try {
    target = new URL(raw)
  } catch {
    return null
  }
  if (target.username || target.password) return null
  if (target.protocol !== 'https:' && !(target.protocol === 'http:' && here.protocol === 'http:')) return null

  const host = here.hostname.toLowerCase()
  const dest = target.hostname.toLowerCase()
  const isLocal = host === 'localhost' || /^[\d.]+$/.test(host) || host.includes(':')
  if (isLocal) return dest === host ? target.href : null

  const labels = host.split('.')
  const base = labels.length >= 3 ? labels.slice(1).join('.') : host
  return dest === base || dest.endsWith('.' + base) ? target.href : null
}
