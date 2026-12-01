// The new-version offer (docs/contributing/web-ui.md, "New version"): the
// server writes its version into index.html's desk-version meta, the page
// reads it once and compares it with /about's version.

const dismissedKey = 'desk-version-dismissed'

// loadedVersion is the version of the server that served this page, '' when
// the meta is missing or empty.
export function loadedVersion(doc: Pick<Document, 'querySelector'> = document): string {
  return doc.querySelector('meta[name="desk-version"]')?.getAttribute('content')?.trim() ?? ''
}

// versionOffer is the server version to offer a reload for, or null: both
// versions are set, they differ (newer or older) and the user did not close
// the offer for that version.
export function versionOffer(loaded: string, about: string | null | undefined, dismissed: string | null): string | null {
  if (!loaded || !about || loaded === about || about === dismissed) return null
  return about
}

export function dismissedVersion(): string | null {
  try {
    return window.localStorage.getItem(dismissedKey)
  } catch {
    return null
  }
}

export function dismissVersion(version: string): void {
  try {
    window.localStorage.setItem(dismissedKey, version)
  } catch {
    // Without storage the offer comes back on the next page load.
  }
}
