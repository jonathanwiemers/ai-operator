// The text boxes of the live map's panel (docs/specs/desk-live-map.spec.md,
// "A. Act on the map"). Each reader has its own Box, and so has each question
// one answers in words: what is typed stays in this browser's session as one
// types, until it was sent. A box outlives the panel and its card, so an
// answer that comes late changes the box it was sent from, never the one on
// the screen. No DOM here: node tests it.
import { effectScope, reactive, watch } from 'vue'

export interface Box {
  text: string
  // about: the message starts with the issue's number, until one takes it away.
  about: boolean
  sending: boolean
  // error is why the last send failed.
  error: string
  // unsure: no answer came to a comment, which may have been posted.
  unsure: boolean
  // lost: no answer came to a repeatable send, which may have arrived. Sending it from
  // here again is safe, elsewhere it is not.
  lost: boolean
}

// Kept is a box in the session's storage. key repeats a chat message safely;
// tried is the text it was sent with. posting: a comment may have been posted,
// also when the page went away meanwhile.
interface Kept {
  text: string
  about?: false
  key?: string
  tried?: string
  posting?: boolean
  lost?: boolean
}
interface Entry {
  box: Box
  key: string
  tried: string
  posting: boolean
}

const entries = new Map<string, Entry>()
// The boxes' watchers live as long as the page, not as the component that
// opened the box.
const scope = effectScope(true)
// The texts are of who is signed in: the next user of the browser has their own.
let owner = ''
export function draftsOf(user: string) {
  if (user !== owner) entries.clear()
  owner = user
}
export const storageKey = (id: string) => `desk-map-draft:${owner}:${id}`

function read(id: string): Kept | null {
  try {
    const d = JSON.parse(sessionStorage.getItem(storageKey(id)) ?? 'null') as Kept | null
    return typeof d?.text === 'string' ? d : null
  } catch {
    return null // no JSON, or storage is blocked
  }
}

function keep(id: string, e: Entry) {
  try {
    if (!e.box.text.trim()) return sessionStorage.removeItem(storageKey(id))
    const kept: Kept = { text: e.box.text, about: e.box.about ? undefined : false, key: e.key || undefined, tried: e.tried || undefined, posting: e.posting || e.box.unsure || undefined, lost: e.box.lost || undefined }
    sessionStorage.setItem(storageKey(id), JSON.stringify(kept))
  } catch {
    // The text then lasts as long as the page.
  }
}

function entry(id: string): Entry {
  const had = entries.get(id)
  if (had) return had
  const d = read(id)
  const e: Entry = {
    box: reactive({ text: d?.text ?? '', about: d?.about !== false, sending: false, error: '', unsure: !!d?.posting, lost: !!d?.lost }),
    key: d?.key ?? '',
    tried: d?.tried ?? '',
    posting: false,
  }
  entries.set(id, e)
  scope.run(() =>
    watch(
      [() => e.box.text, () => e.box.about],
      ([text]) => {
        if (!text.trim()) Object.assign(e.box, { error: '', unsure: false, lost: false })
        keep(id, e)
      },
      { flush: 'sync' },
    ),
  )
  return e
}

export const openBox = (id: string): Box => entry(id).box

// hasDraft: there is text for id. It is reactive once the box was opened.
export function hasDraft(id: string): boolean {
  return !!(entries.get(id)?.box.text ?? read(id)?.text)?.trim()
}

// Post is how a box is sent. repeatable: the server knows a message by its
// key, so sending it again is safe. refused: the error is an answer of the
// server, so nothing was posted. say puts it in words.
export interface Post<T> {
  send: (text: string, clientKey: string) => Promise<T>
  // prefix goes before the text ("#283: ").
  prefix?: string
  repeatable: boolean
  refused: (e: unknown) => boolean
  say: (e: unknown) => string
}

// sendBox sends the text of id once and empties the box when it went through;
// undefined when it did not, or when there was nothing to send. It never sends
// again by itself.
export async function sendBox<T>(id: string, post: Post<T>): Promise<T | undefined> {
  const e = entry(id)
  const text = e.box.text.trim()
  if (!text || e.box.sending) return undefined
  const full = (post.prefix ?? '') + text
  if (!e.key || e.tried !== full) e.key = crypto.randomUUID()
  e.tried = full
  e.posting = !post.repeatable
  Object.assign(e.box, { sending: true, error: '', unsure: false })
  keep(id, e)
  try {
    const out = await post.send(full, e.key)
    e.posting = false
    e.key = e.tried = ''
    Object.assign(e.box, { text: '', about: true })
    return out
  } catch (err) {
    e.posting = false
    const open = !post.refused(err)
    e.box.unsure = !post.repeatable && open
    // An answer now says nothing about an earlier send without one.
    e.box.lost ||= post.repeatable && open
    e.box.error = post.say(err)
    keep(id, e)
    return undefined
  } finally {
    e.box.sending = false
  }
}

// moveDraft takes the text along when one picks another reader for it. The
// other reader's own text stays, and so does one that is on its way.
export function moveDraft(from: string, to: string) {
  const [a, b] = [entry(from).box, entry(to).box]
  if (from === to || a.sending || b.sending || b.text.trim() || !a.text.trim()) return
  Object.assign(b, { text: a.text, about: a.about })
  Object.assign(a, { text: '', about: true })
}

// dropText empties the box of id after its text was used elsewhere, unless there is
// another one by now.
export function dropText(id: string, text: string) {
  const { box } = entry(id)
  if (!box.sending && box.text.trim() === text.trim()) Object.assign(box, { text: '', about: true })
}

// forgetBoxes drops what is in memory, as a reload does.
export const forgetBoxes = () => entries.clear()
