"use client";

import { LOCAL_CLUSTER_ID, SESSION_TOKEN, useAuthStore } from "@/lib/stores";

/** What GET /auth/session answers (internal/opsauth on the server). */
export interface SessionInfo {
  login_enabled: boolean;
  authenticated: boolean;
  email: string;
}

const OFF: SessionInfo = { login_enabled: false, authenticated: false, email: "" };

/** Ask this server whether it offers "Login with OpsAPI" and who is signed in. */
export async function fetchSession(): Promise<SessionInfo> {
  try {
    const res = await fetch("/auth/session", { cache: "no-store" });
    if (!res.ok) return OFF;
    return { ...OFF, ...((await res.json()) as Partial<SessionInfo>) };
  } catch {
    // Unreachable, or not JSON (next dev without the server): offer the token.
    return OFF;
  }
}

const LOGIN_ERRORS: Record<string, string> = {
  expired: "That sign-in expired or was not started in this browser. Please sign in again.",
  rejected: "OpsAPI did not accept that sign-in. Please sign in again.",
  unreachable: "OpsAPI could not be reached to confirm your sign-in. Please try again.",
  denied:
    "That OpsAPI account is not allowed to use this Ring Promoter. Sign in with another account, or ask for access.",
};

/** Why the last sign-in failed, from ?login_error= on the way back. */
export function loginError(): string | null {
  const reason = new URLSearchParams(window.location.search).get("login_error");
  if (!reason) return null;
  return LOGIN_ERRORS[reason] ?? "Sign-in failed. Please try again.";
}

/** Go to OpsAPI's sign-in page, and come back to the current view. */
export function startLogin(chooseAccount: boolean): void {
  const params = new URLSearchParams(window.location.search);
  params.delete("login_error");
  const qs = params.toString();
  const q = new URLSearchParams({ next: window.location.pathname + (qs ? `?${qs}` : "") });
  if (chooseAccount) q.set("prompt", "login");
  window.location.assign(`/auth/start?${q}`);
}

/** Sign out of the active cluster; an OpsAPI session is ended on the server too. */
export function signOut(): void {
  const { activeId, token, signOut: forget } = useAuthStore.getState();
  forget();
  if (activeId === LOCAL_CLUSTER_ID && token === SESSION_TOKEN) {
    window.location.assign("/auth/logout");
  }
}
