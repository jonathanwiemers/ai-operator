// The Desk's client of the UI API (docs/contributing/design.md, "Desk API"): one function per
// route, named verb + resource, with path parameters as arguments and
// encoded here. Return types come from generated/views.ts. No get<T> or
// post<T> outside this file.
import { session } from './api'
import { signInAgain } from './signInAgain'
import type {
  About,
  ChatPage,
  ChatPostResponse,
  CostsTopView,
  DecisionsResponse,
  DependenciesView,
  DependencyDetail,
  CostsView,
  EstimateView,
  Feature,
  FollowUpMilestoneView,
  FeaturesResponse,
  GitLabStatusView,
  HistoryResponse,
  InboxResponse,
  IssueView,
  LessonAccepted,
  JobDetail,
  JobsView,
  LessonsView,
  LooseIssues,
  LooseOpen,
  Me,
  MetricsCasesView,
  MetricsCodeView,
  MetricsFindingsView,
  MetricsFlowView,
  MetricsPaceView,
  MetricsPausesView,
  MetricsVersionsView,
  MetricsView,
  MilestoneList,
  MilestoneView,
  ProblemThread,
  NoteView,
  OverviewView,
  PlanAreasView,
  PlanOverview,
  PlanDecisionHistoryView,
  PastMilestones,
  PlanMilestoneView,
  PlanView,
  ProjectDetail,
  ProjectSetSummary,
  ProjectSummary,
  PushInfo,
  PushSubscriptionRequest,
  ResearchCreated,
  ResearchForm,
  ResearchResponse,
  ResearchRunsPage,
  ResearchSummary,
  SearchResponse,
  SpendView,
  StreamPage,
  TaskResponse,
  ThreadPart,
  ThreadResponse,
  TimelineView,
} from './generated/views'
import type { PlanArea, ResearchAgent, ResearchDepth, ResearchView } from './generated/api'
import type { NoteCommandsResponse } from './generated/views'

// NotePosted answers a posted comment: the note, or the Desk commands it
// was sent as.
type NotePosted = NoteView | NoteCommandsResponse
import { decisionsSearch, type DecisionParams } from './decisions'
import { draftConflictFrom } from './planConflict'
import { plansPath } from './plansPath'
import type { DecisionAnswer } from './generated/store'
import type { ChatKind } from './types'

// DecisionsChanged is the 409 of a plan chat post whose answers name a
// decision version the plan no longer has: the wizard reloads them. It
// lives here, not in planWizard.ts, to keep that out of the initial bundle.
const decisionsChangedMessage = 'the decisions changed'
export class DecisionsChanged extends Error {
  constructor() {
    super(decisionsChangedMessage)
  }
}

export class NotFoundError extends Error {}

export class LoginRequiredError extends Error {}

// ApiError carries the server's error message.
export class ApiError extends Error {
  constructor(
    message: string,
    public status: number,
    // field: the request field the error is about, if the server names one.
    public field?: string,
    // data: the whole error body, for endpoints that add details.
    public data: Record<string, unknown> = {},
  ) {
    super(message)
  }
}

// loginRequired: sign in again by itself once (signInAgain.ts), else show
// the sign-in page.
function loginRequired(): never {
  if (!signInAgain()) session.loginRequired = true
  throw new LoginRequiredError('login required')
}

// get, post and del are the transport, private to this file: a new route
// gets a function below.
// With serverMessage, a failed answer's {error} becomes the ApiError's message
// and its body the ApiError's data.
async function get<T>(path: string, opts: { serverMessage?: boolean } = {}): Promise<T> {
  const resp = await fetch(`/api/v1${path}`, {
    headers: { Accept: 'application/json' },
    credentials: 'same-origin',
  })
  if (resp.status === 401) loginRequired()
  if (resp.status === 404) {
    throw new NotFoundError('not found')
  }
  if (!resp.ok) {
    const data = opts.serverMessage ? ((await resp.json().catch(() => ({}))) as { error?: string }) : {}
    throw new ApiError(data.error || `The server answered ${resp.status}.`, resp.status, undefined, data)
  }
  return (await resp.json()) as T
}

