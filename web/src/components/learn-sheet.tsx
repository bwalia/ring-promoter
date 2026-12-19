"use client";

import { ExternalLink } from "lucide-react";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { useUiStore } from "@/lib/ui-store";

/** Plain-language meanings, one line each, for people new to Ring Promoter. */
const TERMS: [string, string][] = [
  ["Ring", "One environment an app runs in, such as int, test, acc or prod. Versions move through the rings in order."],
  ["Seed", "Put a chosen version into a ring directly, usually the first ring."],
  ["Promote (a hop)", "Move the version from one ring into the next one."],
  ["Gate", "A check that must pass before a hop: tests, a security scan, a soak, a sign-off or a change window."],
  ["Soak", "Time a version must run in a ring, with health watched, before it may move on."],
  ["Roll back", "Put a ring back on its previous version. Rollbacks are never blocked by gates."],
  ["Go-around", "When a deploy fails, Ring Promoter waits and tries again, up to the app's limit. Gates and security blocks never go around."],
  ["Auto-promote", "The ring takes each new version by itself once every gate passes."],
  ["Sign-off", "A person (often QA) records a go for one exact version and ring."],
  ["Change request", "An approved change ticket that a regulated ring needs before it accepts a version."],
  ["Maintenance window", "The hours when a ring may change. Outside them, hops wait."],
  ["Group", "Your own collection of apps, such as one team's services, shown together."],
  ["Pipeline", "Several services released together, stage by stage, as one run."],
  ["Mission", "A standing goal for one ring, such as a latency, uptime or accessibility target. It is checked on a timer and marked met, at risk or missed."],
  ["AI crew", "AI agents that review a release and say go or no-go. They advise; people decide."],
  ["The Radar", "The fleet view: every app as a ring of rings, with live health. Switch to Lanes for a list."],
];

const LINKS = [
  { href: "/videos/", label: "Videos: short walk-throughs of everyday jobs" },
  { href: "/technotes/", label: "Tech notes: how each part works" },
];

export function LearnSheet() {
  const open = useUiStore((s) => s.learnOpen);
  const setOpen = useUiStore((s) => s.setLearnOpen);

  return (
    <Sheet open={open} onOpenChange={setOpen}>
      <SheetContent side="right" className="w-full overflow-y-auto sm:max-w-md">
        <SheetHeader>
          <SheetTitle>Learn Ring Promoter</SheetTitle>
          <SheetDescription>
            The words used across the console, in one line each.
          </SheetDescription>
        </SheetHeader>
        <dl className="space-y-3 px-4">
          {TERMS.map(([term, meaning]) => (
            <div key={term}>
              <dt className="text-sm font-semibold">{term}</dt>
              <dd className="text-sm leading-relaxed text-muted-foreground">
                {meaning}
              </dd>
            </div>
          ))}
        </dl>
        <div className="space-y-2 border-t px-4 py-4">
          {LINKS.map((l) => (
            <a
              key={l.href}
              href={l.href}
              target="_blank"
              rel="noreferrer"
              className="flex items-center gap-2 text-sm font-medium underline-offset-4 hover:underline"
            >
              <ExternalLink aria-hidden className="size-4 shrink-0" />
              {l.label}
            </a>
          ))}
        </div>
      </SheetContent>
    </Sheet>
  );
}
