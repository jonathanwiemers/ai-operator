# Desk: the quiet look

Status: the spec of a series of four milestones, run by autopilot. The
milestone descriptions in GitLab hold the full text; this file keeps the
goal, the decisions, the series and the [Steering log](#steering-log). The
styles are in [Desk styles](../contributing/design.md#desk-styles).

## Goal

1. The Desk's greys are neutral greys with no purple tint, in light and
   dark. The page body has the same colour as the card surface. The rail
   sits on a light grey of its own.
2. Cards and tiles have 6 px corners and no shadow at rest. A linked card or
   tile shows the `--surface-2` background on hover instead of a lift.
3. Text uses one type scale of five sizes: 12, 13, 14, 16 and 20 px. Page
   titles are 20 px. Section and card headings are in sentence case, never
   uppercase.
4. Tables are dense: a one-line row of a `DataList` table is at most 34 px
   high at 1280 px. The table head is quiet: 12 px grey text, no background
   band.
5. Every page shows this look. A check in `npm test` lists which files still
   use their own sizes, corners, shadows or uppercase, and fails when a new
   file starts to. The lists shrink to empty over the series.

## Decisions

- **D1 The look changes, the structure does not.** No route, tab, heading
  text, order, breadcrumb, data attribute or behaviour changes. Rejected:
  reworking navigation again.
- **D2 Quiet and dense, like a tool.** Neutral greys, one accent, tighter
  rows, smaller corners, fewer card borders. Rejected: airy and card-based,
  and fixing inconsistencies only.
- **D3 A series of four milestones.** The foundation first, then three page
  groups. The docs screenshots are the last requirement of the last
  milestone. Rejected: one milestone for the whole Desk.
- **D4 Only the greys change colour.** `--primary`, `--accent`,
  `--accent-2`, `--link`, `--focus`, `--brand-ink`, `--me-*`, `--pilot-*`,
  every `--tone-*`, `--segment-*` and `--chart-*` stay, in both schemes.
  Rejected: a new or neutral primary.
- **D5 System fonts.** `--font` and `--mono` stay. Rejected: a bundled
  typeface, for bundle and CSP cost.
- D6 is not used.
- **D7 Neutral palette.** `--bg`, `--surface`, `--surface-2`, `--surface-3`,
  `--border`, `--border-strong`, `--text`, `--text-2` and `--text-3` are
  pure greys in both schemes. `--bg` equals `--surface`: cards stand out by
  their border. The rail sits on `--surface-2`; its active item uses Nuxt
  UI's own highlight. The contrast tests decide the exact greys: `--text-3`
  keeps 4.5:1 on `--bg`, `--surface` and `--surface-2`. Rejected:
  Tailwind's slightly blue zinc scale, and a grey page under white cards.
- **D8 Corners and shadows.** `--radius` 6 px (cards, tiles, panels),
  `--radius-sm` 4 px (badges, chips, code), `--ui-radius` stays 4 px so
  buttons and inputs are 6 px. `--shadow` and `--shadow-hover` are `none`,
  and are deleted in the last milestone once no file uses them. Nuxt UI
  overlays keep their shadows. Rejected: a faint resting shadow.
- **D9 Type scale.** `text-xs` 12 px (table heads, eyebrows, captions, rail
  sub lines, chart legends), `text-meta` 13 px (meta lines, secondary text,
  breadcrumb, code; new in `@theme`), `text-sm` 14 px (body), `text-base`
  16 px (`h2`), `text-xl` 20 px (`h1`, a stat tile's value). `h3` and `.h3`
  are 13 px, 600, `--text-2`, sentence case, no letter spacing. Nothing is
  uppercase. Weights are 400, 500 and 600. Rejected: keeping 11 and
  11.5 px.
- **D10 Density.** A one-line `DataList` row is at most 34 px at 1280 px
  (`px-3 py-1.5` cells). The table head has no band: `text-xs` `--text-3`
  with a bottom border. `.page` pads 20/24/48 px, `.section` 24 px. Phone
  hit areas (44 px) and the widths 760/1180 px stay.
- **D11 Where cards stay.** Only for an object that stands alone: a stat
  tile, a pause, prompt or decision card, a project card, a Cockpit event, a
  chart, a dialog or sheet. A list or table sits on the page without a card,
  its rows split by 1 px `--border` dividers.
- **D12 Checks that shrink to zero.** Four conventions rules, all enforced:
  `raw-font-size`, `raw-radius`, `raw-shadow` and `uppercase`. Each skips
  `style.css` and starts with a skip list of the files that still have a
  hit; `skip entries still have hits` keeps the lists shrinking. Each page
  milestone removes its files; the last ends with all four lists empty.
  Rejected: report-only rules, which drift.
- **D13 Bundle caps rise as needed.** In this series, a merge request may
  raise any cap in `web/bundle-budget.json` to the new measurement plus
  0.1 kB. It logs the raise, with the measured value and the reason, in the
  budget's `note` and in the steering log below. Rejected: a fixed 0.3 kB
  allowance on the initial cap only.

## Milestones

1. **Desk: a quiet, dense look in the shell and the shared building
   blocks.** Tokens and element rules, the conventions rules, the shell,
   rail and bottom bar, the page header, stat tiles, `DataList`, badges and
   cost chips.
2. **Desk: the quiet look on the Overview, Inbox and project pages.**
3. **Desk: the quiet look on milestone, issue and task pages.**
4. **Desk: the quiet look on plans, Metrics, research and dependencies, with
   new docs screenshots.**

## Steering log

- Milestone 1, conventions rules: the skip lists start at 89 files for
  `raw-font-size`, 9 for `raw-radius`, 2 for `raw-shadow` and 13 for
  `uppercase` (besides `style.css`). The shell and the shared building
  blocks are on none of them.

- Milestone 1, tokens: the greys are light `#ffffff` (page and surface),
  `#f2f2f2`, `#e9e9e9`, `#e3e3e3`, `#cfcfcf`, text `#1c1c1c`, `#5c5c5c`,
  `#666666`; dark `#1c1c1c` (page and surface), `#252525`, `#2d2d2d`,
  `#303030`, `#444444`, text `#ececec`, `#b0b0b0`, `#959595`. Each is the
  grey nearest the old tinted value in luminance. `.section` was 28 px on
  main and is now 24 px, per D10. The bundle stayed within its caps
  (initial 131.0 kB, `costs` 177.9 kB); no cap was raised.
- Milestone 1, shell and building blocks: a milestone's Issues tab is not a
  `DataList` but its own grid table. To keep its one-line rows within 34 px,
  its head and rows take `py-1.5` and its head `text-xs` without uppercase,
  and badges are 20 px high; its card and other sizes stay for the milestone
  pages. The rail on `--surface-2` would hide Nuxt UI's active highlight
  (`bg-elevated` is `--surface-2`), so the rail sets `--ui-bg-elevated` to
  `--surface-3`. The bundle stayed within its caps (initial 131.0 kB,
  `costs` 177.9 kB); no cap was raised.
- Milestone 1, look check (narrowed): at 1280 px with the rail and Now &
  next open, the Issues tab's ten fixed columns leave its title column a few
  px wide, so titles wrap and those rows are taller than 34 px. The e2e look
  check therefore measures each row's padding and divider and adds a
  one-line cell (at most 34 px together), and measures whole only the rows
  that are one line. The Overview has no table, so its part checks the
  body, the stat tiles and the title. A follow-up for the milestone pages
  milestone: give the Issues table's title column room at 1280 px, then
  measure whole rows.

- Milestone 2, the Overview, Inbox and project pages: these files left the
  skip lists. `raw-font-size` (28 files): `NowNext`, `NowRail`,
  `OverviewPanel`, `ProjectCards`, `Dashboard`, `CockpitComposer`,
  `CockpitDecision`, `CockpitPart`, `CockpitStep`, `ProjectPinned`,
  `EventCard`, `CommandStatus`, `InboxList`, `MilestoneList`, `MilestoneRow`,
  `MilestoneSections`, `ProjectFinishing`, `ProjectQueue`, `QueueList`,
  `Board`, `LooseIssues`, `LooseNeeds`, `LoosePilotChat`,
  `LooseProblemHistory`, `OverviewTimeline`, `ProjectHistory`,
  `ProjectPanel` and `Stream`. `raw-radius` (2): `EventCard` and
  `ProjectHistory`. `raw-shadow`: no entry of this milestone's files was
  left to drop (the list stays at `Composer` and `DecisionCard`).
  `uppercase` (6): `NowNext`, `CockpitDecision`, `MilestoneList`, `Board`,
  `ProjectHistory` and `Stream`. Left, besides `style.css`: 61 files on
  `raw-font-size`, 7 on `raw-radius`, 2 on `raw-shadow` and 7 on
  `uppercase`. No bundle cap was raised in this milestone, and no
  requirement was narrowed, so no follow-up issue was opened.

- Milestone 3, the milestone, issue and task pages: these files left the
  skip lists. `raw-font-size` (28 files): `CompanionsList`,
  `MilestoneIssues`, `MilestonePanel`, `ui/Timeline`, `DecisionCard`,
  `DecisionChain`, `DecisionRevisit`, `MilestoneRetro`, `NoteThread`,
  `PauseCard`, `PauseCardCompact`, `ProblemFacts`, `ProblemThread`,
  `PromptCard`, `WhereItStands`, `WhereItStandsNeed`, `ChatAnswers`,
  `ChatTurn`, `ContextChart`, `ContextLayout`, `Conversation`,
  `IssueStream`, `LiveTranscript`, `TaskBody`, `TaskCard`, `TaskLogs`,
  `TranscriptLine` and `Issue`. `raw-radius` (2): `ContextChart` and
  `TranscriptLine`. `raw-shadow` (1): `DecisionCard`. `uppercase` (5):
  `MilestoneIssues`, `ui/Timeline`, `DecisionCard`, `MilestoneDecisions`
  and `IssueStream`. Left, besides `style.css`: 33 files on
  `raw-font-size`, 5 on `raw-radius` (`Composer`, `Markdown`, `ModelBar`,
  `SpendPanel`, `SignIn`), 1 on `raw-shadow` (`Composer`) and 2 on
  `uppercase` (`Composer`, `PlanDecisionCard`). The Issues table is a flat
  grid (no outer card, `px-3 py-1.5` cells, a quiet `text-xs` head with a
  bottom border); its ten fixed tracks stay (D16), so at 1280 px with the
  rail and Now & next open the title column is still a few px wide and the
  fixtures' titles wrap. The look check therefore keeps measuring each
  row's padding and divider plus a one-line cell, and measures whole only
  the rows that are one line (the Milestone 1 title-column follow-up stays
  open). The Timeline's key, row labels, wave heads and axis are `text-xs`
  in sentence case; segment colours, hatching and bar heights stay. Prompt
  and pause cards keep a bordered card with `--radius` and no shadow; the
  Retrospective's sections are flat lists. No bundle cap was raised, and no
  requirement was narrowed, so no follow-up issue was opened.

- Milestone 4, Metrics (R2, #1103): these files left the skip lists.
  `raw-font-size` (12 files): `Metrics`, `MetricsBreakdown`, `MetricsCode`,
  `MetricsContext`, `MetricsFlow`, `MetricsPauses`, `SpendPanel`,
  `MostExpensive`, `BudgetsSection`, `WhereItGoes`, `EngineUsage` and
  `ui/charts/ChartLegend`. `raw-radius` (2): `ModelBar` and `SpendPanel`,
  whose bars now take `--radius-sm`. Stat tiles and charts keep their
  bordered card; the Metrics tables, Most expensive, the budget rows and
  the Spend panel's tables sit flat on the page (D11). Legends, Where it
  goes' legend included, and chart tables are `text-xs`. No bundle cap was
  raised (`costs` measured 177.9 kB, initial 131.3 kB).

- Milestone 4, research, dependencies, sign-in and Not found (R3, #1104):
  these files left the skip lists. `raw-font-size` (7 files):
  `ResearchResult`, `DependenciesTable`, `Dependency`, `Research`,
  `ResearchNew`, `ResearchRun` and `Researches`. `raw-radius` (1):
  `SignIn`, whose logo now takes `--radius`. The research list and a
  research's run history are flat, rows split by 1 px `--border` dividers
  with a `--surface-2` hover, the row still one link (D11). The research
  form, a research's pending block, the sign-in panel and the Not found box
  keep a bordered card with `--radius` and no shadow. `Researches` and
  `NotFound` no longer use `--shadow` or `--shadow-hover`. No bundle cap was
  raised (`costs` measured 177.9 kB, initial 131.2 kB).

- Milestone 4, shared widgets and the end of the skip lists (R4, #1105):
  `Composer`, `Markdown`, `blocks/HeadingBlock`, `blocks/ItemsBlock` and
  `ui/SwipeTabs` left the lists; `ui/DeskChat` had no hit. The four lists
  are `style.css` only, and `conventions: the look rules skip nothing`
  asserts it. The composer's text box and its menus take `--radius`, no
  shadow, `text-xs` group heads in sentence case. Markdown's sizes and
  corners moved to `style.css` beside the other `.md` rules, since its
  elements come from the renderer and take no classes: code is 13 px, the
  doc headings 16/14/13 px, code, `pre` and `kbd` `--radius-sm`. The two
  18 px sizes went to the scale: the top heading block to `text-xl`, the
  swipe panel label to `text-base`. `--shadow` and `--shadow-hover` are
  deleted, and `.card` lost its `box-shadow`. No bundle cap was raised
  (initial 131.2 kB, `costs` 177.9 kB).

- Milestone 4, plans, Metrics, research and dependencies, with new docs
  screenshots: these files left the skip lists. `raw-font-size` (33 files):
  `PlanCreateDialog`, `PlanDecisionCard`, `PlanDraftTab`, `PlanList`,
  `PlanRow`, `PlanSources`, `PlanUsage`, `TurnSources` and `PlanNew` (R1);
  `Metrics`, `MetricsBreakdown`, `MetricsCode`, `MetricsContext`,
  `MetricsFlow`, `MetricsPauses`, `SpendPanel`, `MostExpensive`,
  `BudgetsSection`, `WhereItGoes`, `EngineUsage` and
  `ui/charts/ChartLegend` (R2); `ResearchResult`, `DependenciesTable`,
  `Dependency`, `Research`, `ResearchNew`, `ResearchRun` and `Researches`
  (R3); `Composer`, `Markdown`, `blocks/HeadingBlock`, `blocks/ItemsBlock`
  and `ui/SwipeTabs` (R4). `raw-radius` (5): `ModelBar`, `SpendPanel`,
  `SignIn`, `Composer` and `Markdown`. `raw-shadow` (1): `Composer`.
  `uppercase` (2): `PlanDecisionCard` and `Composer`. All four lists now
  hold `style.css` only, where the tokens and the type scale live, and
  `conventions: the look rules skip nothing` keeps them so. `--shadow` and
  `--shadow-hover` are deleted from `style.css`. The plan list (Drafting,
  Milestones created) and the research list are flat, dense rows with
  dividers and no card; a plan decision card, the stat tiles and charts,
  the research form and pending block, the sign-in panel and the Not found
  box stay bordered cards with `--radius` and no shadow. No bundle cap was
  raised (initial at most 131.3 kB, `costs` 177.9 kB), and no requirement
  was narrowed, so no follow-up issue was opened. The docs screenshots were
  retaken with `make docs-screenshots` (#677, #678): all nine, with
  `account-menu` and `metrics-filters` committed for the first time, and
  `project-stream` and `milestone-pilot` back on their guide pages. The
  Overview shots now open `?tab=cockpit`, since the Overview opens on
  *Projects*.

The log is closed: the quiet-look series is done.