// Exported for closeHoldingIssue.ts (Finishing) and planUpload.ts (plan
// chat attachments): it keeps the initial chunk small.
// A FormData body (a file upload) goes as multipart, with the Content-Type
// the browser sets; the server's cross-origin check needs no header.
export async function post<T>(path: string, body: unknown): Promise<T> {
  const form = body instanceof FormData
  const resp = await fetch(path.startsWith('/oauth2/') ? path : `/api/v1${path}`, {
    method: 'POST',
    headers: { Accept: 'application/json', ...(!form && { 'Content-Type': 'application/json' }) },
    credentials: 'same-origin',
    body: form ? body : JSON.stringify(body),
  })
  if (resp.status === 401) loginRequired()
  const data = (await resp.json().catch(() => ({}))) as { error?: string; field?: string }
  if (!resp.ok) throw new ApiError(data.error ?? `The server answered ${resp.status}.`, resp.status, data.field, data)
  return data as T
}

// del sends a DELETE, or with method a PUT, whose answer the caller does not
// read. JSON.stringify(undefined) is no body.
async function del(path: string, body?: unknown, method = 'DELETE'): Promise<void> {
  const resp = await fetch(`/api/v1${path}`, {
    method,
    headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
    credentials: 'same-origin',
    body: JSON.stringify(body),
  })
  if (resp.status === 401) loginRequired()
  if (!resp.ok) {
    const data = (await resp.json().catch(() => ({}))) as { error?: string }
    throw new ApiError(data.error ?? `The server answered ${resp.status}.`, resp.status)
  }
}


// getMe: GET /me, the signed-in user and how users sign in.
export function getMe(): Promise<Me> {
  return get<Me>('/me')
}

// getFeatures: GET /features, unwrapped to the list of sections the user
// may see.
export async function getFeatures(): Promise<Feature[]> {
  return (await get<FeaturesResponse>('/features')).features
}

// getAbout: GET /about, the running version and the newest release.
export function getAbout(): Promise<About> {
  return get<About>('/about')
}

// getProjects: GET /projects, the projects the user may see.
export function getProjects(): Promise<ProjectSummary[]> {
  return get<ProjectSummary[]>('/projects')
}

// getProjectSets: GET /projectsets, the AgentProjectSets the user may see.
export function getProjectSets(): Promise<ProjectSetSummary[]> {
  return get<ProjectSetSummary[]>('/projectsets')
}

// getInbox: GET /inbox. The envelope is kept: the views read items and
// guard against a missing list.
export function getInbox(): Promise<InboxResponse> {
  return get<InboxResponse>('/inbox')
}

// getResearches: GET /researches, the researches the user may see.
export function getResearches(): Promise<ResearchSummary[]> {
  return get<ResearchSummary[]>('/researches')
}

// getResearch: GET /researches/{namespace}/{name}, the research with its
// latest run and result.
export function getResearch(namespace: string, name: string): Promise<ResearchResponse> {
  return get<ResearchResponse>(researchPath(namespace, name))
}

// getResearchRun: GET /researches/{namespace}/{name}/runs/{id}, one run of
// the research and its result.
export function getResearchRun(namespace: string, name: string, id: string): Promise<ResearchResponse> {
  return get<ResearchResponse>(`${researchPath(namespace, name)}/runs/${encodeURIComponent(id)}`)
}

function researchPath(namespace: string, name: string): string {
  return `/researches/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`
}

// getResearchRuns: GET /researches/{namespace}/{name}/runs, a page of the
// research's runs, newest first; before is the startedAt of the last run
// shown.
export function getResearchRuns(
  namespace: string,
  name: string,
  opts: { before?: string; limit?: number } = {},
): Promise<ResearchRunsPage> {
  const q = new URLSearchParams()
  if (opts.limit) q.set('limit', String(opts.limit))
  if (opts.before) q.set('before', opts.before)
  const qs = q.toString()
  return get<ResearchRunsPage>(`${researchPath(namespace, name)}/runs${qs ? `?${qs}` : ''}`)
}

// ResearchCreate is the body of POST /researches (Go: createResearchRequest,
// not a view); without agent the project's default runs it.
export interface ResearchCreate {
  project: string
  prompt: string
  depth: ResearchDepth
  view: ResearchView
  topics: string[]
  agent?: ResearchAgent
}

// createResearch: POST /researches, a one-off research. A 400 names the
// field it is about in ApiError.field.
export function createResearch(body: ResearchCreate): Promise<ResearchCreated> {
  return post<ResearchCreated>('/researches', body)
}

// deleteResearch: DELETE /researches/{namespace}/{name}.
export function deleteResearch(namespace: string, name: string): Promise<void> {
  return del(researchPath(namespace, name))
}

// getResearchForm: GET /research/form, what the new research form offers.
export function getResearchForm(): Promise<ResearchForm> {
  return get<ResearchForm>('/research/form')
}

