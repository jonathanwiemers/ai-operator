import assert from "node:assert/strict";
import { test } from "node:test";
import { areasAlert, areasFailed, problemLine } from "../src/planAreas.ts";

test("a problem names the area, the rule and what happened", () => {
  assert.equal(
    problemLine({
      entry: 12,
      name: "Client app",
      message: "description is longer than 200 characters",
      effect: "shortened",
    }),
    "Client app (entry 12): description is longer than 200 characters. Shortened here.",
  );
  assert.equal(
    problemLine({ entry: 4, message: "name is empty", effect: "leftOut" }),
    "Entry 4: name is empty. Left out.",
  );
  assert.equal(
    problemLine({ entry: 0, message: 'unknown key "features"' }),
    'The file: unknown key "features".',
  );
});

test("the alert lists at most 10 problems", () => {
  const problems = (n) =>
    Array.from({ length: n }, (_, i) => ({
      entry: i + 1,
      message: "name is empty",
      effect: "leftOut",
    }));
  assert.equal(areasAlert({ problems: [] }), null);
  const ten = areasAlert({ problems: problems(10) });
  assert.equal(ten.title, "Some areas in .ai-operator/areas.yaml have a problem");
  assert.equal(ten.lines.length, 10);
  assert.equal(ten.lines[9], "Entry 10: name is empty. Left out.");
  const more = areasAlert({ problems: problems(13) });
  assert.equal(more.lines.length, 11);
  assert.equal(more.lines[10], "and 3 more");
  assert.equal(more.doc, true);
});

test("an unreadable file and a failed request give the reason", () => {
  assert.deepEqual(areasAlert({ problems: [], warning: "yaml: line 3: oops" }), {
    title: "The areas file could not be read",
    lines: ["yaml: line 3: oops"],
    doc: true,
  });
  assert.deepEqual(areasFailed("connect your GitLab account first"), {
    title: "The areas could not be loaded",
    lines: ["connect your GitLab account first"],
    doc: false,
  });
});
