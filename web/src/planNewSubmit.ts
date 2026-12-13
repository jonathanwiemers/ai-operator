// The submit of the New plan page (milestone "Desk plans: attach screenshots
// and files", R8): the files upload first, in order, then the plan is created
// with their links in the first message. A failed upload creates no plan.
import { bodyTooLong, uploadAll, withAttachments } from "./attachments.ts";
import type { PlanArea } from "./generated/api.ts";

// PlanSourceBody is the source of a create: a Renovate merge request.
type PlanSourceBody = { dependencyUpdate: { mr: number } };

export type StartPlanResult<P> =
  { plan: P } | { error: string; status?: number };

export async function startPlan<P>(args: {
  files: File[];
  message: string;
  title: string;
  upload: (f: File) => Promise<{ markdown: string }>;
  // source links the plan to a Renovate merge request (POST …/plans).
  source?: PlanSourceBody;
  // area is the part of the project the plan is about; unset is General.
  area?: PlanArea;
  create: (body: {
    message: string;
    title?: string;
    source?: PlanSourceBody;
    area?: PlanArea;
  }) => Promise<P>;
}): Promise<StartPlanResult<P>> {
  const { files, message, upload, create, source, area } = args;
  const title = args.title.trim();
  let body = message;
  if (files.length) {
    if (bodyTooLong(message))
      return { error: "The message is larger than 16 KiB." };
    const up = await uploadAll(files, upload);
    if ("error" in up)
      return { error: up.error, ...(up.status ? { status: up.status } : {}) };
    body = withAttachments(message, up.markdown);
    if (bodyTooLong(body))
      return {
        error: "The message with its attachment links is larger than 16 KiB.",
      };
  }
  return {
    plan: await create({
      message: body,
      ...(title ? { title } : {}),
      ...(source ? { source } : {}),
      ...(area ? { area } : {}),
    }),
  };
}
