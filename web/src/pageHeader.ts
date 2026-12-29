// pageHeaderUi is the :ui of every view's UPageHeader (decision 4, D626-P2):
// compact padding and the Desk's title size instead of Nuxt UI's landing-page
// look, so all headers match. Views pass it as is, without a wrapper.
// Layout: headline (eyebrow) above; the title with the actions (links slot)
// on its right, wrapping below it when narrow; one meta line (description)
// under them. RouteTabs follow the header directly.
export const pageHeaderUi = {
  root: 'border-0 py-0 mb-3',
  headline: 'mb-1 text-xs font-semibold text-(--text-3)',
  wrapper: 'flex-row flex-wrap items-center justify-between gap-x-3 gap-y-2',
  title: 'min-w-0 text-xl leading-tight font-semibold text-(--text) [overflow-wrap:anywhere]',
  links: 'flex flex-wrap items-center gap-2',
  description: 'mt-1 text-meta text-(--text-2) [overflow-wrap:anywhere]',
}

// toolbarUi is the :ui of the UDashboardToolbar at the top of a tab's content
// (decision 3, D672-P1): the tab's switches and filters on the left (#left),
// search or secondary items on the right (#right). Flat, without the
// dashboard's border and padding, and wrapping on phones. searchToolbarUi
// puts the right side on a row of its own below 760 px, so a search takes
// the full width, last.
export const toolbarUi = {
  root: 'mb-3 min-h-0 flex-wrap gap-x-3 gap-y-2 border-0 px-0 sm:px-0',
  left: 'min-w-0 flex-wrap',
  right: 'min-w-0 flex-wrap',
}
export const searchToolbarUi = { ...toolbarUi, right: `${toolbarUi.right} basis-full tablet:basis-auto` }

// pillTabsUi is the :ui of every pill switch (UTabs variant="pill" size="sm"
// :content="false") in a toolbar. Below 760 px each pill is a 44 px tap
// target (style.css), so the list drops its padding and is a 44 px row like
// the buttons and fields beside it, scrolling sideways inside the toolbar
// when the pills do not fit; the highlight, placed by Reka's
// --reka-tabs-indicator-* from the selected pill, is inset 4 px on every
// side (inset-y-1 is Nuxt UI's). Pills never shrink below their label, and
// the switch may shrink in its toolbar: both change nothing where the pills
// fit, as at 760 px and up; the rest is phone-only. The highlight casts no
// shadow (the quiet look). The selected label is white: Nuxt UI's is 3.2:1 on
// the red in dark, white is 5.4:1, as on primaryButton. The bundle budget left
// no room for more phone classes. Checked in e2e/toggles.spec.ts.
export const pillTabsUi = {
  root: 'min-w-0',
  list: 'max-tablet:overflow-x-auto max-tablet:p-0',
  indicator: 'shadow-none max-tablet:left-1 max-tablet:w-[calc(var(--reka-tabs-indicator-size)-8px)]',
  trigger: 'shrink-0 data-[state=active]:text-white',
  label: 'max-tablet:overflow-visible',
}
