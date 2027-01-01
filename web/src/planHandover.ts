// The text one wrote on the live map to start a plan, handed over to the New plan page.
// It goes through this tab's session storage, not the address, and is used once. The
// map keeps its own copy until the plan is started.
const key = 'desk-plan-handover'

// box is the text box on the map it is from (map/drafts.ts).
export interface Handover {
  text: string
  box: string
}

export function handOver(h: Handover) {
  try {
    sessionStorage.setItem(key, JSON.stringify(h))
  } catch {
    // Storage is blocked: the page opens empty, and the text stays on the map.
  }
}

export function takeOver(): Handover | null {
  try {
    const h = JSON.parse(sessionStorage.getItem(key) ?? 'null') as Handover | null
    sessionStorage.removeItem(key)
    return typeof h?.text === 'string' && typeof h.box === 'string' ? h : null
  } catch {
    return null
  }
}