// getOverview: GET /overview, the dashboard's Overview tab.
export function getOverview(): Promise<OverviewView> {
  const tz = Intl.DateTimeFormat().resolvedOptions().timeZone
  return get<OverviewView>(`/overview?tz=${encodeURIComponent(tz)}`)
}

function projectPath(namespace: string, name: string): string {
  return `/projects/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`
}

function milestonePath(namespace: string, name: string, iid: number | string): string {
  return `${projectPath(namespace, name)}/milestones/${encodeURIComponent(iid)}`
}

function taskPath(namespace: string, name: string, task: string): string {
  return `${projectPath(namespace, name)}/tasks/${encodeURIComponent(task)}`
}

// getProject: GET /projects/{namespace}/{name}, the project with its tasks
// grouped by milestone.
export function getProject(namespace: string, name: string): Promise<ProjectDetail> {
  return get<ProjectDetail>(projectPath(namespace, name))
}

// getLooseIssues: GET /projects/{namespace}/{name}/loose-issues, the loose
// issues queue; it needs no GitLab connection.
export function getLooseIssues(namespace: string, name: string): Promise<LooseIssues> {
  return get<LooseIssues>(`${projectPath(namespace, name)}/loose-issues`, { serverMessage: true })
}

// getLooseOpenIssues: GET /projects/{namespace}/{name}/loose-issues/open, the
// open issues without a milestone, read with the user's GitLab account.
export function getLooseOpenIssues(namespace: string, name: string): Promise<LooseOpen> {
  return get<LooseOpen>(`${projectPath(namespace, name)}/loose-issues/open`, { serverMessage: true })
}

// getDependencies: GET /dependencies, the open Renovate merge requests of
// the enabled projects, or of one (namespace/name).
export function getDependencies(project?: string): Promise<DependenciesView> {
  return get<DependenciesView>(project ? `/dependencies?project=${encodeURIComponent(project)}` : '/dependencies')
}

// getJobs: GET /jobs, the apps that may start jobs and 20 of their jobs, newest
// first, narrowed to a state and an app. before is next of the page before.
export function getJobs(q: { state?: string; client?: string; before?: string }): Promise<JobsView> {
  const params = new URLSearchParams(Object.entries(q).filter((e): e is [string, string] => !!e[1]))
  return get<JobsView>(params.size ? `/jobs?${params}` : '/jobs')
}

// getJob: GET /jobs/{uid}, one job with what its agent did.
export function getJob(uid: string): Promise<JobDetail> {
  return get<JobDetail>(`/jobs/${encodeURIComponent(uid)}`, { serverMessage: true })
}

// getLessons: GET /lessons, a view of the lessons proposals of every project,
// or of one (namespace/name). Results has pages: before is the older cursor of
// one, and lesson (0: none) makes a page go on until it holds that lesson.
export function getLessons(q: { view: 'decide' | 'results'; project?: string; before?: string; lesson?: number }): Promise<LessonsView> {
  const { view, project, before, lesson } = q
  return get<LessonsView>(`/lessons?${new URLSearchParams({ view, ...(project && { project }), ...(before && { before }), ...(lesson && { lesson: String(lesson) }) })}`)
}

// acceptLesson, dismissLesson and runLessons: POST .../lessons/{id}/accept,
// .../{id}/dismiss and .../lessons/run, for a lessons owner. 403 and 409
// carry the reason.
type LessonRef = { namespace: string; project: string; id: number }
export function acceptLesson(l: LessonRef): Promise<LessonAccepted> {
  return post<LessonAccepted>(`${projectPath(l.namespace, l.project)}/lessons/${l.id}/accept`, {})
}
// undoLesson: POST .../{id}/undo opens the issue that takes back a lesson that
// got worse; refused like an accept.
export function undoLesson(l: LessonRef): Promise<LessonAccepted> {
  return post<LessonAccepted>(`${projectPath(l.namespace, l.project)}/lessons/${l.id}/undo`, {})
}
export function dismissLesson(l: LessonRef, reason: string): Promise<unknown> {
  return post<unknown>(`${projectPath(l.namespace, l.project)}/lessons/${l.id}/dismiss`, reason ? { reason } : {})
}
export function runLessons(namespace: string, name: string): Promise<ChatPostResponse> {
  return post<ChatPostResponse>(`${projectPath(namespace, name)}/lessons/run`, {})
}

// getDependency: GET /projects/{namespace}/{name}/dependencies/{mr}, one
// Renovate merge request with its project; 404 when the task holds no entry.
export function getDependency(namespace: string, name: string, mr: string): Promise<DependencyDetail> {
  return get<DependencyDetail>(`${projectPath(namespace, name)}/dependencies/${encodeURIComponent(mr)}`)
}

