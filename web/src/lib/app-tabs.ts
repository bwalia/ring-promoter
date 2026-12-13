/**
 * The tabs of an app page. Each answers one question, so a new starter knows
 * where to look and an expert can deep-link straight to it with ?tab=<id>.
 */
export const APP_TABS = [
  {
    id: "rings",
    label: "Rings",
    question: "Where is each version, and what can move next? Promote, roll back and test from here.",
  },
  {
    id: "delivery",
    label: "Delivery",
    question: "How mature is the delivery path, from save to budget, and what is on the departure board?",
  },
  {
    id: "missions",
    label: "Missions",
    question: "Which standing goals does this app have, and is it meeting them? The AI crew works toward each one.",
  },
  {
    id: "gates",
    label: "Gates",
    question: "Which checks must pass before a hop, and what did the security scans find?",
  },
  {
    id: "health",
    label: "Health",
    question: "How is each ring answering right now: latency, errors and the live signals behind them.",
  },
  {
    id: "history",
    label: "History",
    question: "What happened to this app, when, and with which result.",
  },
  {
    id: "crew",
    label: "AI crew",
    question: "Ask the AI crew for a go or no-go. It advises; people decide.",
  },
] as const;

export type AppTab = (typeof APP_TABS)[number]["id"];

export const DEFAULT_APP_TAB: AppTab = "rings";

export function isAppTab(value: string | null | undefined): value is AppTab {
  return APP_TABS.some((t) => t.id === value);
}
