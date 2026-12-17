/** The colours the map layers use. The page's CSS repeats the side colours as custom properties (index.css). */
export const PALETTE = {
  background: "#09111a",
  /** The two sides: cyan for the player, orange-red for the rule AI, violet where both claim a road. */
  player: "#27e6dc",
  ai: "#ff5a36",
  contested: "#c077ff",
  gold: "#ffd24a",
  bridge: "#e4f3ff",
  arterial: "#a9c3d8",
  street: "#6f8fab",
  park: "#3fd69c",
  node: "#c4d8e8",
  ink: "#04080c",
} as const;
