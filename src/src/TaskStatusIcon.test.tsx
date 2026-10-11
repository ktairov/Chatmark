import { renderToStaticMarkup } from "react-dom/server";
import { expect, it } from "vitest";
import type { TaskView } from "./api";
import { TaskStatusIcon, taskStatus } from "./TaskStatusIcon";

it.each([
  ["scheduled", "Scheduled"], ["running", "Task running"], ["queued", "Queued"],
  ["paused", "Paused"], ["uninstalled", "Schedule not installed"], ["completed", "Completed"],
  ["unchanged", "No significant changes"], ["stopped", "Stopped"], ["failed", "Failed"],
])("renders an accessible icon for %s", (status, label) => {
  const html = renderToStaticMarkup(<TaskStatusIcon status={status}/>);
  expect(html).toContain(`aria-label="${label}"`);
  expect(html).toContain(status === "running" ? "generation-indicator" : "<svg");
});

it("prioritizes active runs, then schedule availability, then the last result", () => {
  const task = {enabled: true, scheduler_registered: true, last_run: null} as TaskView;
  expect(taskStatus(task)).toBe("scheduled");
  expect(taskStatus({...task, last_run: {status: "failed"} as TaskView["last_run"]})).toBe("failed");
  expect(taskStatus({...task, scheduler_registered: false})).toBe("uninstalled");
  expect(taskStatus({...task, enabled: false})).toBe("paused");
  expect(taskStatus({...task, enabled: false, last_run: {status: "queued"} as TaskView["last_run"]})).toBe("queued");
});
