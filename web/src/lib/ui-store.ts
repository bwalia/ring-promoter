"use client";

import { create } from "zustand";
import { DEFAULT_APP_TAB, type AppTab } from "@/lib/app-tabs";

// Ephemeral UI state shared across the shell: the command palette, the
// shortcuts dialog, mobile navigation and the currently requested action.
// Ring-card buttons and command-palette items both funnel into pendingAction;
// the dashboard renders the matching (confirmation) dialog.

// Every pending action is tagged with the app it targets: the dialogs only
// honor an action for the app whose dashboard is showing, so an action queued
// from another view (e.g. the command palette while a group page was open)
// can never fire against the wrong app.
export type PendingAction =
  | { type: "seed"; app: string; ring?: string }
  | { type: "promote"; app: string; fromRing: string }
  | { type: "rollback"; app: string; ring: string }
  // Enabling auto-promote INTO production needs the prod password — this
  // routes the switch through a confirmation dialog that collects it.
  | { type: "autoPromote"; app: string; ring: string };

/** The add/edit cluster dialog: closed, adding, or editing one cluster. */
export type ClusterDialogState = { mode: "add" } | { mode: "edit"; id: string } | null;

interface UiState {
  clusterDialog: ClusterDialogState;
  clustersOpen: boolean;
  setClusterDialog: (state: ClusterDialogState) => void;
  setClustersOpen: (open: boolean) => void;
  paletteOpen: boolean;
  shortcutsOpen: boolean;
  mobileNavOpen: boolean;
  pendingAction: PendingAction | null;
  setPaletteOpen: (open: boolean) => void;
  setShortcutsOpen: (open: boolean) => void;
  setMobileNavOpen: (open: boolean) => void;
  setPendingAction: (action: PendingAction | null) => void;
  /** Keyword / wildcard filter on the Radar view stage (see lib/app-filter).
      Kept here, not in component state, so it survives opening an app and
      coming back; deliberately not persisted, so a reload never hides apps. */
  fleetQuery: string;
  setFleetQuery: (query: string) => void;
  /** The open tab of the app page. Kept across app switches, so you can
      compare the same tab between apps; mirrored to ?tab= in the URL. */
  appTab: AppTab;
  setAppTab: (tab: AppTab) => void;
  /** The Learn sheet: glossary of Ring Promoter terms, videos and docs. */
  learnOpen: boolean;
  setLearnOpen: (open: boolean) => void;
}

export const useUiStore = create<UiState>()((set) => ({
  clusterDialog: null,
  clustersOpen: false,
  setClusterDialog: (clusterDialog) => set({ clusterDialog }),
  setClustersOpen: (clustersOpen) => set({ clustersOpen }),
  paletteOpen: false,
  shortcutsOpen: false,
  mobileNavOpen: false,
  pendingAction: null,
  setPaletteOpen: (paletteOpen) => set({ paletteOpen }),
  setShortcutsOpen: (shortcutsOpen) => set({ shortcutsOpen }),
  setMobileNavOpen: (mobileNavOpen) => set({ mobileNavOpen }),
  setPendingAction: (pendingAction) => set({ pendingAction }),
  fleetQuery: "",
  setFleetQuery: (fleetQuery) => set({ fleetQuery }),
  appTab: DEFAULT_APP_TAB,
  setAppTab: (appTab) => set({ appTab }),
  learnOpen: false,
  setLearnOpen: (learnOpen) => set({ learnOpen }),
}));
