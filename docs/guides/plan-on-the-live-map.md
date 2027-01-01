# Plan on the live map

On the [live map](live-map.md) you can plan a
[milestone](../concepts/glossary.md#milestone) without leaving it: start a plan,
watch its [drafts](../concepts/glossary.md#plan-draft) take shape, undo a change,
and create the milestone. This page shows how, from the first sentence to the
first issue. Everything here also works on the page of the plan, except undo and
the marks for what changed.

You need Desk chat, and a project you may steer; see
[Who sees what](desk.md#who-sees-what).

## For example, a page with all payments

1. Open *Map* and press `T`. The panel opens. Under *To:* pick
   *A new plan in shop*.
2. Write *A page with all payments* and click **Send**. A dashed card appears,
   and the map goes to it.
3. Once the [planner](../concepts/glossary.md#planner) has answered, its drafts
   stand in the card, each with its requirements: R1, R2 and so on.
4. Write *make the export a milestone of its own*. After the answer the second
   draft says *New*. The first says *Changed* and names what left it, such as
   *Removed: R4 CSV export*.
5. You liked the first version better? Press *Undo* on the first draft in the
   panel. Press *Redo* to take that back.
6. Click *Open*, then *Create* on the first draft, and confirm. The draft says
   *Created as %118*. When the operator starts to plan it, the milestone's own card
   takes its place, and its issues follow.

## Start a plan

With the whole map in view you pick the project in *To:*. With a project in view
it is that project. A project shows only if you may start a plan in it.

*Send* starts the plan with your text as its first message. If no answer comes,
your text stays and you can send it again: it starts only one plan. The map goes
to the new card once it is there, but not if you have moved on or write
something else by then.

*Write it on the New plan page* takes your text along. Go there to
[pick an area](write-a-milestone.md#start-from-an-area), to
[attach files](attach-files-to-a-plan.md), or for a
[dormant project](../concepts/glossary.md#dormant-project), which is not on the map
yet. If no answer came to your text, look on the map first: the plan may have
started, and the page starts another one.

## Read a plan

A plan is a dashed sheet with its drafts side by side, in the order in which their
milestones are created.

| On a draft | Meaning |
|---|---|
| A dashed edge, *Planned* | it is no milestone yet |
| R1, R2, … | its requirements by number and first sentence; *and 3 more* when they do not all fit |
| *No numbered requirements* | the text has none; read it |
| *New*, *Changed* | what the last change did to the draft or the requirement |
| *Removed: R4 CSV export* | a requirement the last change took out |
| A solid edge, *Created as %118* | its milestone exists |

The map shows requirements and no issues: these exist only once the
milestone is planned. Drafts change when the planner has finished an answer, not
word by word. While it works, its circle stands at the plan.

Click the plan or a draft again, or *Open*, to read its page. There *Read it* shows
the whole text of a draft. The panel has the same button when a draft is in view.
To edit the text, follow *Edit the drafts, or create all at once* to the page of the
plan.

You write to the planner from the plan, a draft or the planner's circle. Its
questions are in the panel too, see
[Answer what needs you](live-map.md#answer-what-needs-you).

## Keep or undo a change

You find these buttons in the panel and on the page of the plan:

| Button | What it does |
|---|---|
| *Keep* | takes the marks away, in this browser only. You can still undo the change. |
| *Undo* | brings back the version before the last change: text, title and companions |
| *Redo* | takes the undo back |
| *Remove* | deletes a new draft after you confirm. Its text is lost. |

- There is one step of undo for each draft. The next change replaces it.
- It makes no difference who made the change, the planner or you.
- The planner is told about an undo with your next message, as after any edit of
  yours.
- If the draft changed in the meantime, nothing is undone. You read that, and see
  the current version.
- The first drafts of a plan have no marks. A plan from before this feature opens
  without them too, and you can undo its changes from the next one on.

Whoever may not steer the project sees the marks and *Keep*, and no other button.

## Create the milestone

*Create* stands on the first draft without a milestone, on the plan's page on the
map. It opens the [same dialog](write-a-milestone.md#draft-it-in-the-desk) as the page of
the plan, with *Spec*, *Autopilot* and the estimate of the cost. Nothing is created
before you confirm, and you need a connected GitLab account. If you have changed the
draft on the page of the plan and not saved it, save it there first.

After that the draft stays on the map until its milestone has a card, which comes
when the operator starts to plan it. The map then goes to the milestone if you still
look at the draft and are not writing. A milestone you created without *Spec* gets no
card, and its draft goes after an hour. A milestone that waits in the
[run order](milestone-order-and-timeline.md) says *Its issues come later*.

An old link to a draft leads to its milestone. A created draft is read-only: there is
nothing left to undo.

## Next

- [The live map](live-map.md): what the shapes, colours and lines mean.
- [Write a milestone](write-a-milestone.md): what makes a good spec, and how a plan
  becomes several milestones.
- [Plans API](../reference/plans-api.md#undo-a-change): the same from a script.
