import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import App from "./App.tsx";
import "./index.css";
import { configError } from "./lib/rpc.ts";

// A missing or malformed public build setting is a deployment mistake: say so plainly.
function ConfigError({ message }: { message: string }) {
  return (
    <main className="mx-auto max-w-xl p-6" role="alert">
      <h1 className="text-lg font-semibold">OzMail 没有正确配置</h1>
      <p className="mt-2 text-sm">{message}</p>
    </main>
  );
}

createRoot(document.getElementById("root")!).render(<StrictMode>{configError ? <ConfigError message={configError} /> : <App />}</StrictMode>);