// checkDependencies: POST .../dependencies/check, Check now: the operator
// lists the project's Renovate merge requests. what "{mr}/go", "{mr}/close"
// or "{mr}/dismiss" is Go ahead, Close MR or Dismiss; 403 and 409 carry the
// reason.
export function checkDependencies(namespace: string, name: string, what = 'check'): Promise<ChatPostResponse> {
  return post<ChatPostResponse>(`${projectPath(namespace, name)}/dependencies/${what}`, {})
}

// getProjectHistory: GET /projects/{namespace}/{name}/history, the
// project's activity per day over the last days, in the time zone tz.
export function getProjectHistory(namespace: string, name: string, days: number, tz: string): Promise<HistoryResponse> {
  const q = new URLSearchParams({ days: String(days), tz })
  return get<HistoryResponse>(`${projectPath(namespace, name)}/history?${q}`)
}

// getDecisions: GET /projects/{namespace}/{name}/decisions, the stored
// decisions of one milestone (0: the whole project), filtered by search
// and state (Decisions tab, R11).
export function getDecisions(namespace: string, name: string, params: DecisionParams): Promise<DecisionsResponse> {
  return get<DecisionsResponse>(`${projectPath(namespace, name)}/decisions${decisionsSearch(params)}`)
}

// getStream: GET /stream, a page of events. The query (project, milestone,
// issue, kinds, q, before, after, limit) is the caller's.
export function getStream(query: URLSearchParams): Promise<StreamPage> {
  return get<StreamPage>(`/stream?${query}`)
}

// getMilestones: GET /milestones, the open or done milestones, across
// projects or of one ("namespace/name").
export function getMilestones(opts: { state: 'open' | 'done' | 'all'; limit?: number; project?: string }): Promise<MilestoneList> {
  const q = new URLSearchParams({ state: opts.state })
  if (opts.limit) q.set('limit', String(opts.limit))
  if (opts.project) q.set('project', opts.project)
  return get<MilestoneList>(`/milestones?${q}`)
}

// getSearch: GET /search?q=, the issues and merge requests matching q.
export function getSearch(q: string): Promise<SearchResponse> {
  return get<SearchResponse>(`/search?${new URLSearchParams({ q })}`)
}

// getMilestone: GET /projects/{namespace}/{name}/milestones/{iid}.
export function getMilestone(namespace: string, name: string, iid: number | string): Promise<MilestoneView> {
  return get<MilestoneView>(milestonePath(namespace, name, iid))
}

// getPastMilestones: GET /projects/{namespace}/{name}/milestones/past, the finished ones,
// newest first.
export function getPastMilestones(namespace: string, name: string): Promise<PastMilestones> {
  return get<PastMilestones>(milestonePath(namespace, name, 'past'))
}

// getProblem: GET .../milestones/{iid}/problems/{id} (row id or
// issue-<iid>), a page of its thread; before pages back.
export function getProblem(
  namespace: string,
  name: string,
  iid: number | string,
  id: string,
  before?: string,
): Promise<ProblemThread> {
  const q = before ? `?${new URLSearchParams({ before })}` : ''
  return get<ProblemThread>(`${milestonePath(namespace, name, iid)}/problems/${encodeURIComponent(id)}${q}`)
}

// getLooseProblem: GET .../loose-issues/problems/{iid}, a page of an open
// queue problem's thread; before pages back.
export function getLooseProblem(namespace: string, name: string, iid: number, before?: string): Promise<ProblemThread> {
  const q = before ? `?${new URLSearchParams({ before })}` : ''
  return get<ProblemThread>(`${projectPath(namespace, name)}/loose-issues/problems/${iid}${q}`)
}

// getMilestoneIssue: GET .../milestones/{iid}/issues/{issue}, the issue's
// row with the name of its live task.
export function getMilestoneIssue(
  namespace: string,
  name: string,
  iid: number | string,
  issue: number | string,
): Promise<IssueView> {
  return get<IssueView>(`${milestonePath(namespace, name, iid)}/issues/${encodeURIComponent(issue)}`)
}

// getMilestoneThread: GET .../milestones/{iid}/thread, the comments of the
// milestone's tracking issue, read with the user's GitLab account.
export function getMilestoneThread(namespace: string, name: string, iid: number): Promise<ThreadResponse> {
  return get<ThreadResponse>(`${milestonePath(namespace, name, iid)}/thread`)
}

