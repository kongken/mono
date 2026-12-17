import { Crosshair, Lightning, ShieldChevron, Waves } from "@phosphor-icons/react";
import type { ReactNode } from "react";
import type { Hud, SkillState } from "../lib/hud.ts";
import { UNIT_LABEL } from "../lib/hud.ts";
import { formatEta, type PlanSummary } from "../lib/route.ts";
import type { Unit } from "../engine/types.ts";

export interface RouteChip {
  mode: "preview" | "route";
  summary: PlanSummary;
}

function Skill({ id, label, icon, skill, hotkey, onUse }: { id: string; label: string; icon: ReactNode; skill: SkillState; hotkey: string; onUse: () => void }) {
  const cooling = skill.cooldown > 0;
  return (
    <button
      type="button"
      className="dock-button skill"
      data-testid={`skill-${id}`}
      data-ready={skill.ready}
      aria-disabled={!skill.ready}
      aria-keyshortcuts={hotkey.toUpperCase()}
      title={skill.reason ?? `${label}（${hotkey.toUpperCase()}）`}
      onClick={onUse}
    >
      <span className="dock-icon">{icon}</span>
      <span className="dock-label">{label}</span>
      <span className="dock-sub">{cooling ? `${Math.ceil(skill.cooldown)} 秒` : `${skill.cost} 能量`}</span>
    </button>
  );
}

export function Dock({
  hud,
  units,
  selected,
  chip,
  notice,
  disabled,
  onSelect,
  onSkill,
}: {
  hud: Hud;
  units: Unit[];
  selected: string | null;
  chip: RouteChip | null;
  notice: string | null;
  disabled: boolean;
  onSelect: (id: string) => void;
  onSkill: (skill: "jam" | "boost" | "warp") => void;
}) {
  return (
    <footer className="dock" data-disabled={disabled}>
      <p className="route-line" data-testid="route-preview" data-mode={chip?.mode ?? "none"} aria-live="polite">
        {notice ? (
          <span className="route-notice">{notice}</span>
        ) : chip ? (
          <>
            <b>{chip.mode === "preview" ? "预览" : "前往"}</b> {chip.summary.destination}
            <span className="route-eta">
              预计 <span data-testid="route-eta">{formatEta(chip.summary.seconds)}</span>
            </span>
            {chip.summary.bonus.text && (
              <span className="route-bonus" data-bonus={chip.summary.bonus.state} data-testid="route-bonus">
                {chip.summary.bonus.text}
              </span>
            )}
            {chip.summary.payout !== null && <span className="route-payout">送达 {chip.summary.payout} 分</span>}
          </>
        ) : (
          <span className="route-hint">选中单位，点击路口或地标派出；1/2 换单位，Q/W/E 技能</span>
        )}
      </p>
      <div className="dock-row">
        <div className="dock-group" role="group" aria-label="选择单位">
          {units.map((unit, index) => (
            <button
              key={unit.id}
              type="button"
              className="dock-button unit-button"
              data-testid={`select-${unit.kind}`}
              data-selected={unit.id === selected}
              aria-pressed={unit.id === selected}
              aria-keyshortcuts={String(index + 1)}
              onClick={() => onSelect(unit.id)}
            >
              <span className="dock-icon">{unit.kind === "courier" ? <Lightning weight="fill" aria-hidden /> : <ShieldChevron weight="fill" aria-hidden />}</span>
              <span className="dock-label">{UNIT_LABEL[unit.kind]}</span>
              <span className="dock-sub">{unit.carrying ? "带单" : unit.leg || unit.route.length ? "移动中" : "待命"}</span>
            </button>
          ))}
        </div>
        <div className="dock-group" role="group" aria-label="技能">
          <Skill id="jam" label="干扰" icon={<Waves weight="fill" aria-hidden />} skill={hud.skills.jam} hotkey="q" onUse={() => onSkill("jam")} />
          <Skill id="boost" label="冲刺" icon={<Lightning weight="bold" aria-hidden />} skill={hud.skills.boost} hotkey="w" onUse={() => onSkill("boost")} />
          <Skill id="warp" label="跃迁" icon={<Crosshair weight="bold" aria-hidden />} skill={hud.skills.warp} hotkey="e" onUse={() => onSkill("warp")} />
        </div>
      </div>
    </footer>
  );
}
