import { X } from "@phosphor-icons/react";
import { useId, useRef, useState, type FormEvent, type KeyboardEvent } from "react";
import "./CoordinateForm.css";
import { parseCoordinates } from "./lib/coordinateInput.ts";

type Props = {
  /** Called with a latitude and longitude that are valid; the page moves the map there and drops the pin. */
  onGo: (lat: number, lng: number) => void;
  onClose: () => void;
};

/**
 * One field for "latitude, longitude", labelled with that order. The coordinates are read by
 * `parseCoordinates`; text that cannot be used is explained under the field and nothing else happens.
 */
export function CoordinateForm({ onGo, onClose }: Props) {
  const id = useId();
  const inputId = `${id}-input`;
  const hintId = `${id}-hint`;
  const problemId = `${id}-problem`;
  const input = useRef<HTMLInputElement>(null);
  const [text, setText] = useState("");
  const [problem, setProblem] = useState<string | null>(null);

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const result = parseCoordinates(text);
    if (!result.ok) {
      setProblem(result.message);
      input.current?.focus();
      return;
    }
    onGo(result.lat, result.lng);
  };

  const keyDown = (event: KeyboardEvent<HTMLFormElement>) => {
    // Escape while an input method is still composing text belongs to the input method.
    if (event.key === "Escape" && !event.nativeEvent.isComposing) onClose();
  };

  return (
    <form className="goto" aria-label="坐标跳转" noValidate onSubmit={submit} onKeyDown={keyDown}>
      <div className="panel-head">
        <strong>跳转到坐标</strong>
        <button type="button" className="icon-button small" aria-label="关闭跳转面板" onClick={onClose}>
          <X weight="bold" />
        </button>
      </div>
      <label htmlFor={inputId}>纬度, 经度</label>
      {/* A text field, not a number pad: on some phones a number pad has no minus sign, comma or letters. */}
      <input
        ref={input}
        id={inputId}
        type="text"
        name="coordinates"
        autoFocus
        autoComplete="off"
        autoCapitalize="off"
        autoCorrect="off"
        spellCheck={false}
        enterKeyHint="go"
        placeholder="26.35, 119.96"
        value={text}
        aria-invalid={problem !== null}
        aria-describedby={problem === null ? hintId : problemId}
        onChange={(event) => {
          setText(event.target.value);
          setProblem(null);
        }}
      />
      <button type="submit" className="primary-button">
        前往
      </button>
      {/* One line under the field: the rules while all is well, what is wrong once it is not. The stylesheet places it. */}
      {problem === null ? (
        <p id={hintId} className="hint">
          先写纬度，再写经度，用逗号或空格隔开；南纬、西经写负数（或用 S、W）。坐标按 WGS 84 理解。
        </p>
      ) : (
        <p id={problemId} className="goto-problem" role="alert">
          {problem}
        </p>
      )}
    </form>
  );
}