// postMilestoneNote: POST .../milestones/{iid}/notes, a message to the
// milestone's pilot on its tracking issue, in the user's GitLab name (the
// server adds the pilot prefix). With the bot's token, Desk commands go as
// chat commands instead (NoteCommandsResponse, noteNotice).
export function postMilestoneNote(namespace: string, name: string, iid: number, body: string): Promise<NotePosted> {
  return post<NotePosted>(`${milestonePath(namespace, name, iid)}/notes`, { body })
}

// createFollowUp: POST .../milestones/{iid}/followup, a milestone made of
// the retrospective's follow-ups (by number). A 409 lists the ones already
// taken in ApiError.data.taken.
export function createFollowUp(
  namespace: string,
  name: string,
  iid: number,
  body: { followUps: number[]; title: string; description: string },
): Promise<FollowUpMilestoneView> {
  return post<FollowUpMilestoneView>(`${milestonePath(namespace, name, iid)}/followup`, body)
}

function planPath(namespace: string, name: string, plan?: string): string {
  const base = `${projectPath(namespace, name)}/plans`
  return plan ? `${base}/${encodeURIComponent(plan)}` : base
}

// getPlans: GET /plans[?project=ns/name], the plans and projects of the
// plan lists. plansPath is the full path (tested in node); get adds /api/v1.
export function getPlans(project?: { namespace: string; name: string }): Promise<PlanOverview> {
  return get(plansPath(project).slice('/api/v1'.length))
}
export function getPlan(namespace: string, name: string, plan: string): Promise<PlanView> {
  return get(planPath(namespace, name, plan))
}
// getPlanDecisionHistory: GET …/plans/{plan}/decisions, every version and
// sign-off of the plan's decisions, newest first.
export function getPlanDecisionHistory(namespace: string, name: string, plan: string): Promise<PlanDecisionHistoryView> {
  return get(`${planPath(namespace, name, plan)}/decisions`)
}
// createPlan: POST …/plans with the plan's first message. With a clientKey, sending it
// again finds the first plan.
export function createPlan(
  namespace: string,
  name: string,
  body: { title?: string; message: string; source?: { dependencyUpdate: { mr: number } }; area?: PlanArea; clientKey?: string },
): Promise<PlanView> {
  return post(planPath(namespace, name), body)
}
// planAreas: GET …/plans/areas, the areas New plan offers for a project
// (its areas file on the default branch), and what is wrong with the file. A
// failure carries the server's reason (e.g. connect your GitLab account
// first). The alert below the field shows both (planAreas.ts).
export function planAreas(namespace: string, name: string): Promise<PlanAreasView> {
  return get(`${planPath(namespace, name)}/areas`, { serverMessage: true })
}
export function deletePlan(namespace: string, name: string, plan: string): Promise<void> {
  return del(planPath(namespace, name, plan))
}
export function getPlanChat(
  namespace: string,
  name: string,
  plan: string,
  opts: { before?: number; after?: number; limit?: number } = {},
): Promise<ChatPage> {
  const q = new URLSearchParams()
  if (opts.before) q.set('before', String(opts.before))
  if (opts.after) q.set('after', String(opts.after))
  if (opts.limit) q.set('limit', String(opts.limit))
  const qs = q.toString()
  return get(`${planPath(namespace, name, plan)}/chat${qs ? `?${qs}` : ''}`)
}
export function postPlanChat(
  namespace: string,
  name: string,
  plan: string,
  body: { body: string; clientKey: string; kind?: Exclude<ChatKind, 'command'>; decisions?: DecisionAnswer[] },
): Promise<ChatPostResponse> {
  // A 409 about stale decision versions is DecisionsChanged (the wizard reloads).
  return post<ChatPostResponse>(`${planPath(namespace, name, plan)}/chat`, body).catch((e: unknown) => {
    throw e instanceof ApiError && e.status === 409 && e.message === decisionsChangedMessage ? new DecisionsChanged() : e
  })
}
// planChange sends a change of a plan's drafts and answers the new view; a
// 409 with the server's view is DraftConflict, other errors ApiErrors.
async function planChange(method: 'PUT' | 'DELETE', path: string, body?: unknown): Promise<PlanView> {
  const resp = await fetch(`/api/v1${path}`, {
    method,
    headers: { Accept: 'application/json', ...(body === undefined ? {} : { 'Content-Type': 'application/json' }) },
    credentials: 'same-origin',
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (resp.status === 401) loginRequired()
  const data = (await resp.json().catch(() => ({}))) as Record<string, unknown> & { error?: string; field?: string }
  const conflict = draftConflictFrom(resp.status, data)
  if (conflict) throw conflict
  if (!resp.ok) throw new ApiError(data.error ?? `The server answered ${resp.status}.`, resp.status, data.field, data)
  return data as unknown as PlanView
}
// savePlanDraft: PUT .../draft of the draft key; a stale revision is DraftConflict.
export function savePlanDraft(
  namespace: string,
  name: string,
  plan: string,
  body: { key: number; baseRevision: number; draft: string },
): Promise<PlanView> {
  return planChange('PUT', `${planPath(namespace, name, plan)}/draft`, body)
}
// undoPlanDraft: PUT .../draft that swaps a draft with its version before the last
// change; a second one is a redo. A stale revision is DraftConflict.
export function undoPlanDraft(namespace: string, name: string, plan: string, body: { key: number; baseRevision: number }): Promise<PlanView> {
  return planChange('PUT', `${planPath(namespace, name, plan)}/draft`, { ...body, undo: true })
}
// deletePlanDraft: DELETE .../drafts/{key} of an uncreated draft.
export function deletePlanDraft(namespace: string, name: string, plan: string, key: number): Promise<PlanView> {
  return planChange('DELETE', `${planPath(namespace, name, plan)}/drafts/${key}`)
}
// orderPlanDrafts: PUT .../drafts/order, every draft key once.
export function orderPlanDrafts(namespace: string, name: string, plan: string, keys: number[]): Promise<PlanView> {
  return planChange('PUT', `${planPath(namespace, name, plan)}/drafts/order`, { keys })
}
export function raisePlanBudget(namespace: string, name: string, plan: string, maxBudgetUSD: string): Promise<PlanView> {
  return post(`${planPath(namespace, name, plan)}/budget`, { maxBudgetUSD })
}
export function createPlanMilestone(
  namespace: string,
  name: string,
  plan: string,
  body: { key: number; title: string; description: string; spec: boolean; autopilot: boolean },
): Promise<PlanMilestoneView> {
  return post(`${planPath(namespace, name, plan)}/milestone`, body)
}
// getEstimate: a plan's draft (key, the next to create without).
export function getEstimate(namespace: string, name: string, q: { plan: string; draft?: number }): Promise<EstimateView> {
  const params = new URLSearchParams({ plan: q.plan })
  if (q.draft) params.set('draft', String(q.draft))
  return get(`${projectPath(namespace, name)}/estimate?${params}`)
}

// dismissFollowUps: POST .../milestones/{iid}/followups/dismiss, the
// owner's "create none" on the retrospective's thread.
export async function dismissFollowUps(namespace: string, name: string, iid: number): Promise<void> {
  await post(`${milestonePath(namespace, name, iid)}/followups/dismiss`, {})
}

// getSpend: GET /spend, what a project, milestone, issue, task or run (task
// + run) cost, with the children of the next level.
export function getSpend(
  namespace: string,
  project: string,
  scope: { milestone?: number; issue?: number; task?: string; run?: number } = {},
): Promise<SpendView> {
  const params = new URLSearchParams({ namespace, project })
  if (scope.milestone) params.set('milestone', String(scope.milestone))
  if (scope.issue) params.set('issue', String(scope.issue))
  if (scope.task) params.set('task', scope.task)
  if (scope.run) params.set('run', String(scope.run))
  return get<SpendView>(`/spend?${params}`)
}

// CostsParams is the query of GET /costs (Go: parseCostParams, not a view):
// a named range or from and to (YYYY-MM-DD, inclusive, both), the grouping,
// the filters (project as "namespace/name") and the viewer's IANA time zone.
// Absent ones take the server's defaults (30d, project, UTC).
export interface CostsParams {
  range?: Exclude<CostsView['range'], 'custom'>
  from?: string
  to?: string
  group?: CostsView['group']
  project?: string
  kind?: string
  engine?: string
  tz?: string
}

// getCosts: GET /costs, what the projects the user may see cost over a
// range: series by the group, totals, breakdowns and the month's days.
export function getCosts(params: CostsParams = {}): Promise<CostsView> {
  return get<CostsView>(`/costs${costsQuery(params)}`)
}

// getCostsTop: GET /costs/top, the most expensive milestones, issues and
// runs of the same range and filters (group is ignored by the server).
export function getCostsTop(params: CostsParams = {}): Promise<CostsTopView> {
  return get<CostsTopView>(`/costs/top${costsQuery(params)}`)
}

// getCostsMetrics: GET /costs/metrics, the cost per merged line by arm,
// model, effort and step session and the context panel, for the same range
// and projects (group, kind and engine are ignored by the server).
export function getCostsMetrics(params: CostsParams = {}): Promise<MetricsView> {
  return get<MetricsView>(`/costs/metrics${costsQuery(params)}`)
}

// getMetricsCode and getMetricsFlow: GET /metrics/code and /metrics/flow,
// the lines and the merged issues of the same range and projects (group,
// kind and engine are ignored by the server).
export function getMetricsCode(params: CostsParams = {}): Promise<MetricsCodeView> {
  return get<MetricsCodeView>(`/metrics/code${costsQuery(params)}`)
}

export function getMetricsFlow(params: CostsParams = {}): Promise<MetricsFlowView> {
  return get<MetricsFlowView>(`/metrics/flow${costsQuery(params)}`)
}

// getMetricsPace: GET /metrics/pace, how long the milestones took that
// finished in the same range, of the same projects (group, kind and engine
// are ignored by the server).
export function getMetricsPace(params: CostsParams = {}): Promise<MetricsPaceView> {
  return get<MetricsPaceView>(`/metrics/pace${costsQuery(params)}`)
}

// getMetricsPauses: GET /metrics/pauses, the milestone pauses that started
// in the same range, of the same projects (group, kind and engine are
// ignored by the server).
export function getMetricsPauses(params: CostsParams = {}): Promise<MetricsPausesView> {
  return get<MetricsPausesView>(`/metrics/pauses${costsQuery(params)}`)
}

// getMetricsVersions: GET /metrics/versions, how issues went under each prompt
// and guide version with a call in the same range, of the same projects
// (group, kind and engine are ignored by the server).
export function getMetricsVersions(params: CostsParams = {}): Promise<MetricsVersionsView> {
  return get<MetricsVersionsView>(`/metrics/versions${costsQuery(params)}`)
}

// getMetricsFindings: GET /metrics/findings, the review findings of the same
// range and projects and their most frequent titles (group, kind and engine
// are ignored by the server).
export function getMetricsFindings(params: CostsParams = {}): Promise<MetricsFindingsView> {
  return get<MetricsFindingsView>(`/metrics/findings${costsQuery(params)}`)
}

// getMetricsCases: GET /metrics/cases, how often an owner was needed in the
// same range and projects (group, kind and engine are ignored by the server).
export function getMetricsCases(params: CostsParams = {}): Promise<MetricsCasesView> {
  return get<MetricsCasesView>(`/metrics/cases${costsQuery(params)}`)
}

// TimelineParams selects the timeline: a milestone (project as
// "namespace/name" and milestone iid), or a window of RFC 3339 times of at
// most 7 days, optionally of one project.
export type TimelineParams =
  | { project: string; milestone: number }
  | { from: string; to: string; project?: string }

// getTimeline: GET /timeline, the issue bars of a milestone or of a window
// across the viewer's projects; history is false without the history
// database.
export function getTimeline(params: TimelineParams): Promise<TimelineView> {
  const q = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== '') q.set(k, String(v))
  }
  return get<TimelineView>(`/timeline?${q}`)
}

