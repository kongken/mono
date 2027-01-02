import type { ComponentProps } from "react";
import { routeUrl, type Go, type Route } from "@/lib/route";

/** A real link to one of the app's own addresses: a plain click opens it in place, a modified click keeps the browser's own behaviour. */
export function AppLink({ to, go, ...props }: { to: Partial<Route>; go: Go } & Omit<ComponentProps<"a">, "href" | "onClick">) {
  return (
    <a
      {...props}
      href={routeUrl(to)}
      onClick={(event) => {
        if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
        event.preventDefault();
        go(to);
        // These links sit at both ends of the page; the page they open starts at its top.
        window.scrollTo(0, 0);
      }}
    />
  );
}
