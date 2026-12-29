import { useEffect, useState } from "react";
import { localToday, untilTomorrow } from "./entries.ts";

/**
 * Today's date in the browser's calendar, and the new one once midnight passes: a page left open overnight must not
 * go on calling yesterday 今天. The timer covers a page that stays on screen; a sleeping phone or a hidden tab holds
 * timers back, so coming back to the page checks as well.
 */
export function useToday(): string {
  const [today, setToday] = useState(() => localToday());
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout>;
    const check = () => {
      setToday(localToday());
      clearTimeout(timer);
      timer = setTimeout(check, untilTomorrow());
    };
    timer = setTimeout(check, untilTomorrow());
    document.addEventListener("visibilitychange", check);
    window.addEventListener("focus", check);
    return () => {
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", check);
      window.removeEventListener("focus", check);
    };
  }, []);
  return today;
}