function costsQuery(params: CostsParams): string {
  const q = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v) q.set(k, v)
  }
  const qs = q.toString()
  return qs ? `?${qs}` : ''
}

// getTask: GET /projects/{namespace}/{name}/tasks/{task}.
export function getTask(namespace: string, name: string, task: string): Promise<TaskResponse> {
  return get<TaskResponse>(taskPath(namespace, name, task))
}

// getTaskThread: GET .../tasks/{task}/thread, the comments of the task's
// issue, merge request and tracking issue, read with the user's GitLab
// account.
export function getTaskThread(namespace: string, name: string, task: string): Promise<ThreadResponse> {
  return get<ThreadResponse>(`${taskPath(namespace, name, task)}/thread`)
}

// postTaskNote: POST .../tasks/{task}/notes, a comment on one of the task's
// threads (steering), in the user's GitLab name.
export function postTaskNote(
  namespace: string,
  name: string,
  task: string,
  target: ThreadPart['target'],
  body: string,
): Promise<NotePosted> {
  return post<NotePosted>(`${taskPath(namespace, name, task)}/notes`, { target, body })
}

// getTaskChat: GET .../tasks/{task}/chat, the task's Desk chat (newest
// first).
export function getTaskChat(
  namespace: string,
  name: string,
  task: string,
  opts: { before?: number; after?: number; limit?: number } = {},
): Promise<ChatPage> {
  const params = new URLSearchParams()
  if (opts.before) params.set('before', String(opts.before))
  if (opts.after) params.set('after', String(opts.after))
  if (opts.limit) params.set('limit', String(opts.limit))
  const q = params.toString()
  return get<ChatPage>(`${taskPath(namespace, name, task)}/chat${q ? `?${q}` : ''}`)
}

