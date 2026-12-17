import { aiThink, newAiMemory, type AiMemory } from "./ai.ts";
import { TICK_HZ } from "./constants.ts";
import { applyCommand, createGame, pauseGame, startGame, stepGame } from "./sim.ts";
import type { Command, CommandResult, GameGraph, GameState, Side } from "./types.ts";

/** How many ticks pass between two rounds of AI decisions (one second). */
const AI_EVERY = TICK_HZ;

/**
 * A running game: the static graph, the state, and the rule AI that plays the second side. The engine knows
 * nothing about rendering; the page calls `advance` with the elapsed time and draws `state`.
 */
export class Game {
  readonly graph: GameGraph;
  state: GameState;
  private memory: AiMemory = newAiMemory();
  /** Both sides can be played by the AI (for the balance checks); by default only the second one is. */
  private aiSides: Side[];
  private carry = 0;

  constructor(graph: GameGraph, options: { seed?: number; aiSides?: Side[] } = {}) {
    this.graph = graph;
    this.aiSides = options.aiSides ?? ["ai"];
    this.state = createGame(graph, { seed: options.seed });
  }

  get status() {
    return this.state.status;
  }

  start(): void {
    startGame(this.state);
  }

  pause(paused: boolean): void {
    pauseGame(this.state, paused);
  }

  restart(seed?: number): void {
    this.state = createGame(this.graph, { seed: seed ?? this.state.seed });
    this.memory = newAiMemory();
    this.carry = 0;
  }

  command(command: Command): CommandResult {
    return applyCommand(this.graph, this.state, command);
  }

  /** One fixed tick: the AI decides about once a second, then the world moves. */
  tick(): void {
    if (this.state.status !== "running") return;
    if (this.state.tick % AI_EVERY === 0) {
      for (const side of this.aiSides) aiThink(this.graph, this.state, this.memory, side);
    }
    stepGame(this.graph, this.state);
  }

  /**
   * Add real elapsed seconds (already scaled by the game speed) and run the whole ticks they make up. Returns the
   * fraction of the next tick that has already passed, for drawing between two states.
   */
  advance(seconds: number): number {
    this.carry += Math.min(seconds, 0.5);
    const step = 1 / TICK_HZ;
    while (this.carry >= step) {
      this.carry -= step;
      this.tick();
    }
    return this.carry / step;
  }
}
