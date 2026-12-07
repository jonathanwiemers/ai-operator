// What Resume on a hold says it does: the remedy the operator runs on a ciRed
// hold's resume (ItemHold resumeRemedy), else Resume. The command stays
// resume #N, so the operator decides on its own state, not a stale view's
// (D936-P2). Kept out of pauseCard.ts, which is in the initial bundle.

// resumeLabel is the Resume button's label for a hold with remedy.
export function resumeLabel(remedy: string | undefined): string {
  switch (remedy) {
    case 'retryJobs':
      return 'Retry failed jobs'
    case 'rebase':
      return 'Rebase'
    default:
      return 'Resume'
  }
}

// resumeAriaLabel names the issue as well: "Retry failed jobs of #12",
// "Rebase #12", "Resume #12".
export function resumeAriaLabel(remedy: string | undefined, iid: number): string {
  return remedy === 'retryJobs' ? `Retry failed jobs of #${iid}` : `${resumeLabel(remedy)} #${iid}`
}

// resumeRefusal is why the operator refuses Resume of a hold (ItemHold
// resumeRefused), or of a milestone pause without a hold (its
// resumeRefused); '' when Resume works. The button is disabled with it as
// visible text (D1022-P3).
export function resumeRefusal(hold: { resumeRefused?: string } | undefined, pause?: { resumeRefused?: string }): string {
  return ((hold ? hold.resumeRefused : pause?.resumeRefused) || '').trim()
}