// postTaskChat: POST .../tasks/{task}/chat, a Desk chat message, interrupt
// or command (retry-safe with clientKey).
export function postTaskChat(
  namespace: string,
  name: string,
  task: string,
  body: { body: string; clientKey: string; kind?: ChatKind },
): Promise<ChatPostResponse> {
  return post<ChatPostResponse>(`${taskPath(namespace, name, task)}/chat`, body)
}

// warmTask: POST .../tasks/{task}/warm wakes a pilot without a turn. Best
// effort: errors are ignored (the pilot just starts cold on the first turn).
export function warmTask(namespace: string, name: string, task: string): Promise<void> {
  return post<unknown>(`${taskPath(namespace, name, task)}/warm`, {}).then(
    () => undefined,
    () => undefined,
  )
}

// taskLogs: GET .../tasks/{task}/logs, the last tail lines of the task
// pod's runner or agent container log as plain text (owners only); with
// follow the server keeps writing new lines until the container stops.
async function taskLogs(namespace: string, name: string, task: string, container: string, tail: number, follow: boolean, signal?: AbortSignal): Promise<Response> {
  const q = new URLSearchParams({ container, tail: String(tail) })
  if (follow) q.set('follow', '1')
  const resp = await fetch(`/api/v1${taskPath(namespace, name, task)}/logs?${q}`, { credentials: 'same-origin', signal })
  if (resp.status === 401) loginRequired()
  if (resp.ok) return resp
  const data = (await resp.json().catch(() => ({}))) as { error?: string }
  throw new ApiError(data.error ?? `The server answered ${resp.status}.`, resp.status)
}

