import { useI18n } from "./i18n";
import { Check, CircleAlert, CircleMinus, Clock, ClockAlert, Hourglass, Pause, Square } from "lucide-react";
import type { TaskView } from "./api";
import { GenerationIndicator } from "./GenerationIndicator";

export function taskStatus(task: TaskView): string {
  if (task.error) return "failed";
  if (task.last_run?.status === "running" || task.last_run?.status === "queued") return task.last_run.status;
  if (!task.enabled) return "paused";
  if (!task.scheduler_registered) return "uninstalled";
  return task.last_run?.status || "scheduled";
}

const statuses = {
  scheduled: { icon: Clock, label: "Scheduled" },
  queued: { icon: Hourglass, label: "Queued" },
  paused: { icon: Pause, label: "Paused" },
  uninstalled: { icon: ClockAlert, label: "Schedule not installed" },
  completed: { icon: Check, label: "Completed" },
  unchanged: { icon: CircleMinus, label: "No significant changes" },
  stopped: { icon: Square, label: "Stopped" },
  failed: { icon: CircleAlert, label: "Failed" },
};

export function TaskStatusIcon({status}: {status: string}) {
  const {t}=useI18n();
  if (status === "running") return <span className="task-state-icon" title={t("Running")}><GenerationIndicator label={t("Task running")}/></span>;
  const {icon: Icon, label} = statuses[status as keyof typeof statuses] || statuses.scheduled;
  return <span className={`task-state-icon task-state-${status}`} role="img" aria-label={t(label)} title={t(label)}><Icon aria-hidden="true"/></span>;
}
