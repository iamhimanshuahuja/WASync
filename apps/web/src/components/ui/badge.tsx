import type { HTMLAttributes } from "react";
import { cn } from "@/lib/utils";

const tones = {
  default: "bg-muted text-foreground",
  success: "bg-primary/15 text-primary",
  warning: "bg-warning/20 text-foreground",
  danger: "bg-destructive/15 text-destructive",
};

export function Badge({ tone = "default", className, ...p }: HTMLAttributes<HTMLSpanElement> & { tone?: keyof typeof tones }) {
  return <span className={cn("inline-flex items-center rounded-full px-2 py-0.5 text-xs font-medium", tones[tone], className)} {...p} />;
}