// getTaskLogs: the last tail lines of the log (see taskLogs).
export async function getTaskLogs(namespace: string, name: string, task: string, container: string, tail = 500): Promise<string> {
  return (await taskLogs(namespace, name, task, container, tail, false)).text()
}

// followTaskLogs: the last 500 lines of the log and what comes after, as a
// stream that ends when the container stops; abort signal to stop reading.
export async function followTaskLogs(namespace: string, name: string, task: string, container: string, signal: AbortSignal): Promise<ReadableStream<Uint8Array>> {
  const resp = await taskLogs(namespace, name, task, container, 500, true, signal)
  if (!resp.body) throw new Error('This browser cannot follow the log.')
  return resp.body
}

// transcriptURL: GET .../tasks/{task}/transcript, the task pod's live
// transcript as server-sent events. An EventSource is not a fetch, so the
// client gives its URL.
export function transcriptURL(namespace: string, name: string, task: string): string {
  return `/api/v1${taskPath(namespace, name, task)}/transcript`
}

// eventsURL: GET /events, the change events as server-sent events, for an
// EventSource.
export function eventsURL(): string {
  return '/api/v1/events'
}

// mapEventsURL: GET /map/events, the live map and its changes as server-sent
// events, for an EventSource.
export function mapEventsURL(): string {
  return '/api/v1/map/events'
}

// getGitLabStatus: GET /gitlab, whether the user's GitLab account is
// connected, and where to connect it.
export function getGitLabStatus(): Promise<GitLabStatusView> {
  return get<GitLabStatusView>('/gitlab')
}

// disconnectGitLab: POST /oauth2/gitlab/logout, forgets the user's GitLab
// token.
export async function disconnectGitLab(): Promise<void> {
  await post('/oauth2/gitlab/logout', {})
}

// pushRoutes are the push routes, handed to push.ts by its callers:
// importing client.ts there would split Vue's reactivity out of the initial
// bundle into a chunk of its own. info: GET /push, whether this Desk sends
// push notifications, and its key; put: PUT /push/subscription, stores or
// refreshes this device's subscription with its categories; remove: DELETE
// /push/subscription of an endpoint.
export const pushRoutes = {
  info: () => get<PushInfo>('/push'),
  put: (body: PushSubscriptionRequest) => del('/push/subscription', body, 'PUT'),
  remove: (endpoint: string) => del('/push/subscription', { endpoint }),
}

// logout: POST /oauth2/logout, then go where the server says (the
// provider's logout page, or the Desk).
export async function logout(): Promise<void> {
  const resp = await fetch('/oauth2/logout', { method: 'POST', credentials: 'same-origin' })
  let next = '/'
  if (resp.ok) {
    const body = (await resp.json()) as { redirect?: string }
    next = body.redirect ?? '/'
  }
  window.location.assign(next)
}
