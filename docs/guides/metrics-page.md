# The Metrics page

The Metrics page (`/metrics`, *Metrics* in the rail) shows what the work
cost, how fast it got done and how often it needed you, across every project
you may see. It has four tabs. It needs the research database (see
[Install](../getting-started/install.md#add-the-database)).

- **Overview:** the known cost, the
  [time per 100 merged lines](#how-long-the-work-takes), the merged issues and
  how often you were needed, each against the period before. Below them, the
  time and the spend as charts, each engine's 5-hour and 7-day usage windows,
  and the budgets of milestones on autopilot.
- **Cost:** where the money and the tokens went.
- **Speed:** how long milestones and issues took, and what held them.
- **Quality:** what needed you, what reviewers found, and how prompt versions
  compare.

![The Overview tab: cost, time, merged issues and how often you were needed, with a time and a spend chart](../assets/screenshots/costs.webp)

**Find a figure.** The links under the tabs jump to a section. Or press ⌘K
(Ctrl+K) and type a word, such as "stuck", "limit" or "tokens".

**Project and range** are at the top and apply to every tab. The range is the
last 30 days by default, 7 or 90 days, this month, last month, 12 months, or
your own dates, in your browser's days. A project's *Metrics* button opens
the page for that project. Everything is in the address, so a link shows
the same page, for example `/metrics?range=90d&project=team-a/shop&tab=speed`.
An old `/costs` link still works.

## Cost

Here you can also **group** by project, kind, model or engine, and filter by
**kind** and **engine**. At the top: the known cost of the range against the
period before, month to date against the same days of last month, calls,
metered tokens, the cache-read share, and the calls of unknown cost. Below:

- *Spend over time:* the known cost per day, week or month, one colour
  per group key (the top six, then *Other*).
- *Where it goes:* the known cost by project, kind, model or engine. A
  click on a project, kind or engine row filters the page.
- *This month:* this month's running cost as a line, last month's dashed.
- *Most expensive:* the top ten milestones, issues or runs of the range.
  Each opens its place in the Metrics tab.
- *Tokens:* the tokens by type, with the cache-read share.
- *Cost per 100 written lines:* by model, effort, step session or experiment
  arm. A row with fewer than 5 merged issues is greyed out. How to read it
  is in [Cost levers](cost-levers.md).

## How long the work takes

*Time to finish* on the **Speed** tab has two lines:

- **Elapsed** (solid): from the first run on a milestone's issues to its last
  merge, with nights, reviews and pauses.
- **Agents working** (dashed): the time the agents worked, planning included,
  added up. Two agents at the same time count twice, so more time was spent waiting than
  the gap between the lines shows.

**Per 100 lines** divides both by the merged production lines, so big and
small milestones compare. **Per milestone** is the median time of one
milestone. A milestone counts in the week of its last merge (the day in
short ranges, the month in long ones), as a whole. Milestones without
measured lines are left out; the chart says how many. With few milestones in
a week the line jumps, so look at the trend and at the *Milestones* column of
*Show as table*.

*Latest milestones* lists them one by one. Below:

- *Merged issues:* the issues merged, the median wall time (first run to
  merge), the median agent time, and the review and fix calls per issue.
- *Code:* the written and merged lines, and the cost per 100 merged
  production lines. See [Lines of code](lines-of-code.md).
- *Pauses:* see [Pauses](#pauses).

## Quality

- *Needed you:* the [cases](../concepts/glossary.md#case) an owner handled, in total and per milestone with a merge, who handled them over time (owner, pilot, operator), the pilot's share by kind, and the 10 most frequent causes you handled. A falling number per milestone means you are [needed less](when-you-are-needed.md). The operator records cases since version 2026.12.67. Days before you installed it show no cases, their milestones do not count, and a period that began before is not compared with.
- *Review findings:* what [reviewers find](prompt-versions.md#see-what-reviewers-find) most.
- *Prompt versions:* how issues went under each version of a prompt and of
  `CLAUDE.md`. See [Measure a prompt change](prompt-versions.md).
- *Context:* the median base context per role (what a fresh session holds
  before the agent starts) and the five tools whose results put the most
  tokens into the context.

While the page shows all projects, *Prompt versions* and *Context* show one
of them; pick it in the section.

## Export and limits

*Download CSV* saves the series or the breakdowns of the current filters as
a spreadsheet file. An unknown cost is an empty cell, never 0.

**Limits of the figures.**

- The cost is what the calls report or what the prices estimate, not an
  invoice.
- Calls without a cost are not in any cost figure or bar; they are counted
  next to it. Unmetered calls are never drawn as zero-token bars.
- A range that mixes old and new token bases says so once.
- Research counts from its first stored call; older research cost is on the
  research page only.
- Calls expire with `research.historyRetention` (the default is in the
  [chart values](../../charts/ai-operator/README.md#research)), so a range
  starts no earlier than that.

## Pauses

The *Pauses* section counts the [pauses](../concepts/glossary.md#pause) of
your autopilot milestones that started in the range:

- the pauses per bucket, stacked by kind, and the paused hours per bucket;
- tiles: the number of pauses, the paused time, the mean time to resume,
  and the pauses open now;
- tables by kind (count and time), by who resolved them and by how they
  ended;
- without a project filter, the same per project;
- the 10 longest pauses (project, milestone, kind, reason, length). Each
  opens the milestone's Cockpit.

A pause counts in the bucket where it started, with its full length; an
open one counts up to now. A pause that started before the range is left
out, even if it ended in it. Only milestone pauses count: an issue's
[hold](../concepts/glossary.md#hold) is not recorded as a pause yet. The
section reads at most the newest 20000 pause events; above that it says
"Counts only the newest 20000 pause events."

## Next

- [Budgets and spend](budgets-and-spend.md): what counts as spend, budgets,
  and the Metrics tab of a project or milestone.
- [Lines of code](lines-of-code.md): written and merged lines.
- [When you are needed](when-you-are-needed.md): what stops the work, and how
  to be needed less.
- [Cost levers](cost-levers.md): try cheaper settings side by side.
