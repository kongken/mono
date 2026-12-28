import { MagnifyingGlass } from "@phosphor-icons/react";
import type { FormEvent } from "react";
import { Input } from "@kongken/ui/input";
import { Disc, PrimaryButton } from "./parts";

/**
 * The tonal primary card of the airport entry (DESIGN.md: one per screen): an icon disc, a title with a one-line
 * description, and the search box with its button. The box is controlled by the entry, so what was typed survives
 * the entry switching between the pilot and the global directory (a re-check) without being cleared or overwritten.
 */
export function EntrySearchCard({
  title,
  description,
  placeholder,
  hint,
  text,
  setText,
  maxLength,
  label = "搜索机场",
  formLabel = "机场查询",
  onSubmit,
}: {
  title: string;
  description: string;
  placeholder: string;
  hint: string;
  text: string;
  setText: (text: string) => void;
  maxLength: number;
  label?: string;
  formLabel?: string;
  onSubmit: () => void;
}) {
  const submit = (event: FormEvent) => {
    event.preventDefault();
    onSubmit();
  };
  return (
    <div className="pm-tonal">
      <div className="flex items-center gap-3">
        <Disc className="size-12">
          <MagnifyingGlass className="size-6" aria-hidden />
        </Disc>
        <div className="min-w-0">
          <div className="text-card-title font-semibold text-pm-slate">{title}</div>
          <div className="text-meta text-pm-secondary">{description}</div>
        </div>
      </div>
      <form onSubmit={submit} role="search" aria-label={formLabel} className="mt-4 flex flex-col gap-2.5 sm:flex-row">
        <Input
          value={text}
          onChange={(event) => setText(event.target.value)}
          maxLength={maxLength}
          className="h-(--pm-button-height) rounded-(--pm-radius-button) border-pm-outline bg-pm-surface px-4 text-body text-pm-ink shadow-none placeholder:text-pm-secondary focus-visible:border-pm-slate focus-visible:ring-pm-slate/30 sm:min-w-0 sm:flex-1"
          placeholder={placeholder}
          aria-label={label}
          enterKeyHint="search"
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
        />
        <PrimaryButton type="submit" className="sm:w-32">
          查找
        </PrimaryButton>
      </form>
      <p className="mt-3 text-meta text-pm-secondary">{hint}</p>
    </div>
  );
}
