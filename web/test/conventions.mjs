// Matchers of the conventions check (conventions.test.mjs).

// Blank out comments, keeping line structure, so a colour or call named in a
// comment is not a hit. Strings are left alone (a colour is often one).
export function stripComments(src, kind) {
  const blank = (m) => m.replace(/[^\n]/g, ' ')
  let out = src.replace(/\/\*[\s\S]*?\*\//g, blank)
  if (kind === 'vue') out = out.replace(/<!--[\s\S]*?-->/g, blank)
  // `//` line comments, but not the one in `https://`.
  out = out.replace(/(^|[^:\w"'`])\/\/[^\n]*/g, (m, p) => p + blank(m.slice(p.length)))
  return out
}

const COLOUR = /#[0-9a-fA-F]{8}\b|#[0-9a-fA-F]{6}\b|#[0-9a-fA-F]{3,4}\b|\b(?:rgba?|hsla?|oklch)\(/g
const HTML = /v-html|\binnerHTML\b|\bouterHTML\b|\binsertAdjacentHTML\b/g
const MEDIA_WIDTH = /@media[^{]*/g
// The three widths (docs/contributing/design.md, "Widths"): a tablet or desktop rule
// starts at 760 or 1180 px, a rule below one ends a hundredth under it, so the
// two never match together (Tailwind's tablet: and desktop: are min-width).
const ALLOWED_WIDTHS = { min: new Set(['760', '1180']), max: new Set(['759.98', '1179.98']) }

// Names the file imports from api.ts, among get and post (maybe renamed).
export function apiHelpers(src) {
  const names = new Set()
  const re = /import\s*\{([^}]*)\}\s*from\s*['"][^'"]*\/api(?:\.ts)?['"]/g
  for (const m of src.matchAll(re)) {
    for (const part of m[1].split(',')) {
      const [orig, alias] = part.trim().split(/\s+as\s+/)
      if (orig === 'get' || orig === 'post') names.add(alias || orig)
    }
  }
  return names
}

function lineOf(src, index) {
  let n = 1
  for (let i = 0; i < index; i++) if (src.charCodeAt(i) === 10) n++
  return n
}

function scan(src, re, filter) {
  const hits = []
  for (const m of src.matchAll(re)) {
    if (!filter || filter(m)) hits.push(lineOf(src, m.index))
  }
  return hits
}

// Blank out quoted strings in the <script> blocks of a .vue file (keeping line
// structure), so a tag named in a string literal is not a hit. The template's
// attributes are quoted too, so it is left alone.
function blankScriptStrings(src) {
  const blank = (m) => m.replace(/[^\n]/g, ' ')
  const strings = /'(?:[^'\\\n]|\\.)*'|"(?:[^"\\\n]|\\.)*"|`(?:[^`\\]|\\.)*`/g
  return src.replace(/(<script\b[^>]*>)([\s\S]*?)(<\/script>)/g, (_, a, body, c) => a + body.replace(strings, blank) + c)
}

const RAW_TAG = /<(?:button|select|textarea|progress)\b|<input\b[^>]*?\btype\s*=\s*["']?(?:checkbox|radio|range)\b/g

// Raw form controls in a .vue file, which Nuxt UI has components for. Run it
// on stripComments output.
export function rawControls(src) {
  return scan(blankScriptStrings(src), RAW_TAG)
}

export function htmlInjection(src) {
  return scan(src, HTML)
}

export function rawColours(src) {
  // `#` followed by hex in a URL fragment or an id selector is rare in
  // these files; `&#123;`-style entities are skipped.
  return scan(src, COLOUR, (m) => src[m.index - 1] !== '&')
}

export function apiCalls(src) {
  const hits = new Set()
  for (const l of scan(src, /\b(?:get|post)</g, (m) => !/function\s+$/.test(src.slice(Math.max(0, m.index - 12), m.index)) && src[m.index - 1] !== '.')) hits.add(l)
  const names = apiHelpers(src)
  const alt = ['get', 'post', ...names].join('|')
  for (const l of scan(src, new RegExp(`await\\s+(?:${alt})\\s*\\(`, 'g'))) hits.add(l)
  for (const n of names) {
    for (const l of scan(src, new RegExp(`(?<![.\\w])${n}\\s*\\(`, 'g'))) hits.add(l)
  }
  return [...hits].sort((a, b) => a - b)
}

export function strayBreakpoints(src) {
  const hits = []
  for (const m of src.matchAll(MEDIA_WIDTH)) {
    for (const w of m[0].matchAll(/(min|max)-width\s*:\s*(\d+(?:\.\d+)?)px/g)) {
      if (!ALLOWED_WIDTHS[w[1]].has(w[2])) hits.push(lineOf(src, m.index))
    }
    // A width in px that is not in a min-width or max-width feature.
    const all = m[0].match(/\d+(?:\.\d+)?px/g) ?? []
    const named = m[0].match(/(?:min|max)-width\s*:\s*\d+(?:\.\d+)?px/g) ?? []
    if (all.length > named.length) hits.push(lineOf(src, m.index))
  }
  return [...new Set(hits)]
}

// A positive tabindex (Decision 6 of docs/specs/desk-accessible.spec.md):
// the tab order follows the page's order. As an attribute (`tabindex="1"`,
// `:tabindex="2"`), a property (`el.tabIndex = 1`) or an argument
// (`setAttribute('tabindex', '1')`); 0 and -1 are fine.
const TABINDEX = /\btab[iI]ndex["']?\s*[=:,]\s*["'`]?\s*\+?0*[1-9]/g

export function positiveTabindex(src) {
  return scan(src, TABINDEX)
}

// A live region of its own (Decision 7 of docs/specs/desk-accessible.spec.md):
// components announce through useAnnounce(); App.vue renders its two regions.
// aria-live="off" (turning a role's implicit one off) is fine.
const LIVE = /\baria-live\s*=\s*["']?(?!off\b)\w/g

export function liveRegions(src) {
  return scan(src, LIVE)
}

// A status dot with no text (Decision 8 of docs/specs/desk-accessible.spec.md:
// no status by colour alone): a <Badge> with `dot` (or `:dot`) whose slot has
// no text once tags are removed, and no `label` (or `:label`) to name the
// state. Run it on stripComments output.
const BADGE = /<Badge\b((?:[^>"']|"[^"]*"|'[^']*')*?)(\/?)>/g

export function silentDots(src) {
  return scan(src, BADGE, (m) => {
    const attrs = m[1].replace(/"[^"]*"|'[^']*'/g, '""')
    if (!/(?:^|\s)(?::|v-bind:)?dot(?=[\s=]|$)/.test(attrs)) return false
    if (/(?:^|\s)(?::|v-bind:)?label\s*=/.test(attrs)) return false
    if (m[2] === '/') return true
    const start = m.index + m[0].length
    const end = src.indexOf('</Badge>', start)
    const slot = src.slice(start, end < 0 ? src.length : end)
    return slot.replace(/<[^>]*>/g, '').trim() === ''
  })
}

// A vertical scroll of its own (docs/contributing/web-ui.md, "Scrolling and
// order"): a Tailwind overflow class (with variants) or a CSS overflow
// declaration. overflow-x-*, -hidden and -clip are fine. A tag carrying
// data-scroll="<kind>", or a scoped-CSS rule whose selector names
// `[data-scroll`, is on the allow-list. Run it on stripComments output.
const SCROLL_CLASS = /(?<![\w-])overflow(?:-y)?-(?:auto|scroll)(?![\w-])/g
const SCROLL_CSS = /(?<![\w-])overflow(?:-y)?\s*:\s*(?:auto|scroll)\b/g
const SCROLL_KIND = /\bdata-scroll\s*=\s*["'](?:page|menu|listbox|palette|rail|sheet|dialog|panel|textbox)["']/

// End of the tag opening at `start` (quote-aware), or -1.
function tagEnd(src, start) {
  let q = ''
  for (let i = start + 1; i < src.length; i++) {
    const c = src[i]
    if (q) {
      if (c === q) q = ''
    } else if (c === '"' || c === "'") q = c
    else if (c === '>') return i
  }
  return -1
}

export function rawScrolls(src) {
  const hits = []
  const re = new RegExp(`${SCROLL_CLASS.source}|${SCROLL_CSS.source}`, 'g')
  for (const m of src.matchAll(re)) {
    // A selector such as [class*='overflow-y-auto'] names the class, it does not scroll.
    if (/\*=\s*["']$/.test(src.slice(Math.max(0, m.index - 4), m.index))) continue
    let start = -1
    for (const t of src.slice(0, m.index).matchAll(/<[A-Za-z]/g)) start = t.index
    const end = start < 0 ? -1 : tagEnd(src, start)
    if (end > m.index) {
      if (SCROLL_KIND.test(src.slice(start, end + 1))) continue
    } else {
      const open = src.lastIndexOf('{', m.index)
      const sel = src.slice(Math.max(src.lastIndexOf('}', open), src.lastIndexOf(';', open), 0), Math.max(open, 0))
      if (open >= 0 && sel.includes('[data-scroll')) continue
    }
    hits.push(lineOf(src, m.index))
  }
  return hits
}

// The quiet look (docs/contributing/web-ui.md#conventions-check, Decision 12 of
// docs/specs/desk-quiet-look.spec.md): the type scale, the corners, the
// shadows and the case come from style.css. Run them on stripComments output.
const FONT_SIZE = /(?<![\w-])text-\[(?:length:[^\]]*|\d*\.?\d+(?:px|rem|em|%)?)\]|(?<![\w-])font-size\s*:/g
const RADIUS = /(?<![\w-])border-radius\s*:|(?<![\w-])rounded(?:-(?:t|b|l|r|s|e|tl|tr|bl|br|ss|se|es|ee))?-(?:\[|(?:xl|2xl|3xl)(?![\w-]))/g
const SHADOW = /(?<![\w-])box-shadow\s*:|(?<![\w-])shadow-(?:(?:sm|md|lg|xl|2xl)(?![\w-])|\[)/g
const UPPERCASE = /(?<![\w-])uppercase(?![\w-])/g

export function rawFontSizes(src) {
  return scan(src, FONT_SIZE)
}

export function rawRadii(src) {
  return scan(src, RADIUS)
}

export function rawShadows(src) {
  return scan(src, SHADOW)
}

export function uppercaseUses(src) {
  return scan(src, UPPERCASE)
}
