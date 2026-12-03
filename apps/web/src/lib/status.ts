import type { WorkerState } from "./types";

export const stateLabel: Record<WorkerState, string> = {
  idle: "Running",
  processing: "Processing campaign",
  paused: "Paused",
  waha_disconnected: "WAHA disconnected",
  internet_disconnected: "Internet disconnected",
  license_expired: "License expired",
  quota_exhausted: "Quota exhausted",
  not_activated: "Device not activated",
  error: "Error",
  stopped: "Stopped",
};

export const stateTone = (s: WorkerState): "success" | "warning" | "danger" | "default" =>
  s === "idle" || s === "processing" ? "success" : s === "paused" ? "warning" : s === "stopped" ? "default" : "danger";
