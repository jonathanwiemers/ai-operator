// The looks of the Metrics page's selects (docs/contributing/web-ui.md,
// "Filters"): 44 px high on phones, as wide as their longest label above.
const control = 'text-base/5 tablet:text-sm/5'

export const inputUi = { base: control }

export const selectProps = {
  trailingIcon: 'i-lucide-chevron-down',
  selectedIcon: 'i-lucide-check',
  class: 'min-h-11 w-full tablet:min-h-0 tablet:w-auto tablet:min-w-36',
  ui: { base: control, item: 'min-h-11 tablet:min-h-0' },
} as const

export const menuProps = {
  ...selectProps,
  valueKey: 'value',
  searchInput: { placeholder: 'Search…', ui: { base: control } },
} as const
